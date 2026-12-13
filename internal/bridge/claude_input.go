package bridge

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func messageBlocks(value any) ([]any, error) {
	if value == nil {
		return []any{}, nil
	}
	if text, ok := value.(string); ok {
		return []any{object{"type": "text", "text": text}}, nil
	}
	if blocks := arr(value); blocks != nil {
		return blocks, nil
	}
	return nil, errors.New("Expected Messages content to be a string or a list of blocks")
}
func claudeTextPart(format, role, text string) object {
	typ := "text"
	if format == "responses" {
		typ = "input_text"
		if role == "assistant" {
			typ = "output_text"
		}
	}
	return object{"type": typ, "text": text}
}

type claudeContentConverter struct {
	ctx    context.Context
	format string
	model  object
	files  chatPDFBudget
}

func (c *claudeContentConverter) appendParts(parts []any, block object, role string) ([]any, error) {
	asText := func(s string) ([]any, error) { return append(parts, claudeTextPart(c.format, role, s)), nil }
	src := obj(block["source"])
	switch block["type"] {
	case "text":
		return asText(str(block["text"]))
	case "tool_reference":
		return asText("Tool reference: " + str(block["tool_name"]))
	case "tool_search_tool_result":
		if refs := arr(nested(block, "content", "tool_references")); refs != nil {
			names := []string{}
			for _, r := range refs {
				names = append(names, str(obj(r)["tool_name"]))
			}
			text := strings.Join(names, ", ")
			if text == "" {
				text = "No tools found"
			}
			return asText(text)
		}
		return asText(string(jsonBytes(block["content"])))
	case "image":
		address := ""
		if src["type"] == "url" {
			address = str(src["url"])
		}
		if src["type"] == "base64" && str(src["data"]) != "" {
			address = "data:" + str(src["media_type"]) + ";base64," + str(src["data"])
		}
		if address == "" {
			return nil, errors.New("Image input requires a URL or base64 source")
		}
		if c.format == "responses" {
			return append(parts, object{"type": "input_image", "image_url": address}), nil
		}
		return append(parts, object{"type": "image_url", "image_url": object{"url": address}}), nil
	case "document":
		if nested(block, "citations", "enabled") == true {
			return nil, errors.New("Document citations require a native Anthropic Messages model")
		}
		// Responses carries the inline file title in filename. Text sources and
		// Chat page images need a label to distinguish multiple attachments.
		if title := str(block["title"]); title != "" && !(c.format == "responses" && src["type"] == "base64") {
			parts = append(parts, claudeTextPart(c.format, role, title))
		}
		if context := str(block["context"]); context != "" {
			parts = append(parts, claudeTextPart(c.format, role, context))
		}
		if src["type"] == "text" {
			return asText(str(src["data"]))
		}
		if src["type"] == "content" {
			if value, ok := src["content"].(string); ok {
				return asText(value)
			}
			if content := arr(src["content"]); content != nil {
				for _, item := range content {
					part := obj(item)
					if part["type"] != "text" && part["type"] != "image" {
						return nil, fmt.Errorf("Unsupported document content block '%s' on Copilot %s", str(part["type"]), c.format)
					}
					var err error
					if parts, err = c.appendParts(parts, part, role); err != nil {
						return nil, err
					}
				}
				return parts, nil
			}
		}
		if src["type"] == "url" && str(src["url"]) != "" {
			if c.format == "responses" {
				return append(parts, object{"type": "input_file", "file_url": src["url"]}), nil
			}
			return nil, errors.New("A document URL cannot be read on this Copilot Chat route. Attach an inline PDF or select a Messages or Responses model")
		}
		if src["type"] == "base64" && str(src["data"]) != "" {
			dataURL := "data:" + str(src["media_type"]) + ";base64," + str(src["data"])
			if c.format == "responses" {
				name := str(block["title"])
				if name == "" {
					name = "document.pdf"
				}
				return append(parts, object{"type": "input_file", "filename": name, "file_data": dataURL}), nil
			}
			if src["media_type"] != "application/pdf" {
				return nil, fmt.Errorf("Unsupported binary document type '%s' on Copilot Chat", str(src["media_type"]))
			}
			pages, err := expandChatPDF(c.ctx, dataURL, c.model, &c.files)
			if err != nil {
				return nil, err
			}
			return append(parts, pages...), nil
		}
		return nil, fmt.Errorf("This Copilot %s endpoint cannot accept this document source (%s)", c.format, str(src["type"]))
	case "server_tool_use":
		if strings.Contains(str(block["name"]), "tool_search") {
			return asText("Searched for tools: " + string(jsonBytes(block["input"])))
		}
	}
	return nil, fmt.Errorf("Unsupported Messages content block '%s' on Copilot %s", str(block["type"]), c.format)
}
func (c *claudeContentConverter) resultParts(result object) ([]any, error) {
	blocks, err := messageBlocks(result["content"])
	if err != nil {
		return nil, err
	}
	out := []any{}
	if result["is_error"] == true {
		out = append(out, claudeTextPart(c.format, "user", "[tool error]"))
	}
	for _, b := range blocks {
		out, err = c.appendParts(out, obj(b), "user")
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func claudeAttachment(block any) bool {
	typ := obj(block)["type"]
	return typ == "image" || typ == "document"
}

// Claude Code 2.1.72 describes a complete PDF with Read's path and its
// rounded original byte count. Compare that evidence against the actual
// inline document without opening the path or allocating decoded file bytes.
func claudeReadPDFMatches(call, result, document object) bool {
	path := str(nested(call, "input", "file_path"))
	source := obj(document["source"])
	data := str(source["data"])
	if call["name"] != "Read" || path == "" || result["is_error"] == true ||
		document["type"] != "document" || source["type"] != "base64" || source["media_type"] != "application/pdf" || len(data) < 4 || len(data)%4 != 0 {
		return false
	}
	n := len(data) / 4 * 3
	if strings.HasSuffix(data, "==") {
		n -= 2
	} else if strings.HasSuffix(data, "=") {
		n--
	}
	size := fmt.Sprintf("%d bytes", n)
	if n >= 1024 {
		unit, suffix := 1024, "KB"
		if n >= 1024*1024 {
			unit, suffix = 1024*1024, "MB"
		}
		tenths := (n*10 + unit/2) / unit
		size = fmt.Sprintf("%d", tenths/10)
		if tenths%10 != 0 {
			size += fmt.Sprintf(".%d", tenths%10)
		}
		size += suffix
	}
	return str(result["content"]) == "PDF file read: "+path+" ("+size+")"
}

func claudeToolBatch(messages []any, calls map[string]object) ([]any, error) {
	var results, userParts []any
	for _, message := range messages {
		blocks, err := messageBlocks(obj(message)["content"])
		if err != nil {
			return nil, err
		}
		onlyResultsAndMedia := true
		for _, raw := range blocks {
			if obj(raw)["type"] != "tool_result" && !claudeAttachment(raw) {
				onlyResultsAndMedia = false
				break
			}
		}
		for i := 0; i < len(blocks); {
			if obj(blocks[i])["type"] != "tool_result" {
				userParts = append(userParts, blocks[i])
				i++
				continue
			}
			start := i
			for i < len(blocks) && obj(blocks[i])["type"] == "tool_result" {
				i++
			}
			end := i
			for onlyResultsAndMedia && i < len(blocks) && claudeAttachment(blocks[i]) {
				i++
			}
			attachments := blocks[end:i]
			// Single results may carry a sibling image. In a parallel batch
			// Claude sends all results, then all PDFs, in *completion* order.
			// A count, tool, filename or reported-size mismatch leaves the
			// files as independent user content rather than mislabelling them.
			pair := len(attachments) == end-start
			for n := start; pair && n < end; n++ {
				result := obj(blocks[n])
				call := calls[str(result["tool_use_id"])]
				if len(attachments) == 1 && obj(attachments[0])["type"] == "image" {
					pair = call["name"] == "Read" && result["is_error"] != true
				} else {
					pair = claudeReadPDFMatches(call, result, obj(attachments[n-start]))
				}
			}
			for n := start; n < end; n++ {
				block := obj(blocks[n])
				id := str(block["tool_use_id"])
				if calls[id] == nil {
					return messages, nil
				}
				delete(calls, id)
				if pair {
					content, err := messageBlocks(block["content"])
					if err != nil {
						return nil, err
					}
					joined := make([]any, 0, len(content)+1)
					joined = append(joined, content...)
					block = copyObject(block)
					block["content"] = append(joined, attachments[n-start])
				}
				results = append(results, block)
			}
			if !pair {
				userParts = append(userParts, attachments...)
			}
		}
	}
	if len(results) == 0 {
		return messages, nil
	}
	return []any{object{"role": "user", "content": append(results, userParts...)}}, nil
}

func claudeToolMessages(messages []any) ([]any, error) {
	out := make([]any, 0, len(messages))
	for i := 0; i < len(messages); {
		message := obj(messages[i])
		out = append(out, messages[i])
		i++
		if message["role"] != "assistant" || i == len(messages) || obj(messages[i])["role"] != "user" {
			continue
		}
		calls := map[string]object{}
		for _, raw := range arr(message["content"]) {
			call := obj(raw)
			if id := str(call["id"]); call["type"] == "tool_use" && id != "" {
				calls[id] = call
			}
		}
		if len(calls) == 0 {
			continue
		}
		first := i
		for i < len(messages) && obj(messages[i])["role"] == "user" {
			i++
		}
		batch, err := claudeToolBatch(messages[first:i], calls)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
	}
	return out, nil
}

func (c *claudeContentConverter) responsesInput(messages []any) ([]any, error) {
	out := []any{}
	for _, m := range messages {
		message := obj(m)
		role := str(message["role"])
		blocks, err := messageBlocks(message["content"])
		if err != nil {
			return nil, err
		}
		parts := []any{}
		flush := func() {
			if len(parts) > 0 {
				out = append(out, object{"role": role, "content": parts})
				parts = []any{}
			}
		}
		generated := []object{}
		reasoning := map[int][]object{}
		for _, v := range blocks {
			b := obj(v)
			if b["type"] == "thinking" || b["type"] == "redacted_thinking" {
				if role == "assistant" {
					sig := str(b["signature"])
					if sig == "" {
						sig = str(b["data"])
					}
					item, before := decodeResponsesReplay(sig, str(c.model["id"]))
					if item != nil {
						if before < 0 {
							before = len(generated)
						}
						reasoning[before] = append(reasoning[before], item)
					}
				}
			} else {
				generated = append(generated, b)
			}
		}
		for i, b := range generated {
			if len(reasoning[i]) > 0 {
				flush()
				for _, r := range reasoning[i] {
					out = append(out, r)
				}
			}
			switch b["type"] {
			case "tool_use":
				flush()
				input := b["input"]
				if input == nil {
					input = object{}
				}
				out = append(out, object{"type": "function_call", "call_id": b["id"], "name": b["name"], "arguments": string(jsonBytes(input))})
			case "tool_result":
				flush()
				result, e := c.resultParts(b)
				if e != nil {
					return nil, e
				}
				texts := []string{}
				allText := true
				for _, p := range result {
					allText = allText && obj(p)["type"] == "input_text"
					texts = append(texts, str(obj(p)["text"]))
				}
				var value any = result
				if allText {
					value = strings.Join(texts, "\n")
				}
				out = append(out, object{"type": "function_call_output", "call_id": b["tool_use_id"], "output": value})
			default:
				parts, err = c.appendParts(parts, b, role)
				if err != nil {
					return nil, err
				}
			}
		}
		flush()
	}
	return out, nil
}
func claudeLabelToolMedia(blocks []any) bool {
	results, ordinaryText := 0, false
	for _, block := range blocks {
		if obj(block)["type"] == "tool_result" {
			results++
		} else if claudeAttachment(block) {
			return true
		} else {
			ordinaryText = true
		}
	}
	return results > 1 || !ordinaryText
}

func (c *claudeContentConverter) chatMessages(messages []any, system string) ([]any, error) {
	out := []any{}
	if system != "" {
		out = append(out, object{"role": "system", "content": system})
	}
	for _, m := range messages {
		message := obj(m)
		role := str(message["role"])
		blocks, err := messageBlocks(message["content"])
		if err != nil {
			return nil, err
		}
		parts, calls := []any{}, []any{}
		labelToolMedia := claudeLabelToolMedia(blocks)
		thinking := []string{}
		signatures := map[string]string{}
		opaque := ""
		for _, v := range blocks {
			b := obj(v)
			switch b["type"] {
			case "tool_use":
				input := b["input"]
				if input == nil {
					input = object{}
				}
				calls = append(calls, object{"id": b["id"], "type": "function", "function": object{"name": b["name"], "arguments": string(jsonBytes(input))}})
			case "tool_result":
				result, e := c.resultParts(b)
				if e != nil {
					return nil, e
				}
				texts := []string{}
				media := []any{}
				for _, p := range result {
					if obj(p)["type"] == "text" {
						texts = append(texts, str(obj(p)["text"]))
					} else {
						media = append(media, p)
					}
				}
				value := strings.Join(texts, "\n")
				if value == "" && len(media) > 0 {
					value = "Image attached below."
				}
				out = append(out, object{"role": "tool", "tool_call_id": b["tool_use_id"], "content": value})
				if labelToolMedia && len(media) > 0 {
					parts = append(parts, claudeTextPart("chat", "user", "Attachment from tool call "+str(b["tool_use_id"])+":"))
				}
				parts = append(parts, media...)
			case "thinking", "redacted_thinking":
				if text := str(b["thinking"]); text != "" {
					thinking = append(thinking, text)
				}
				sig := str(b["signature"])
				if sig == "" {
					sig = str(b["data"])
				}
				replay := decodeChatSignature(sig, str(c.model["id"]))
				if value := str(replay["reasoning_opaque"]); value != "" {
					opaque = value
				}
				if id, signature := str(replay["call_id"]), str(replay["thought_signature"]); id != "" && signature != "" {
					signatures[id] = signature
				}
			default:
				parts, err = c.appendParts(parts, b, role)
				if err != nil {
					return nil, err
				}
			}
		}
		if len(parts) == 0 && len(calls) == 0 {
			continue
		}
		result := object{"role": role, "content": nil}
		if role == "assistant" && opaque != "" {
			result["reasoning_opaque"] = opaque
		}
		if len(parts) > 0 {
			texts := []string{}
			allText := true
			for _, p := range parts {
				allText = allText && obj(p)["type"] == "text"
				texts = append(texts, str(obj(p)["text"]))
			}
			result["content"] = parts
			if allText {
				result["content"] = strings.Join(texts, "\n")
			}
		}
		if len(calls) > 0 {
			result["tool_calls"] = calls
			for _, v := range calls {
				call := obj(v)
				if sig := signatures[str(call["id"])]; sig != "" {
					call["extra_content"] = object{"google": object{"thought_signature": sig}}
				}
			}
			vendor := strings.ToLower(str(c.model["vendor"]) + " " + str(c.model["id"]))
			for _, name := range []string{"deepseek", "mimo", "kimi", "moonshot"} {
				if len(thinking) > 0 && strings.Contains(vendor, name) {
					result["reasoning_content"] = strings.Join(thinking, "\n")
				}
			}
		}
		out = append(out, result)
	}
	if limit := int(number(nested(c.model, "capabilities", "limits", "vision", "max_prompt_images"))); limit > 0 {
		images := 0
		for _, message := range out {
			for _, part := range arr(obj(message)["content"]) {
				if obj(part)["type"] == "image_url" {
					images++
				}
			}
		}
		if images > limit {
			return nil, fmt.Errorf("The request has %d images including PDF pages; this model accepts at most %d", images, limit)
		}
	}
	return out, nil
}
func addClaudeTools(out object, format string, request, supports object) error {
	tools := []any{}
	server := map[string]bool{}
	for _, v := range arr(request["tools"]) {
		tool := obj(v)
		if typ := str(tool["type"]); typ != "" && typ != "custom" {
			server[str(tool["name"])] = true
			continue
		}
		if tool["input_schema"] == nil || str(tool["name"]) == "" {
			return fmt.Errorf("Expected a name and input_schema for Messages client tool '%s'", str(tool["name"]))
		}
		fn := object{"name": tool["name"], "parameters": tool["input_schema"], "strict": tool["strict"] == true}
		if _, ok := tool["description"].(string); ok {
			fn["description"] = tool["description"]
		}
		if format == "responses" {
			fn["type"] = "function"
			tools = append(tools, fn)
		} else {
			tools = append(tools, object{"type": "function", "function": fn})
		}
	}
	if len(tools) > 0 {
		out["tools"] = tools
	}
	choice := obj(request["tool_choice"])
	if (choice["type"] == "tool" && server[str(choice["name"])]) || (len(tools) == 0 && len(server) > 0 && choice["type"] != "none") {
		return fmt.Errorf("Anthropic hosted tool cannot run on Copilot %s. This endpoint supports client tools with an input_schema.", format)
	}
	if choice["type"] == "tool" {
		if format == "responses" {
			out["tool_choice"] = object{"type": "function", "name": choice["name"]}
		} else {
			out["tool_choice"] = object{"type": "function", "function": object{"name": choice["name"]}}
		}
	} else if choice != nil && len(tools) > 0 {
		mapped := map[string]string{"auto": "auto", "any": "required", "none": "none"}[str(choice["type"])]
		if mapped == "" {
			return fmt.Errorf("Unknown tool choice '%s'", str(choice["type"]))
		}
		out["tool_choice"] = mapped
	}
	if len(tools) > 0 && supports["parallel_tool_calls"] != false {
		if disabled, ok := choice["disable_parallel_tool_use"].(bool); ok {
			out["parallel_tool_calls"] = !disabled
		}
	}
	return nil
}
func translateClaudeRequest(ctx context.Context, format string, request, model object) (object, error) {
	if format == "messages" {
		out := clone(request)
		out["model"] = model["id"]
		return out, nil
	}
	if format != "chat" && format != "responses" {
		return nil, fmt.Errorf("Unknown Copilot protocol '%s'", format)
	}
	messages := arr(request["messages"])
	if messages == nil {
		return nil, errors.New("Expected messages to be an array")
	}
	messages, e := claudeToolMessages(messages)
	if e != nil {
		return nil, e
	}
	blocks, e := messageBlocks(request["system"])
	if e != nil {
		return nil, e
	}
	texts := []string{}
	for _, b := range blocks {
		block := obj(b)
		if block["type"] != "text" {
			return nil, fmt.Errorf("Unsupported system block '%s'", str(block["type"]))
		}
		texts = append(texts, str(block["text"]))
	}
	system := strings.Join(texts, "\n\n")
	out := object{"model": model["id"], "stream": request["stream"] == true}
	supports := obj(nested(model, "capabilities", "supports"))
	effort := chooseClaudeEffort(request, model)
	converter := claudeContentConverter{ctx: ctx, format: format, model: model}
	var err error
	if format == "responses" {
		out["store"] = false
		out["input"], err = converter.responsesInput(messages)
		if system != "" {
			out["instructions"] = system
		}
		if effort != "" {
			out["reasoning"] = object{"effort": effort}
		}
		summary := supports["reasoning_summary"]
		supported := summary == true || contains(stringsOf(summary), "auto") || (summary == nil && knownOpenAIReasoning(str(model["id"])))
		if nested(request, "thinking", "type") != "disabled" && effort != "" && effort != "none" && supported {
			obj(out["reasoning"])["summary"] = "auto"
		}
		ad := advertisedEfforts(model)
		canReason := knownOpenAIReasoning(str(model["id"]))
		if ar := arr(ad); ar != nil {
			canReason = len(ar) > 0
		} else if ad != nil {
			canReason = ad != false
		}
		if canReason {
			out["include"] = []any{"reasoning.encrypted_content"}
		}
	} else {
		out["messages"], err = converter.chatMessages(messages, system)
		if effort != "" {
			out["reasoning_effort"] = effort
		}
		if out["stream"] == true {
			out["stream_options"] = object{"include_usage": true}
		}
		if len(arr(request["stop_sequences"])) > 0 {
			out["stop"] = request["stop_sequences"]
		}
	}
	if err != nil {
		return nil, err
	}
	if n := number(request["max_tokens"]); n > 0 && n == float64(int64(n)) {
		budget := n
		field := "max_tokens"
		if format == "responses" {
			budget = max(16, budget)
			field = "max_output_tokens"
		} else if knownOpenAIReasoning(str(model["id"])) {
			field = "max_completion_tokens"
		}
		if limit := number(nested(model, "capabilities", "limits", "max_output_tokens")); limit > 0 {
			budget = min(limit, budget)
		}
		out[field] = budget
	}
	for _, key := range []string{"temperature", "top_p"} {
		if request[key] != nil && (supports[key] == true || (supports[key] != false && !knownOpenAIReasoning(str(model["id"])))) {
			out[key] = request[key]
		}
	}
	if err = addClaudeTools(out, format, request, supports); err != nil {
		return nil, err
	}
	output := obj(nested(request, "output_config", "format"))
	if output == nil {
		output = obj(request["output_format"])
	}
	if output["type"] == "json_schema" {
		schema := object{"name": "response", "schema": output["schema"], "strict": false}
		if format == "responses" {
			schema["type"] = "json_schema"
			out["text"] = object{"format": schema}
		} else {
			out["response_format"] = object{"type": "json_schema", "json_schema": schema}
		}
	}
	return out, nil
}
