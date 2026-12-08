package bridge

// The Responses <-> Chat lifecycle implemented here is adapted from CC Switch's
// MIT-licensed transform_codex_chat.rs, streaming_codex_chat.rs and
// codex_chat_history.rs at commit 4dc4bdc636a186b5ff8287674cea2f28a78162ae.
// It is deliberately scoped to WorkBuddy's Responses facade for Copilot models
// that only expose Chat Completions. WorkBuddy remains the harness.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

const workbuddyChatEnvelopeVersion = "wbchat1"
const workbuddyChatHistoryLimit = 512
const workbuddyChatHistoryValueLimit = 1 << 20
const workbuddyChatHistoryBytesLimit = 16 << 20

type workbuddyChatScope struct {
	generation uint64
	epoch      <-chan struct{}
}

type workbuddyCachedCall struct {
	Name, Arguments, Signature, Opaque string
	Ambiguous                          bool
}

type workbuddyChatHistory struct {
	mu    sync.Mutex
	scope workbuddyChatScope
	calls map[string]workbuddyCachedCall
	order []string
	bytes int
}

var workbuddyChatHistories sync.Map // *App -> *workbuddyChatHistory

type workbuddyChatEnvelope struct {
	Kobashi    string            `json:"kobashi"`
	Model      string            `json:"model"`
	Opaque     string            `json:"opaque,omitempty"`
	Signatures map[string]string `json:"signatures,omitempty"`
}

type workbuddyChatPlan struct {
	app       *App
	route     workbuddyModel
	names     antigravityToolNames
	scope     workbuddyChatScope
	history   *workbuddyChatHistory
	recovered map[string]string
}

func (a *App) currentWorkBuddyChatScope() workbuddyChatScope {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return workbuddyChatScope{generation: a.accountGeneration, epoch: a.workbuddyCtx.Done()}
}

func (a *App) chatHistory() (*workbuddyChatHistory, workbuddyChatScope) {
	value, _ := workbuddyChatHistories.LoadOrStore(a, &workbuddyChatHistory{})
	history := value.(*workbuddyChatHistory)
	scope := a.currentWorkBuddyChatScope()
	history.mu.Lock()
	if history.calls == nil || history.scope != scope {
		history.scope = scope
		history.calls = map[string]workbuddyCachedCall{}
		history.order = nil
		history.bytes = 0
	}
	history.mu.Unlock()
	return history, scope
}

func (h *workbuddyChatHistory) lookup(scope workbuddyChatScope, callID string) (workbuddyCachedCall, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.scope != scope || callID == "" {
		return workbuddyCachedCall{}, false, nil
	}
	call, ok := h.calls[callID]
	if ok && call.Ambiguous {
		return workbuddyCachedCall{}, false, fmt.Errorf("WorkBuddy tool call %q is ambiguous in this bridge session", callID)
	}
	return call, ok, nil
}

