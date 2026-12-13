package bridge

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

func workbuddyNeonRoute() workbuddyModel {
	model := object{
		"id": "gemini-4-neon", "name": "Gemini 4 Neon", "vendor": "Google",
		"capabilities": object{"type": "chat", "supports": object{"streaming": true, "tool_calls": true, "vision": true, "reasoning_effort": []any{"low", "medium", "high", "xhigh"}}, "limits": object{"max_prompt_tokens": 983040, "max_output_tokens": 65536}},
	}
	return workbuddyModel{ID: "gemini-4-neon", Name: "Gemini 4 Neon", Format: "chat", Endpoint: "/chat/completions", Model: model, Input: 983040, Output: 65536, Efforts: []string{"low", "medium", "high", "xhigh"}}
}

func workbuddyIdentityNames(t *testing.T, names ...string) antigravityToolNames {
	t.Helper()
	mapping, err := antigravityNameMap(names)
	if err != nil {
		t.Fatal(err)
	}
	return mapping
}

func TestWorkBuddyResponsesMessageShorthandIsValidForNeonFacade(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	body := object{"model": route.ID, "input": []any{
		object{"role": "developer", "content": "developer context"},
		object{"role": "user", "content": []any{object{"type": "input_text", "text": "hello"}}},
		object{"role": "assistant", "content": "prior answer"},
		"follow-up",
	}}
	payload, _, err := a.workbuddyChatRequest(t.Context(), body, route, workbuddyIdentityNames(t))
	if err != nil {
		t.Fatal(err)
	}
	messages := arr(payload["messages"])
	if len(messages) != 4 || obj(messages[0])["role"] != "system" || obj(messages[0])["content"] != "developer context" ||
		obj(messages[1])["role"] != "user" || obj(messages[1])["content"] != "hello" ||
		obj(messages[2])["role"] != "assistant" || obj(messages[2])["content"] != "prior answer" || obj(messages[3])["content"] != "follow-up" {
		t.Fatalf("Responses message shorthand was not normalized: %#v", messages)
	}
}

func TestWorkBuddyResponsesMessageShorthandFailsClosedOnInvalidShapes(t *testing.T) {
	for name, item := range map[string]any{
		"missing-content": object{"role": "user"},
		"missing-role":    object{"content": "hello"},
		"unknown-role":    object{"role": "tool", "content": "hello"},
		"function-like":   object{"call_id": "call", "output": "hello"},
	} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t, nil)
			_, _, err := a.workbuddyChatRequest(t.Context(), object{"model": "gemini-4-neon", "input": []any{item}}, workbuddyNeonRoute(), workbuddyIdentityNames(t))
			if err == nil || !strings.Contains(err.Error(), `input type ""`) {
				t.Fatalf("invalid untyped item was accepted: %#v, %v", item, err)
			}
		})
	}
}

