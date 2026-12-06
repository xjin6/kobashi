package bridge

import (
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
func claudeContentPart(block object, format, role string) (object, error) {
	asText := func(s string) (object, error) { return claudeTextPart(format, role, s), nil }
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
		if format == "responses" {
			return object{"type": "input_image", "image_url": address}, nil
		}
		return object{"type": "image_url", "image_url": object{"url": address}}, nil
	case "document":
		if src["type"] == "text" {
			return asText(str(src["data"]))
		}
		if src["type"] == "content" {
			if value, ok := src["content"].(string); ok {
				return asText(value)
			}
			texts := []string{}
			valid := arr(src["content"]) != nil
			for _, p := range arr(src["content"]) {
				if obj(p)["type"] != "text" {
					valid = false
				}
				texts = append(texts, str(obj(p)["text"]))
			}
			if valid {
				return asText(strings.Join(texts, "\n"))
			}
		}
		if format == "responses" {
			if src["type"] == "url" && str(src["url"]) != "" {
				return object{"type": "input_file", "file_url": src["url"]}, nil
			}
			if src["type"] == "base64" && str(src["data"]) != "" {
				name := str(block["title"])
				if name == "" {
					name = "document.pdf"
				}
				return object{"type": "input_file", "filename": name, "file_data": "data:" + str(src["media_type"]) + ";base64," + str(src["data"])}, nil
			}
		}
		if format == "chat" && (src["type"] == "base64" || src["type"] == "url") {
			title := str(block["title"])
			if title == "" {
				title = "attachment"
			}
			return asText("[Document " + title + " omitted: Copilot Chat cannot receive binary documents; please provide the relevant text.]")
		}
		return nil, fmt.Errorf("This Copilot %s endpoint cannot accept this document source (%s)", format, str(src["type"]))
	case "server_tool_use":
		if strings.Contains(str(block["name"]), "tool_search") {
			return asText("Searched for tools: " + string(jsonBytes(block["input"])))
		}
	}
	return nil, fmt.Errorf("Unsupported Messages content block '%s' on Copilot %s", str(block["type"]), format)
}
func claudeResultParts(result object, format string) ([]any, error) {
	blocks, err := messageBlocks(result["content"])
	if err != nil {
		return nil, err
	}
	out := []any{}
	if result["is_error"] == true {
		out = append(out, claudeTextPart(format, "user", "[tool error]"))
	}
	for _, b := range blocks {
		p, e := claudeContentPart(obj(b), format, "user")
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, nil
}
func claudeResponsesInput(messages []any, model object) ([]any, error) {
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
					item, before := decodeResponsesReplay(sig, str(model["id"]))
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
				result, e := claudeResultParts(b, "responses")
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
				p, e := claudeContentPart(b, "responses", role)
				if e != nil {
					return nil, e
				}
				parts = append(parts, p)
			}
		}
		flush()
	}
	return out, nil
}
func claudeChatMessages(messages []any, system string, model object) ([]any, error) {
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
				result, e := claudeResultParts(b, "chat")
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
				parts = append(parts, media...)
			case "thinking", "redacted_thinking":
				if text := str(b["thinking"]); text != "" {
					thinking = append(thinking, text)
				}
				sig := str(b["signature"])
				if sig == "" {
					sig = str(b["data"])
				}
				replay := decodeChatSignature(sig, str(model["id"]))
				if value := str(replay["reasoning_opaque"]); value != "" {
					opaque = value
				}
				if id, signature := str(replay["call_id"]), str(replay["thought_signature"]); id != "" && signature != "" {
					signatures[id] = signature
				}
			default:
				p, e := claudeContentPart(b, "chat", role)
				if e != nil {
					return nil, e
				}
				parts = append(parts, p)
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
			vendor := strings.ToLower(str(model["vendor"]) + " " + str(model["id"]))
			for _, name := range []string{"deepseek", "mimo", "kimi", "moonshot"} {
				if len(thinking) > 0 && strings.Contains(vendor, name) {
					result["reasoning_content"] = strings.Join(thinking, "\n")
				}
			}
		}
		out = append(out, result)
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
		fn := object{"name": tool["name"], "parameters": tool["input_schema"], "strict": false}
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
func translateClaudeRequest(format string, request, model object) (object, error) {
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
	var err error
	if format == "responses" {
		out["store"] = false
		out["input"], err = claudeResponsesInput(messages, model)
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
		out["messages"], err = claudeChatMessages(messages, system, model)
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