func (h *workbuddyChatHistory) record(scope workbuddyChatScope, callID string, call workbuddyCachedCall) {
	size := len(callID) + len(call.Name) + len(call.Arguments) + len(call.Signature) + len(call.Opaque)
	if callID == "" || size > workbuddyChatHistoryValueLimit {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.scope != scope {
		return
	}
	if previous, ok := h.calls[callID]; ok {
		if previous.Name != call.Name || previous.Arguments != call.Arguments || previous.Signature != call.Signature || previous.Opaque != call.Opaque {
			previous.Ambiguous = true
			h.calls[callID] = previous
		}
		return
	}
	h.calls[callID] = call
	h.order = append(h.order, callID)
	h.bytes += size
	for len(h.order) > workbuddyChatHistoryLimit || h.bytes > workbuddyChatHistoryBytesLimit {
		oldID := h.order[0]
		old := h.calls[oldID]
		h.bytes -= len(oldID) + len(old.Name) + len(old.Arguments) + len(old.Signature) + len(old.Opaque)
		delete(h.calls, oldID)
		h.order = h.order[1:]
	}
}

func encodeWorkBuddyChatEnvelope(model, opaque string, signatures map[string]string) string {
	if opaque == "" && len(signatures) == 0 {
		return ""
	}
	payload := workbuddyChatEnvelope{Kobashi: workbuddyChatEnvelopeVersion, Model: model, Opaque: opaque, Signatures: signatures}
	return base64.StdEncoding.EncodeToString(jsonBytes(payload))
}

func decodeWorkBuddyChatEnvelope(value, model string) (workbuddyChatEnvelope, bool) {
	if len(value) > workbuddyChatHistoryValueLimit*2 {
		return workbuddyChatEnvelope{}, false
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return workbuddyChatEnvelope{}, false
	}
	var payload workbuddyChatEnvelope
	if json.Unmarshal(data, &payload) != nil || payload.Kobashi != workbuddyChatEnvelopeVersion || payload.Model != model {
		return workbuddyChatEnvelope{}, false
	}
	return payload, true
}

func workbuddyInstructionText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	texts := []string{}
	for _, part := range arr(value) {
		if text := str(obj(part)["text"]); text != "" {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "\n\n")
}

func workbuddyResponseContent(content any) (any, error) {
	if text, ok := content.(string); ok {
		return text, nil
	}
	parts := []any{}
	allText := true
	for _, raw := range arr(content) {
		part := obj(raw)
		switch str(part["type"]) {
		case "input_text", "output_text", "text":
			parts = append(parts, object{"type": "text", "text": str(part["text"])})
		case "input_image", "image_url":
			address := str(part["image_url"])
			if address == "" {
				address = str(nested(part, "image_url", "url"))
			}
			if address == "" {
				return nil, errors.New("WorkBuddy image input has no URL")
			}
			parts = append(parts, object{"type": "image_url", "image_url": object{"url": address}})
			allText = false
		case "refusal":
			parts = append(parts, object{"type": "text", "text": str(part["refusal"])})
		default:
			return nil, fmt.Errorf("Unsupported WorkBuddy Responses content type %q", str(part["type"]))
		}
	}
	if allText {
		texts := []string{}
		for _, raw := range parts {
			texts = append(texts, str(obj(raw)["text"]))
		}
		return strings.Join(texts, "\n"), nil
	}
	return parts, nil
}

func workbuddyToolOutput(output any) (string, []any, error) {
	if text, ok := output.(string); ok {
		return text, nil, nil
	}
	if obj(output) != nil {
		return string(jsonBytes(output)), nil, nil
	}
	texts, media := []string{}, []any{}
	for _, raw := range arr(output) {
		part := obj(raw)
		switch str(part["type"]) {
		case "input_text", "output_text", "text":
			texts = append(texts, str(part["text"]))
		case "input_image", "image_url":
			address := str(part["image_url"])
			if address == "" {
				address = str(nested(part, "image_url", "url"))
			}
			if address == "" {
				return "", nil, errors.New("WorkBuddy tool image has no URL")
			}
			media = append(media, object{"type": "image_url", "image_url": object{"url": address}})
		default:
			texts = append(texts, string(jsonBytes(part)))
		}
	}
	return strings.Join(texts, "\n"), media, nil
}

func workbuddyChatTool(tool object) (object, error) {
	if tool["type"] != "function" || str(tool["name"]) == "" {
		return nil, errors.New("WorkBuddy Chat facade supports function tools only")
	}
	fn := object{"name": tool["name"], "parameters": tool["parameters"]}
	if fn["parameters"] == nil {
		fn["parameters"] = object{"type": "object", "properties": object{}}
	}
	if description := str(tool["description"]); description != "" {
		fn["description"] = description
	}
	if strict, ok := tool["strict"].(bool); ok {
		fn["strict"] = strict
	}
	return object{"type": "function", "function": fn}, nil
}

func workbuddyGeminiSchema(value any) any {
	switch value := value.(type) {
	case object:
		out := object{}
		for key, child := range value {
			out[key] = child
		}
		delete(out, "encrypted")
		if values := arr(out["enum"]); values != nil {
			nonString := false
			stringsOnly := []any{}
			for _, item := range values {
				if _, ok := item.(string); ok {
					stringsOnly = append(stringsOnly, item)
				} else {
					nonString = true
				}
			}
			if nonString {
				if out["type"] == "string" && len(stringsOnly) > 0 {
					out["enum"] = stringsOnly
				} else {
					delete(out, "enum")
					allowed := []string{}
					for _, item := range values {
						allowed = append(allowed, string(jsonBytes(item)))
					}
					hint := "Allowed values: " + strings.Join(allowed, ", ")
					if existing := strings.TrimSpace(str(out["description"])); existing != "" {
						out["description"] = existing + "\n" + hint
					} else {
						out["description"] = hint
					}
				}
			}
		}
		for _, key := range []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies"} {
			if children := obj(out[key]); children != nil {
				for name, child := range children {
					children[name] = workbuddyGeminiSchema(child)
				}
			}
		}
		for _, key := range []string{"items", "additionalItems", "contains", "propertyNames", "additionalProperties", "unevaluatedItems", "unevaluatedProperties", "contentSchema", "not", "if", "then", "else"} {
			if child, ok := out[key]; ok {
				out[key] = workbuddyGeminiSchema(child)
			}
		}
		for _, key := range []string{"prefixItems", "allOf", "anyOf", "oneOf"} {
			if children := arr(out[key]); children != nil {
				for i, child := range children {
					children[i] = workbuddyGeminiSchema(child)
				}
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, child := range value {
			out[i] = workbuddyGeminiSchema(child)
		}
		return out
	default:
		return value
	}
}

func workbuddyChatToolChoice(value any) any {
	choice := obj(value)
	if choice["type"] == "function" && str(choice["name"]) != "" {
		return object{"type": "function", "function": object{"name": choice["name"]}}
	}
	return value
}

func (a *App) workbuddyChatRequest(body object, route workbuddyModel, names antigravityToolNames) (object, *workbuddyChatPlan, error) {
	history, scope := a.chatHistory()
	plan := &workbuddyChatPlan{app: a, route: route, names: names, scope: scope, history: history, recovered: map[string]string{}}
	model := str(route.Model["id"])
	if model == "" {
		model = route.ID
	}
	for _, raw := range arr(body["input"]) {
		item := obj(raw)
		if item["type"] != "reasoning" {
			continue
		}
		if envelope, ok := decodeWorkBuddyChatEnvelope(str(item["encrypted_content"]), model); ok {
			for id, signature := range envelope.Signatures {
				if id != "" && signature != "" {
					plan.recovered[id] = signature
				}
			}
		}
	}
	messages := []any{}
	if instructions := workbuddyInstructionText(body["instructions"]); instructions != "" {
		messages = append(messages, object{"role": "system", "content": instructions})
	}
	known := map[string]bool{}
	pendingReasoning, pendingOpaque := "", ""
	lastAssistant := -1
	attachPending := func(message object) {
		if pendingReasoning != "" {
			message["reasoning_content"] = pendingReasoning
			pendingReasoning = ""
		}
		if pendingOpaque != "" {
			message["reasoning_opaque"] = pendingOpaque
			pendingOpaque = ""
		}
	}
	ensureAssistant := func() object {
		if lastAssistant >= 0 && lastAssistant == len(messages)-1 {
			return obj(messages[lastAssistant])
		}
		message := object{"role": "assistant", "content": nil}
		attachPending(message)
		messages = append(messages, message)
		lastAssistant = len(messages) - 1
		return message
	}
	appendBoundary := func(message object) {
		if pendingReasoning != "" || pendingOpaque != "" {
			if lastAssistant >= 0 {
				attachPending(obj(messages[lastAssistant]))
			}
		}
		messages = append(messages, message)
		if message["role"] == "assistant" {
			lastAssistant = len(messages) - 1
		} else {
			lastAssistant = -1
		}
	}
	input := body["input"]
	if text, ok := input.(string); ok {
		messages = append(messages, object{"role": "user", "content": text})
	} else {
		for _, raw := range arr(input) {
			if text, ok := raw.(string); ok {
				appendBoundary(object{"role": "user", "content": text})
				continue
			}
			item := obj(raw)
			typ := str(item["type"])
			// The public Responses API accepts input message shorthand with
			// role/content and no explicit type. WorkBuddy uses this shape in
			// real Desktop conversations; native Responses upstreams accept it,
			// so the Chat façade must normalize it rather than report type "".
			if typ == "" {
				role := str(item["role"])
				content, hasContent := item["content"]
				_, stringContent := content.(string)
				arrayContent := arr(content) != nil
				if contains([]string{"system", "developer", "user", "assistant"}, role) && hasContent && (stringContent || arrayContent) {
					typ = "message"
				}
			}
			switch typ {
			case "message":
				role := str(item["role"])
				if role == "developer" {
					role = "system"
				}
				if !contains([]string{"system", "user", "assistant"}, role) {
					return nil, nil, fmt.Errorf("Unsupported WorkBuddy Responses role %q", role)
				}
				content, err := workbuddyResponseContent(item["content"])
				if err != nil {
					return nil, nil, err
				}
				message := object{"role": role, "content": content}
				if role == "assistant" {
					attachPending(message)
				}
				appendBoundary(message)
			case "input_text", "input_image":
				content, err := workbuddyResponseContent([]any{item})
				if err != nil {
					return nil, nil, err
				}
				appendBoundary(object{"role": "user", "content": content})
			case "reasoning":
				if text := reasoningText(item); text != "" {
					if pendingReasoning != "" {
						pendingReasoning += "\n"
					}
					pendingReasoning += text
				}
				if envelope, ok := decodeWorkBuddyChatEnvelope(str(item["encrypted_content"]), model); ok {
					pendingOpaque = envelope.Opaque
				}
			case "function_call":
				callID, name := str(item["call_id"]), str(item["name"])
				if callID == "" || name == "" {
					return nil, nil, errors.New("WorkBuddy function call is missing call_id or name")
				}
				arguments := str(item["arguments"])
				if arguments == "" {
					arguments = "{}"
				}
				signature := str(nested(item, "extra_content", "google", "thought_signature"))
				if signature == "" {
					signature = plan.recovered[callID]
				}
				if signature == "" {
					cached, ok, err := history.lookup(scope, callID)
					if err != nil {
						return nil, nil, err
					}
					if ok {
						signature = cached.Signature
						if pendingOpaque == "" {
							pendingOpaque = cached.Opaque
						}
					}
				}
				call := object{"id": callID, "type": "function", "function": object{"name": name, "arguments": arguments}}
				if signature != "" {
					call["extra_content"] = object{"google": object{"thought_signature": signature}}
				}
				assistant := ensureAssistant()
				assistant["tool_calls"] = append(arr(assistant["tool_calls"]), call)
				known[callID] = true
			case "function_call_output":
				callID := str(item["call_id"])
				if callID == "" {
					return nil, nil, errors.New("WorkBuddy function result is missing call_id")
				}
				if !known[callID] {
					cached, ok, err := history.lookup(scope, callID)
					if err != nil {
						return nil, nil, err
					}
					if ok {
						call := object{"id": callID, "type": "function", "function": object{"name": cached.Name, "arguments": cached.Arguments}}
						if cached.Signature != "" {
							call["extra_content"] = object{"google": object{"thought_signature": cached.Signature}}
						}
						assistant := object{"role": "assistant", "content": nil, "tool_calls": []any{call}}
						if cached.Opaque != "" {
							assistant["reasoning_opaque"] = cached.Opaque
						}
						messages = append(messages, assistant)
						known[callID] = true
						lastAssistant = len(messages) - 1
					}
				}
				if !known[callID] {
					return nil, nil, fmt.Errorf("WorkBuddy function result %q has no matching call", callID)
				}
				content, media, err := workbuddyToolOutput(item["output"])
				if err != nil {
					return nil, nil, err
				}
				messages = append(messages, object{"role": "tool", "tool_call_id": callID, "content": content})
				lastAssistant = -1
				if len(media) > 0 {
					parts := []any{object{"type": "text", "text": "Tool result image for " + callID + "."}}
					parts = append(parts, media...)
					messages = append(messages, object{"role": "user", "content": parts})
				}
			default:
				return nil, nil, fmt.Errorf("Unsupported WorkBuddy Responses input type %q", typ)
			}
		}
	}
	if pendingReasoning != "" || pendingOpaque != "" {
		if lastAssistant >= 0 {
			attachPending(obj(messages[lastAssistant]))
		}
	}
	payload := object{"model": model, "messages": messages, "stream": body["stream"] == true}
	if payload["stream"] == true {
		payload["stream_options"] = object{"include_usage": true}
	}
	if budget := body["max_output_tokens"]; budget != nil {
		payload["max_tokens"] = budget
	}
	if effort := str(nested(body, "reasoning", "effort")); effort != "" {
		payload["reasoning_effort"] = effort
	}
	for _, key := range []string{"temperature", "top_p", "stop", "seed", "parallel_tool_calls", "response_format"} {
		if value, ok := body[key]; ok {
			payload[key] = value
		}
	}
	tools := []any{}
	for _, raw := range arr(body["tools"]) {
		tool, err := workbuddyChatTool(obj(raw))
		if err != nil {
			return nil, nil, err
		}
		tools = append(tools, tool)
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(model, "google/")), "gemini-") {
		for _, raw := range tools {
			fn := obj(obj(raw)["function"])
			fn["parameters"] = workbuddyGeminiSchema(fn["parameters"])
		}
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		if choice := body["tool_choice"]; choice != nil {
			payload["tool_choice"] = workbuddyChatToolChoice(choice)
		}
	} else {
		delete(payload, "parallel_tool_calls")
	}
	return payload, plan, nil
}

func workbuddyResponseID(chatID string) string {
	chatID = strings.TrimSpace(chatID)
	if strings.HasPrefix(chatID, "resp_") {
		return chatID
	}
	if chatID == "" {
		chatID = fmt.Sprintf("chat_%d", time.Now().UnixNano())
	}
	var safe strings.Builder
	for _, r := range chatID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			safe.WriteRune(r)
		}
	}
	if safe.Len() == 0 {
		safe.WriteString("chat")
	}
	return "resp_" + safe.String()
}