func TestWorkBuddyResponsesToNeonChatPreservesHarnessImagesAndSignature(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	envelope := encodeWorkBuddyChatEnvelope("gemini-4-neon", "opaque-old", map[string]string{"call-1": "sig-old"})
	body := object{
		"model": "gemini-4-neon", "stream": true, "max_output_tokens": 2048,
		"instructions":        "official WorkBuddy harness",
		"reasoning":           object{"effort": "xhigh", "summary": "auto"},
		"parallel_tool_calls": true,
		"tools": []any{object{"type": "function", "name": "read_file", "description": "Read", "parameters": object{
			"type": "object", "properties": object{
				"allow":  object{"type": "boolean", "enum": []any{true}},
				"mode":   object{"type": "string", "enum": []any{"a", 1, "b"}},
				"secret": object{"type": "string", "encrypted": true},
			}, "additionalProperties": false,
		}, "strict": true}},
		"tool_choice": object{"type": "function", "name": "read_file"},
		"input": []any{
			object{"type": "message", "role": "user", "content": []any{object{"type": "input_text", "text": "inspect"}, object{"type": "input_image", "image_url": "data:image/png;base64,cG5n"}}},
			object{"type": "reasoning", "summary": []any{object{"type": "summary_text", "text": "previous thought"}}, "encrypted_content": envelope},
			object{"type": "function_call", "id": "fc-1", "call_id": "call-1", "name": "read_file", "arguments": `{"path":"a"}`},
			object{"type": "function_call_output", "call_id": "call-1", "output": []any{object{"type": "input_text", "text": "ok"}, object{"type": "input_image", "image_url": "data:image/png;base64,b3V0"}}},
		},
	}
	payload, plan, err := a.workbuddyChatRequest(t.Context(), body, route, workbuddyIdentityNames(t, "read_file"))
	if err != nil {
		t.Fatal(err)
	}
	if plan == nil || payload["model"] != "gemini-4-neon" || payload["stream"] != true || payload["max_tokens"] != 2048 || payload["reasoning_effort"] != "xhigh" {
		t.Fatalf("bad Chat request: %#v", payload)
	}
	if nested(payload, "tool_choice", "function", "name") != "read_file" || payload["parallel_tool_calls"] != true || nested(payload, "stream_options", "include_usage") != true {
		t.Fatalf("tool/stream options changed: %#v", payload)
	}
	parameters := obj(nested(arr(payload["tools"])[0], "function", "parameters"))
	if obj(nested(parameters, "properties", "allow"))["enum"] != nil || !strings.Contains(str(nested(parameters, "properties", "allow", "description")), "true") {
		t.Fatalf("Gemini boolean enum was not narrowed: %#v", parameters)
	}
	if !reflect.DeepEqual(arr(nested(parameters, "properties", "mode", "enum")), []any{"a", "b"}) || nested(parameters, "properties", "secret", "encrypted") != nil {
		t.Fatalf("Gemini schema cleanup was too broad or incomplete: %#v", parameters)
	}
	messages := arr(payload["messages"])
	if len(messages) != 5 || obj(messages[0])["role"] != "system" || obj(messages[1])["role"] != "user" || obj(messages[2])["role"] != "assistant" || obj(messages[3])["role"] != "tool" || obj(messages[4])["role"] != "user" {
		t.Fatalf("message order changed: %#v", messages)
	}
	assistant := obj(messages[2])
	call := obj(arr(assistant["tool_calls"])[0])
	if assistant["reasoning_content"] != "previous thought" || assistant["reasoning_opaque"] != "opaque-old" || nested(call, "extra_content", "google", "thought_signature") != "sig-old" {
		t.Fatalf("reasoning/signature was not restored: %#v", assistant)
	}
	if len(arr(obj(messages[4])["content"])) != 2 || nested(arr(obj(messages[4])["content"])[1], "image_url", "url") != "data:image/png;base64,b3V0" {
		t.Fatalf("tool-result image was not preserved: %#v", messages[4])
	}
}

