package bridge

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

func antigravityUsage(usage object) object {
	input, output := int64(number(usage["prompt_tokens"])), int64(number(usage["completion_tokens"]))
	thought := int64(number(nested(usage, "completion_tokens_details", "reasoning_tokens")))
	cached := int64(number(nested(usage, "prompt_tokens_details", "cached_tokens")))
	return object{"promptTokenCount": input, "candidatesTokenCount": max(0, output-thought), "thoughtsTokenCount": thought, "cachedContentTokenCount": cached, "totalTokenCount": input + output}
}
func antigravityFinish(reason string) string {
	switch reason {
	case "stop", "tool_calls", "function_call":
		return "STOP"
	case "length":
		return "MAX_TOKENS"
	case "content_filter":
		return "SAFETY"
	default:
		return "OTHER"
	}
}
func antigravityToolPart(id, name, args, signature string, names antigravityToolNames) (object, error) {
	name = names.original(name)
	if name == "" {
		return nil, errors.New("Upstream tool call has no name")
	}
	if args == "" {
		args = "{}"
	}
	input, err := readObject(strings.NewReader(args), 8<<20)
	if err != nil {
		return nil, fmt.Errorf("Invalid arguments for tool %s", name)
	}
	call := object{"name": name, "args": input}
	if id != "" {
		call["id"] = id
	}
	part := object{"functionCall": call}
	if signature != "" {
		part["thoughtSignature"] = signature
	}
	return part, nil
}
func antigravityEnvelope(model, id string, parts []any, finish string, usage object) object {
	candidate := object{"index": 0, "content": object{"role": "model", "parts": parts}}
	if finish != "" {
		candidate["finishReason"] = antigravityFinish(finish)
	}
	out := object{"candidates": []any{candidate}, "modelVersion": model}
	if id != "" {
		out["responseId"] = id
	}
	if usage != nil {
		out["usageMetadata"] = antigravityUsage(usage)
	}
	return out
}
func antigravityChatResponse(body object, route antigravityModel, names antigravityToolNames) (object, error) {
	choices := arr(body["choices"])
	if len(choices) == 0 || obj(nested(choices[0], "message")) == nil {
		return nil, errors.New("Copilot returned no assistant message")
	}
	choice := obj(choices[0])
	message := obj(choice["message"])
	parts := []any{}
	if thought, opaque := chatReasoning(message), str(message["reasoning_opaque"]); thought != "" || opaque != "" {
		part := object{"thought": true, "text": thought}
		if opaque != "" {
			part["thoughtSignature"] = antigravityOpaqueSignature(str(route.Model["id"]), opaque)
		}
		parts = append(parts, part)
	}
	for _, field := range []string{"content", "refusal"} {
		if value := str(message[field]); value != "" {
			parts = append(parts, object{"text": value})
		}
	}
	for _, cv := range arr(message["tool_calls"]) {
		c := obj(cv)
		part, err := antigravityToolPart(str(c["id"]), str(nested(c, "function", "name")), str(nested(c, "function", "arguments")), str(nested(c, "extra_content", "google", "thought_signature")), names)
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}
	if str(choice["finish_reason"]) == "" {
		return nil, errors.New("Copilot response did not complete")
	}
	return antigravityEnvelope(route.ID, str(body["id"]), parts, str(choice["finish_reason"]), obj(body["usage"])), nil
}

func antigravityChatStream(input io.Reader, output io.Writer, route antigravityModel, names antigravityToolNames) error {
	type call struct {
		id, name, signature string
		arguments           strings.Builder
	}
	calls := map[int]*call{}
	id, finish, opaque := "", "", ""
	var usage object
	send := func(parts []any, reason string, usage object) error {
		_, err := fmt.Fprintf(output, "data: %s\n\n", jsonBytes(antigravityEnvelope(route.ID, id, parts, reason, usage)))
		if err == nil {
			if f, ok := output.(interface{ Flush() }); ok {
				f.Flush()
			}
		}
		return err
	}
	err := readSSE(input, func(event sseEvent) error {
		value, _ := event.data()
		if value == nil {
			for _, line := range event.lines {
				if data, ok := strings.CutPrefix(line, "data:"); ok && strings.TrimSpace(data) != "" && strings.TrimSpace(data) != "[DONE]" {
					return errors.New("Invalid Copilot SSE JSON")
				}
			}
			return nil
		}
		if e := parseError(value); e != nil {
			return fmt.Errorf("Copilot stream error: %s", str(e["message"]))
		}
		if s := str(value["id"]); s != "" {
			id = s
		}
		if u := obj(value["usage"]); u != nil {
			usage = u
		}
		for _, cv := range arr(value["choices"]) {
			c := obj(cv)
			if number(c["index"]) != 0 {
				continue
			}
			d := obj(c["delta"])
			if s := str(d["reasoning_opaque"]); s != "" {
				opaque = s
			}
			if s := chatReasoning(d); s != "" {
				if err := send([]any{object{"thought": true, "text": s}}, "", nil); err != nil {
					return err
				}
			}
			for _, field := range []string{"content", "refusal"} {
				if s := str(d[field]); s != "" {
					if err := send([]any{object{"text": s}}, "", nil); err != nil {
						return err
					}
				}
			}
			for _, tv := range arr(d["tool_calls"]) {
				t := obj(tv)
				n := int(number(t["index"]))
				if n < 0 || n >= 512 {
					return errors.New("Invalid streamed tool index")
				}
				state := calls[n]
				if state == nil {
					state = &call{}
					calls[n] = state
				}
				if s := str(t["id"]); s != "" {
					if state.id != "" && state.id != s {
						return errors.New("Upstream tool ID changed mid-stream")
					}
					state.id = s
				}
				if s := str(nested(t, "function", "name")); s != "" {
					state.name += s
				}
				if s := str(nested(t, "function", "arguments")); s != "" {
					if state.arguments.Len()+len(s) > 8<<20 {
						return errors.New("Tool arguments exceed limit")
					}
					state.arguments.WriteString(s)
				}
				if s := str(nested(t, "extra_content", "google", "thought_signature")); s != "" {
					state.signature = s
				}
			}
			if s := str(c["finish_reason"]); s != "" {
				finish = s
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if finish == "" {
		return errors.New("Copilot stream ended before completion")
	}
	parts := []any{}
	if opaque != "" {
		parts = append(parts, object{"thought": true, "text": "", "thoughtSignature": antigravityOpaqueSignature(str(route.Model["id"]), opaque)})
	}
	indices := []int{}
	for n := range calls {
		indices = append(indices, n)
	}
	sort.Ints(indices)
	for _, n := range indices {
		c := calls[n]
		part, err := antigravityToolPart(c.id, c.name, c.arguments.String(), c.signature, names)
		if err != nil {
			return err
		}
		parts = append(parts, part)
	}
	return send(parts, finish, usage)
}