func workbuddyChatUsage(usage object) object {
	input := int64(number(usage["prompt_tokens"]))
	if input == 0 {
		input = int64(number(usage["input_tokens"]))
	}
	output := int64(number(usage["completion_tokens"]))
	if output == 0 {
		output = int64(number(usage["output_tokens"]))
	}
	cached := int64(number(nested(usage, "prompt_tokens_details", "cached_tokens")))
	if cached == 0 {
		cached = int64(number(nested(usage, "input_tokens_details", "cached_tokens")))
	}
	reasoning := int64(number(nested(usage, "completion_tokens_details", "reasoning_tokens")))
	if reasoning == 0 {
		reasoning = int64(number(nested(usage, "output_tokens_details", "reasoning_tokens")))
	}
	total := int64(number(usage["total_tokens"]))
	if total == 0 {
		total = input + output
	}
	return object{
		"input_tokens": input, "input_tokens_details": object{"cached_tokens": cached},
		"output_tokens": output, "output_tokens_details": object{"reasoning_tokens": reasoning},
		"total_tokens": total,
	}
}

func workbuddyResponseStatus(finish string) (string, string) {
	switch finish {
	case "length":
		return "incomplete", "max_output_tokens"
	case "content_filter":
		return "incomplete", "content_filter"
	default:
		return "completed", ""
	}
}