func TestWorkBuddyNeonChatNonStreamReturnsResponsesAndReplaysSignature(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	route.ClientID = "Gemini 4 Neon · Kobashi"
	_, plan, err := a.workbuddyChatRequest(t.Context(), object{"model": route.ID, "input": "hi"}, route, workbuddyIdentityNames(t, "read_file"))
	if err != nil {
		t.Fatal(err)
	}
	chat := object{
		"id": "chatcmpl-neon", "created": 10, "model": "gemini-4-neon",
		"choices": []any{object{"index": 0, "finish_reason": "tool_calls", "message": object{
			"role": "assistant", "reasoning_text": "think", "reasoning_opaque": "opaque-new", "content": "answer",
			"tool_calls": []any{object{"id": "call-new", "type": "function", "function": object{"name": "read_file", "arguments": `{"path":"b"}`}, "extra_content": object{"google": object{"thought_signature": "sig-new"}}}},
		}}},
		"usage": object{"prompt_tokens": 12, "completion_tokens": 5, "total_tokens": 17, "prompt_tokens_details": object{"cached_tokens": 3}, "completion_tokens_details": object{"reasoning_tokens": 2}},
	}
	response, err := a.workbuddyChatResponse(chat, plan)
	if err != nil {
		t.Fatal(err)
	}
	if response["status"] != "completed" || response["model"] != route.ClientID || nested(response, "usage", "input_tokens") != int64(12) || nested(response, "usage", "input_tokens_details", "cached_tokens") != int64(3) {
		t.Fatalf("bad Responses envelope: %#v", response)
	}
	output := arr(response["output"])
	if len(output) != 3 || obj(output[0])["type"] != "reasoning" || obj(output[1])["type"] != "message" || obj(output[2])["type"] != "function_call" {
		t.Fatalf("bad output: %#v", output)
	}
	part := obj(arr(obj(output[1])["content"])[0])
	if part["annotations"] == nil || nested(output[2], "extra_content", "google", "thought_signature") != "sig-new" {
		t.Fatalf("strict text/signature fields missing: %#v", output)
	}
	encrypted := str(obj(output[0])["encrypted_content"])
	decoded, ok := decodeWorkBuddyChatEnvelope(encrypted, "gemini-4-neon")
	if !ok || decoded.Opaque != "opaque-new" || decoded.Signatures["call-new"] != "sig-new" {
		t.Fatalf("bad reasoning carrier: %#v", decoded)
	}
	request := object{"model": route.ID, "input": []any{object{"type": "function_call_output", "call_id": "call-new", "output": "done"}}}
	replayed, _, err := a.workbuddyChatRequest(t.Context(), request, route, workbuddyIdentityNames(t, "read_file"))
	if err != nil {
		t.Fatal(err)
	}
	messages := arr(replayed["messages"])
	if len(messages) != 2 || nested(arr(obj(messages[0])["tool_calls"])[0], "extra_content", "google", "thought_signature") != "sig-new" || obj(messages[0])["reasoning_opaque"] != "opaque-new" {
		t.Fatalf("history fallback did not restore signature: %#v", messages)
	}
}