func workbuddyChatOutput(message object, responseID string, plan *workbuddyChatPlan) ([]any, map[string]string, string, error) {
	output := []any{}
	signatures := map[string]string{}
	opaque := str(message["reasoning_opaque"])
	reasoning := chatReasoning(message)
	if reasoning != "" {
		output = append(output, object{"id": "rs_" + responseID + "_0", "type": "reasoning", "summary": []any{object{"type": "summary_text", "text": reasoning}}})
	}
	content := []any{}
	if text := str(message["content"]); text != "" {
		content = append(content, object{"type": "output_text", "text": text, "annotations": []any{}})
	} else {
		for _, raw := range arr(message["content"]) {
			part := obj(raw)
			if text := str(part["text"]); text != "" && (part["type"] == "text" || part["type"] == "output_text") {
				content = append(content, object{"type": "output_text", "text": text, "annotations": []any{}})
			}
		}
	}
	if len(content) > 0 {
		output = append(output, object{"id": "msg_" + responseID, "type": "message", "status": "completed", "role": "assistant", "phase": "final_answer", "content": content})
	}
	for index, raw := range arr(message["tool_calls"]) {
		call := obj(raw)
		callID := str(call["id"])
		name := str(nested(call, "function", "name"))
		if callID == "" || name == "" {
			return nil, nil, "", errors.New("Copilot Chat returned a tool call without ID or name")
		}
		arguments := str(nested(call, "function", "arguments"))
		if arguments == "" {
			arguments = "{}"
		}
		signature := str(nested(call, "extra_content", "google", "thought_signature"))
		if signature != "" {
			signatures[callID] = signature
		}
		item := object{"id": fmt.Sprintf("fc_%s_%d", callID, index), "type": "function_call", "status": "completed", "call_id": callID, "name": plan.names.original(name), "arguments": arguments}
		if signature != "" {
			item["extra_content"] = object{"google": object{"thought_signature": signature}}
		}
		output = append(output, item)
		plan.history.record(plan.scope, callID, workbuddyCachedCall{Name: name, Arguments: arguments, Signature: signature, Opaque: opaque})
	}
	envelope := encodeWorkBuddyChatEnvelope(str(plan.route.Model["id"]), opaque, signatures)
	if envelope != "" {
		if len(output) > 0 && obj(output[0])["type"] == "reasoning" {
			obj(output[0])["encrypted_content"] = envelope
		} else {
			output = append([]any{object{"id": "rs_" + responseID + "_0", "type": "reasoning", "summary": []any{}, "encrypted_content": envelope}}, output...)
		}
	}
	return output, signatures, opaque, nil
}

func (a *App) workbuddyChatResponse(body object, plan *workbuddyChatPlan) (object, error) {
	choices := arr(body["choices"])
	if len(choices) == 0 {
		return nil, errors.New("Copilot Chat returned no choices")
	}
	choice, message := obj(choices[0]), obj(nested(choices[0], "message"))
	if message == nil {
		return nil, errors.New("Copilot Chat returned no assistant message")
	}
	responseID := workbuddyResponseID(str(body["id"]))
	output, _, _, err := workbuddyChatOutput(message, responseID, plan)
	if err != nil {
		return nil, err
	}
	finish := str(choice["finish_reason"])
	if finish == "" {
		return nil, errors.New("Copilot Chat response did not complete")
	}
	status, incomplete := workbuddyResponseStatus(finish)
	response := object{"id": responseID, "object": "response", "created_at": int64(number(body["created"])), "status": status, "model": workbuddyRouteClientID(plan.route), "output": output, "usage": workbuddyChatUsage(obj(body["usage"]))}
	if incomplete != "" {
		response["incomplete_details"] = object{"reason": incomplete}
	}
	return response, nil
}

type workbuddyChatToolState struct {
	Index                       int
	ID, ItemID, Name, Signature string
	Arguments                   strings.Builder
	Added                       bool
}