func parseWorkBuddyResponseEvents(t *testing.T, data string) []object {
	t.Helper()
	events := []object{}
	if err := readSSE(strings.NewReader(data), func(event sseEvent) error {
		value, name := event.data()
		if value != nil {
			if value["type"] == nil {
				value["type"] = name
			}
			events = append(events, value)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return events
}

func TestWorkBuddyNeonChatStreamBuildsCompleteResponsesLifecycle(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	route.ClientID = "Gemini 4 Neon · Kobashi"
	_, plan, err := a.workbuddyChatRequest(t.Context(), object{"model": route.ID, "stream": true, "input": "hi"}, route, workbuddyIdentityNames(t, "read_file"))
	if err != nil {
		t.Fatal(err)
	}
	frames := []object{
		{"id": "chatcmpl-stream", "created": 11, "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": object{"reasoning_opaque": "opaque-stream"}}}},
		{"id": "chatcmpl-stream", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": object{"reasoning_text": "think "}}}},
		{"id": "chatcmpl-stream", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": object{"content": "hello"}}}},
		{"id": "chatcmpl-stream", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": object{"tool_calls": []any{object{"index": 0, "id": "call-s", "function": object{"name": "read_", "arguments": ""}, "extra_content": object{"google": object{"thought_signature": "sig-stream"}}}}}}}},
		{"id": "chatcmpl-stream", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": object{"tool_calls": []any{object{"index": 0, "function": object{"name": "file", "arguments": `{"path":`}}}}}}},
		{"id": "chatcmpl-stream", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": object{"tool_calls": []any{object{"index": 0, "function": object{"arguments": `"a"}`}}}}, "finish_reason": "tool_calls"}}},
		{"id": "chatcmpl-stream", "model": "gemini-4-neon", "choices": []any{}, "usage": object{"prompt_tokens": 10, "completion_tokens": 4, "total_tokens": 14}},
	}
	var source strings.Builder
	for _, frame := range frames {
		fmt.Fprintf(&source, "data: %s\n\n", jsonBytes(frame))
	}
	source.WriteString("data: [DONE]\n\n")
	var output bytes.Buffer
	if err := a.workbuddyChatStream(strings.NewReader(source.String()), &output, plan); err != nil {
		t.Fatal(err)
	}
	events := parseWorkBuddyResponseEvents(t, output.String())
	types := []string{}
	for _, event := range events {
		types = append(types, str(event["type"]))
	}
	for _, required := range []string{"response.created", "response.reasoning_summary_text.delta", "response.output_text.delta", "response.function_call_arguments.delta", "response.output_item.done", "response.completed"} {
		if !contains(types, required) {
			t.Fatalf("missing %s in %v\n%s", required, types, output.String())
		}
	}
	completed := events[len(events)-1]
	if completed["type"] != "response.completed" || nested(completed, "response", "status") != "completed" || nested(completed, "response", "model") != route.ClientID || number(nested(completed, "response", "usage", "input_tokens")) != 10 {
		t.Fatalf("bad terminal event: %#v", completed)
	}
	completedOutput := arr(nested(completed, "response", "output"))
	if len(completedOutput) != 3 || obj(completedOutput[0])["type"] != "reasoning" || obj(completedOutput[1])["type"] != "message" || obj(completedOutput[2])["type"] != "function_call" {
		t.Fatalf("completed output/index ordering changed: %#v", completedOutput)
	}
	if obj(arr(obj(completedOutput[1])["content"])[0])["annotations"] == nil || obj(completedOutput[2])["name"] != "read_file" || nested(completedOutput[2], "extra_content", "google", "thought_signature") != "sig-stream" {
		t.Fatalf("strict output fields/signature missing: %#v", completedOutput)
	}
	carrier, ok := decodeWorkBuddyChatEnvelope(str(obj(completedOutput[0])["encrypted_content"]), "gemini-4-neon")
	if !ok || carrier.Opaque != "opaque-stream" || carrier.Signatures["call-s"] != "sig-stream" {
		t.Fatalf("stream carrier invalid: %#v", carrier)
	}
}

func TestWorkBuddyNeonChatTruncatedStreamNeverCompletes(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	_, plan, err := a.workbuddyChatRequest(t.Context(), object{"model": route.ID, "stream": true, "input": "hi"}, route, workbuddyIdentityNames(t))
	if err != nil {
		t.Fatal(err)
	}
	source := "data: " + string(jsonBytes(object{"id": "chatcmpl-cut", "model": route.ID, "choices": []any{object{"index": 0, "delta": object{"content": "partial"}}}})) + "\n\n"
	var output bytes.Buffer
	err = a.workbuddyChatStream(strings.NewReader(source), &output, plan)
	if !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(output.String(), "response.completed") {
		t.Fatalf("truncated stream was presented as success: %v\n%s", err, output.String())
	}
}

func TestWorkBuddyChatHistoryIsBoundedAmbiguitySafeAndEpochScoped(t *testing.T) {
	a := testApp(t, nil)
	history, scope := a.chatHistory()
	history.record(scope, "gemini-4-neon", "same", workbuddyCachedCall{Name: "one", Arguments: `{}`, Signature: "a"})
	history.record(scope, "gemini-4-neon", "same", workbuddyCachedCall{Name: "two", Arguments: `{}`, Signature: "b"})
	if _, _, err := history.lookup(scope, "gemini-4-neon", "same"); err == nil {
		t.Fatal("ambiguous call ID was silently restored")
	}
	for i := 0; i < workbuddyChatHistoryLimit+2; i++ {
		history.record(scope, "gemini-4-neon", fmt.Sprintf("call-%d", i), workbuddyCachedCall{Name: "tool", Arguments: `{}`})
	}
	if _, ok, _ := history.lookup(scope, "gemini-4-neon", "call-0"); ok {
		t.Fatal("bounded history did not evict its oldest call")
	}
	history.record(scope, "gemini-4-neon", "too-large", workbuddyCachedCall{Name: "tool", Arguments: strings.Repeat("x", workbuddyChatHistoryValueLimit+1)})
	if _, ok, _ := history.lookup(scope, "gemini-4-neon", "too-large"); ok {
		t.Fatal("oversized tool history was retained")
	}
	a.mu.Lock()
	a.resetServiceLocked("workbuddy")
	a.mu.Unlock()
	_, next := a.chatHistory()
	if next == scope {
		t.Fatal("WorkBuddy epoch did not change")
	}
	if _, ok, err := history.lookup(next, "gemini-4-neon", "call-1"); err != nil || ok {
		t.Fatalf("history crossed WorkBuddy epoch: %v %v", ok, err)
	}
}

func TestWorkBuddyChatFileRejectionsAndTextInput(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	for _, file := range []object{
		{"type": "input_file", "file_id": "file-external"},
		{"type": "input_file", "file_url": "https://example.test/user.pdf"},
		{"type": "input_file", "file_data": "file:///tmp/private.pdf"},
		{"type": "input_file", "file_data": "data:application/zip;base64,c2FtcGxl"},
		{"type": "input_file", "file_data": "data:text/plain;base64,/w=="},
	} {
		for _, tool := range []bool{false, true} {
			var input []any
			if tool {
				input = []any{object{"type": "function_call", "call_id": "c", "name": "read", "arguments": "{}"}, object{"type": "function_call_output", "call_id": "c", "output": []any{file}}}
			} else {
				input = []any{object{"role": "user", "content": []any{file}}}
			}
			if _, _, err := a.workbuddyChatRequest(t.Context(), object{"input": input}, route, workbuddyIdentityNames(t)); err == nil {
				t.Fatalf("silently accepted unrepresentable file, tool=%v", tool)
			}
		}
	}
	file := object{"type": "input_file", "filename": "display.txt", "file_data": "data:text/plain;charset=utf-8;base64,aGVsbG8="}
	format := object{"type": "json_schema", "name": " answer", "strict": true, "schema": object{"type": "object", "properties": object{}}}
	request := object{"input": []any{object{"role": "user", "content": []any{file}}}, "text": object{"format": format}}
	chat, _, err := a.workbuddyChatRequest(t.Context(), request, route, workbuddyIdentityNames(t))
	if err != nil || !strings.Contains(str(obj(arr(chat["messages"])[0])["content"]), "hello") || nested(chat, "response_format", "json_schema", "strict") != true {
		t.Fatalf("lost text attachment or structured output format: %v, %#v", err, chat)
	}
	request["previous_response_id"] = "resp_previous"
	if _, _, err := a.workbuddyChatRequest(t.Context(), request, route, workbuddyIdentityNames(t)); err == nil {
		t.Fatal("returned a fresh chat for unresolved stored history")
	}
}

func TestWorkBuddyChatStreamRetainsSignatureOnlyAndBufferedToolDeltas(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	_, plan, err := a.workbuddyChatRequest(t.Context(), object{"input": "hi"}, route, workbuddyIdentityNames(t, "read"))
	if err != nil {
		t.Fatal(err)
	}
	var stream strings.Builder
	frames := []object{
		{"choices": []any{object{"delta": object{"tool_calls": []any{object{"index": 0, "function": object{"arguments": "{"}}}}}}},
		{"choices": []any{object{"delta": object{"tool_calls": []any{object{"index": 0, "id": "c", "function": object{"name": "read", "arguments": "}"}, "extra_content": object{"google": object{"thought_signature": "sig"}}}}}, "finish_reason": "tool_calls"}}},
	}
	for _, frame := range frames {
		fmt.Fprintf(&stream, "data: %s\n\n", jsonBytes(frame))
	}
	stream.WriteString("data: [DONE]\n\n")
	var output bytes.Buffer
	if err := a.workbuddyChatStream(strings.NewReader(stream.String()), &output, plan); err != nil {
		t.Fatal(err)
	}
	var deltas strings.Builder
	var signature string
	for _, event := range parseWorkBuddyResponseEvents(t, output.String()) {
		if event["type"] == "response.function_call_arguments.delta" {
			deltas.WriteString(str(event["delta"]))
		}
		if event["type"] == "response.completed" {
			for _, item := range arr(nested(event, "response", "output")) {
				if envelope, ok := decodeWorkBuddyChatEnvelope(str(obj(item)["encrypted_content"]), route.ID); ok {
					signature = envelope.Signatures["c"]
				}
			}
		}
	}
	if deltas.String() != "{}" || signature != "sig" {
		t.Fatalf("tool deltas=%q; envelope signature=%q", deltas.String(), signature)
	}
}

func TestWorkBuddyChatStreamForwardsFailureAndRejectsDamagedData(t *testing.T) {
	a := testApp(t, nil)
	_, plan, err := a.workbuddyChatRequest(t.Context(), object{"input": "hello"}, workbuddyNeonRoute(), workbuddyIdentityNames(t))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	failure := "event: error\ndata: {\"code\":\"rate_limit_exceeded\",\"message\":\"try later\"}\n\n"
	if err := a.workbuddyChatStream(strings.NewReader(failure), &output, plan); err != nil {
		t.Fatal(err)
	}
	events := parseWorkBuddyResponseEvents(t, output.String())
	final := events[len(events)-1]
	if final["type"] != "response.failed" || nested(final, "response", "error", "message") != "try later" || nested(final, "response", "error", "code") != "rate_limit_exceeded" {
		t.Fatalf("lost structured failure: %s", output.String())
	}
	output.Reset()
	damaged := "data: {broken\n\ndata: {\"choices\":[{\"index\":0,\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	if err := a.workbuddyChatStream(strings.NewReader(damaged), &output, plan); err == nil || strings.Contains(output.String(), "response.completed") {
		t.Fatal("ignored damaged SSE frame")
	}
}

func TestWorkBuddyChatCachedInvocationsStayWithUpstreamModel(t *testing.T) {
	a := testApp(t, nil)
	history, scope := a.chatHistory()
	call := workbuddyCachedCall{Name: "read", Arguments: "{}", Signature: "first"}
	history.record(scope, "gemini-first", "same", call)
	if _, found, err := history.lookup(scope, "gemini-second", "same"); err != nil || found {
		t.Fatal("tool call leaked across models")
	}
	call.Signature = "second"
	history.record(scope, "gemini-second", "same", call)
	first, ok, err := history.lookup(scope, "gemini-first", "same")
	if err != nil || !ok || first.Signature != "first" {
		t.Fatalf("reused call ID damaged original model's history: %v, %v", first, err)
	}
}

func TestWorkBuddyChatRefusalIsVisibleInStreamAndSnapshot(t *testing.T) {
	a := testApp(t, nil)
	route := workbuddyNeonRoute()
	_, plan, err := a.workbuddyChatRequest(t.Context(), object{"input": "question"}, route, workbuddyIdentityNames(t))
	if err != nil {
		t.Fatal(err)
	}
	message := object{"role": "assistant", "content": "context", "refusal": "declined"}
	choices := []any{object{"finish_reason": "content_filter", "message": message}}
	snap, err := a.workbuddyChatResponse(object{"id": "chat-one", "choices": choices}, plan)
	if err != nil {
		t.Fatal(err)
	}
	if content := arr(nested(arr(snap["output"])[0], "content")); len(content) != 2 || obj(content[1])["refusal"] != "declined" {
		t.Fatalf("missing refusal in JSON: %#v", snap)
	}
	frame := object{"id": "chat-one", "choices": []any{object{"index": 0, "finish_reason": "content_filter", "delta": message}}}
	stream := "data: " + string(jsonBytes(frame)) + "\n\ndata: [DONE]\n\n"
	var output bytes.Buffer
	if err := a.workbuddyChatStream(strings.NewReader(stream), &output, plan); err != nil {
		t.Fatal(err)
	}
	events := parseWorkBuddyResponseEvents(t, output.String())
	if !strings.Contains(output.String(), "response.refusal.delta") || !strings.Contains(output.String(), "response.refusal.done") || events[len(events)-1]["type"] != "response.incomplete" {
		t.Fatalf("missing incomplete/refusal events: %s", output.String())
	}
	outputs := arr(nested(events[len(events)-1], "response", "output"))
	got := arr(nested(outputs[0], "content"))
	if len(got) != 2 || obj(got[0])["text"] != "context" || obj(got[1])["refusal"] != "declined" {
		t.Fatalf("incomplete terminal snapshot %#v", got)
	}
}