type workbuddyIndexedOutput struct {
	index int
	item  object
}

type workbuddyChatStreamState struct {
	plan                       *workbuddyChatPlan
	responseID, model, opaque  string
	created                    int64
	started, doneMarker        bool
	finish                     string
	reasoningID, reasoningText string
	reasoningIndex             int
	reasoningAdded             bool
	messageID, text            string
	messageIndex               int
	messageAdded               bool
	nextIndex                  int
	tools                      map[int]*workbuddyChatToolState
	usage                      object
	output                     []workbuddyIndexedOutput
}

func newWorkBuddyChatStreamState(plan *workbuddyChatPlan) *workbuddyChatStreamState {
	return &workbuddyChatStreamState{plan: plan, responseID: "resp_workbuddy", model: workbuddyRouteClientID(plan.route), tools: map[int]*workbuddyChatToolState{}, reasoningIndex: -1, messageIndex: -1}
}

func (s *workbuddyChatStreamState) base(status string, output []any) object {
	return object{"id": s.responseID, "object": "response", "created_at": s.created, "status": status, "model": s.model, "output": output, "usage": s.usage}
}

func (s *workbuddyChatStreamState) completedOutput() []any {
	values := append([]workbuddyIndexedOutput{}, s.output...)
	sort.SliceStable(values, func(i, j int) bool { return values[i].index < values[j].index })
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value.item
	}
	return out
}

func writeWorkBuddyResponseEvent(w io.Writer, typ string, body object) error {
	body["type"] = typ
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, jsonBytes(body))
	if err == nil {
		if flusher, ok := w.(interface{ Flush() }); ok {
			flusher.Flush()
		}
	}
	return err
}

func (s *workbuddyChatStreamState) start(w io.Writer) error {
	if s.started {
		return nil
	}
	s.started = true
	response := s.base("in_progress", []any{})
	if err := writeWorkBuddyResponseEvent(w, "response.created", object{"response": response}); err != nil {
		return err
	}
	return writeWorkBuddyResponseEvent(w, "response.in_progress", object{"response": response})
}

func (s *workbuddyChatStreamState) reasoningDelta(w io.Writer, delta string) error {
	if delta == "" {
		return nil
	}
	if !s.reasoningAdded {
		s.reasoningAdded = true
		s.reasoningIndex = s.nextIndex
		s.nextIndex++
		s.reasoningID = fmt.Sprintf("rs_%s_%d", s.responseID, s.reasoningIndex)
		item := object{"id": s.reasoningID, "type": "reasoning", "summary": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item": item}); err != nil {
			return err
		}
		if err := writeWorkBuddyResponseEvent(w, "response.reasoning_summary_part.added", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "part": object{"type": "summary_text", "text": ""}}); err != nil {
			return err
		}
	}
	s.reasoningText += delta
	return writeWorkBuddyResponseEvent(w, "response.reasoning_summary_text.delta", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "delta": delta})
}

func (s *workbuddyChatStreamState) textDelta(w io.Writer, delta string) error {
	if delta == "" {
		return nil
	}
	if !s.messageAdded {
		s.messageAdded = true
		s.messageIndex = s.nextIndex
		s.nextIndex++
		s.messageID = "msg_" + s.responseID
		item := object{"id": s.messageID, "type": "message", "status": "in_progress", "role": "assistant", "phase": "final_answer", "content": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": s.messageIndex, "item": item}); err != nil {
			return err
		}
		part := object{"type": "output_text", "text": "", "annotations": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.content_part.added", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "part": part}); err != nil {
			return err
		}
	}
	s.text += delta
	return writeWorkBuddyResponseEvent(w, "response.output_text.delta", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "delta": delta})
}

func (s *workbuddyChatStreamState) toolDelta(w io.Writer, raw object) error {
	index := int(number(raw["index"]))
	if index < 0 || index >= 512 {
		return errors.New("Invalid Copilot Chat tool index")
	}
	state := s.tools[index]
	if state == nil {
		state = &workbuddyChatToolState{Index: index}
		s.tools[index] = state
	}
	if id := str(raw["id"]); id != "" {
		if state.ID != "" && state.ID != id {
			return errors.New("Copilot Chat tool ID changed mid-stream")
		}
		state.ID = id
	}
	state.Name += str(nested(raw, "function", "name"))
	args := str(nested(raw, "function", "arguments"))
	state.Arguments.WriteString(args)
	if signature := str(nested(raw, "extra_content", "google", "thought_signature")); signature != "" {
		state.Signature = signature
	}
	if state.ID == "" || state.Name == "" {
		return nil
	}
	if !state.Added && args == "" {
		return nil
	}
	if !state.Added {
		state.Added = true
		state.ItemID = "fc_" + state.ID
		state.Index = s.nextIndex
		s.nextIndex++
		item := object{"id": state.ItemID, "type": "function_call", "status": "in_progress", "call_id": state.ID, "name": s.plan.names.original(state.Name), "arguments": ""}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": state.Index, "item": item}); err != nil {
			return err
		}
	}
	if args != "" {
		return writeWorkBuddyResponseEvent(w, "response.function_call_arguments.delta", object{"response_id": s.responseID, "output_index": state.Index, "item_id": state.ItemID, "delta": args})
	}
	return nil
}

func (s *workbuddyChatStreamState) finishOutput(w io.Writer) error {
	signatures := map[string]string{}
	if s.reasoningAdded || s.opaque != "" {
		if !s.reasoningAdded {
			s.reasoningAdded = true
			s.reasoningIndex = s.nextIndex
			s.nextIndex++
			s.reasoningID = fmt.Sprintf("rs_%s_%d", s.responseID, s.reasoningIndex)
			item := object{"id": s.reasoningID, "type": "reasoning", "summary": []any{}}
			if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item": item}); err != nil {
				return err
			}
		}
	}
	indices := make([]int, 0, len(s.tools))
	for index := range s.tools {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		state := s.tools[index]
		if state.ID == "" || state.Name == "" {
			return errors.New("Copilot Chat stream ended with an incomplete tool call")
		}
		if state.Signature != "" {
			signatures[state.ID] = state.Signature
		}
	}
	envelope := encodeWorkBuddyChatEnvelope(str(s.plan.route.Model["id"]), s.opaque, signatures)
	if s.reasoningAdded {
		if s.reasoningText != "" {
			if err := writeWorkBuddyResponseEvent(w, "response.reasoning_summary_text.done", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "text": s.reasoningText}); err != nil {
				return err
			}
			part := object{"type": "summary_text", "text": s.reasoningText}
			if err := writeWorkBuddyResponseEvent(w, "response.reasoning_summary_part.done", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "part": part}); err != nil {
				return err
			}
		}
		item := object{"id": s.reasoningID, "type": "reasoning", "summary": []any{}}
		if s.reasoningText != "" {
			item["summary"] = []any{object{"type": "summary_text", "text": s.reasoningText}}
		}
		if envelope != "" {
			item["encrypted_content"] = envelope
		}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.done", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item": item}); err != nil {
			return err
		}
		s.output = append(s.output, workbuddyIndexedOutput{index: s.reasoningIndex, item: item})
	}
	if s.messageAdded {
		if err := writeWorkBuddyResponseEvent(w, "response.output_text.done", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "text": s.text}); err != nil {
			return err
		}
		part := object{"type": "output_text", "text": s.text, "annotations": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.content_part.done", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "part": part}); err != nil {
			return err
		}
		item := object{"id": s.messageID, "type": "message", "status": "completed", "role": "assistant", "phase": "final_answer", "content": []any{part}}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.done", object{"response_id": s.responseID, "output_index": s.messageIndex, "item": item}); err != nil {
			return err
		}
		s.output = append(s.output, workbuddyIndexedOutput{index: s.messageIndex, item: item})
	}
	for _, index := range indices {
		state := s.tools[index]
		arguments := state.Arguments.String()
		if arguments == "" {
			arguments = "{}"
		}
		if !state.Added {
			state.Added = true
			state.Index = s.nextIndex
			s.nextIndex++
			state.ItemID = "fc_" + state.ID
			item := object{"id": state.ItemID, "type": "function_call", "status": "in_progress", "call_id": state.ID, "name": s.plan.names.original(state.Name), "arguments": ""}
			if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": state.Index, "item": item}); err != nil {
				return err
			}
			if arguments != "{}" {
				if err := writeWorkBuddyResponseEvent(w, "response.function_call_arguments.delta", object{"response_id": s.responseID, "output_index": state.Index, "item_id": state.ItemID, "delta": arguments}); err != nil {
					return err
				}
			}
		}
		if err := writeWorkBuddyResponseEvent(w, "response.function_call_arguments.done", object{"response_id": s.responseID, "output_index": state.Index, "item_id": state.ItemID, "arguments": arguments}); err != nil {
			return err
		}
		item := object{"id": state.ItemID, "type": "function_call", "status": "completed", "call_id": state.ID, "name": s.plan.names.original(state.Name), "arguments": arguments}
		if state.Signature != "" {
			item["extra_content"] = object{"google": object{"thought_signature": state.Signature}}
		}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.done", object{"response_id": s.responseID, "output_index": state.Index, "item": item}); err != nil {
			return err
		}
		s.output = append(s.output, workbuddyIndexedOutput{index: state.Index, item: item})
		s.plan.history.record(s.plan.scope, state.ID, workbuddyCachedCall{Name: state.Name, Arguments: arguments, Signature: state.Signature, Opaque: s.opaque})
	}
	return nil
}

func (a *App) workbuddyChatStream(input io.Reader, output io.Writer, plan *workbuddyChatPlan) error {
	state := newWorkBuddyChatStreamState(plan)
	err := readSSE(input, func(event sseEvent) error {
		value, _ := event.data()
		if value == nil {
			for _, line := range event.lines {
				if data, ok := strings.CutPrefix(line, "data:"); ok && strings.TrimSpace(data) == "[DONE]" {
					state.doneMarker = true
					return nil
				}
			}
			return nil
		}
		if detail := parseError(value); detail != nil {
			return fmt.Errorf("Copilot Chat stream error: %s", str(detail["message"]))
		}
		if id := str(value["id"]); id != "" {
			state.responseID = workbuddyResponseID(id)
		}
		if model := str(value["model"]); model != "" {
			state.model = workbuddyRouteClientID(plan.route)
		}
		if created := int64(number(value["created"])); created > 0 {
			state.created = created
		}
		if usage := obj(value["usage"]); usage != nil {
			state.usage = workbuddyChatUsage(usage)
		}
		if err := state.start(output); err != nil {
			return err
		}
		for _, raw := range arr(value["choices"]) {
			choice := obj(raw)
			if int(number(choice["index"])) != 0 {
				continue
			}
			delta := obj(choice["delta"])
			if opaque := str(delta["reasoning_opaque"]); opaque != "" {
				state.opaque = opaque
			}
			if reasoning := chatReasoning(delta); reasoning != "" {
				if err := state.reasoningDelta(output, reasoning); err != nil {
					return err
				}
			}
			if text := str(delta["content"]); text != "" {
				if err := state.textDelta(output, text); err != nil {
					return err
				}
			}
			for _, call := range arr(delta["tool_calls"]) {
				if err := state.toolDelta(output, obj(call)); err != nil {
					return err
				}
			}
			if finish := str(choice["finish_reason"]); finish != "" {
				state.finish = finish
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !state.doneMarker || state.finish == "" {
		return io.ErrUnexpectedEOF
	}
	if err := state.finishOutput(output); err != nil {
		return err
	}
	status, incomplete := workbuddyResponseStatus(state.finish)
	if state.usage == nil {
		state.usage = workbuddyChatUsage(nil)
	}
	response := state.base(status, state.completedOutput())
	if incomplete != "" {
		response["incomplete_details"] = object{"reason": incomplete}
		return writeWorkBuddyResponseEvent(output, "response.incomplete", object{"response": response})
	}
	return writeWorkBuddyResponseEvent(output, "response.completed", object{"response": response})
}
