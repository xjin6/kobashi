package bridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	chatFinishFrame = "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	chatUsageFrame  = "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":11,\"completion_tokens\":3}}\n\n"
	chatDoneFrame   = "data: [DONE]\n\n"
)

type convertedStream struct {
	name, terminal, usage string
	run                   func(io.Reader, io.Writer) error
}

func convertedChatStreams(t *testing.T) []convertedStream {
	t.Helper()
	a := testApp(t, nil)
	payload, plan, err := a.workbuddyChatRequest(t.Context(), object{"input": "hi", "tools": []any{object{"type": "function", "name": "read_file"}}}, workbuddyNeonRoute(), workbuddyIdentityNames(t, "read_file"))
	if err != nil {
		t.Fatal(err)
	}
	route := antigravityModels([]object{antigravityTestModel()})[0]
	return []convertedStream{
		{"Claude", `"type":"message_stop"`, `"input_tokens":11`, func(r io.Reader, w io.Writer) error {
			return translateClaudeStream("chat", r, w, "client", "backend", 1, arr(payload["tools"])...)
		}},
		{"WorkBuddy", `"type":"response.completed"`, `"input_tokens":11`, func(r io.Reader, w io.Writer) error { return a.workbuddyChatStream(r, w, plan) }},
		{"GenAI", `"finishReason":"STOP"`, `"promptTokenCount":11`, func(r io.Reader, w io.Writer) error {
			return antigravityChatStream(r, w, route, antigravityToolNames{})
		}},
	}
}

// Keep the transport open after the terminal event. A converter waiting for
// EOF would otherwise appear correct when tested only with strings.Reader.
func TestConvertedStreamsFinishBeforeTransportCloses(t *testing.T) {
	streams := append(convertedChatStreams(t), convertedStream{"ClaudeResponses", `"type":"message_stop"`, `"input_tokens":11`, func(r io.Reader, w io.Writer) error {
		return translateClaudeStream("responses", r, w, "client", "backend", 1)
	}})
	for _, adapter := range streams {
		t.Run(adapter.name, func(t *testing.T) {
			input := chatFinishFrame + chatUsageFrame + chatDoneFrame
			if adapter.name == "ClaudeResponses" {
				input = "event: response.completed\ndata: {\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":11}}}\n\n"
			}
			var out bytes.Buffer
			r, w := io.Pipe()
			defer r.Close()
			defer w.Close()
			done := make(chan error, 1)
			go func() { done <- adapter.run(r, &out) }()
			if _, err := io.WriteString(w, input+input); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err != nil || strings.Count(out.String(), adapter.terminal) != 1 || !strings.Contains(out.String(), adapter.usage) {
					t.Fatal(err, out.String())
				}
			case <-time.After(2 * time.Second):
				_ = w.Close()
				<-done
				t.Fatal("waited for EOF after a complete terminal event")
			}
		})
	}
}

func TestConvertedChatErrorOrInterruptionNeverCompletes(t *testing.T) {
	for _, adapter := range convertedChatStreams(t) {
		t.Run(adapter.name, func(t *testing.T) {
			for name, input := range map[string]string{
				"changed ID":     chatToolFrame(0, "a", "read_", "{", "") + chatToolFrame(0, "b", "file", "}", "") + chatFinishFrame + chatDoneFrame,
				"reused ID":      chatToolFrame(0, "a", "read_file", "{}", "") + chatToolFrame(1, "a", "read_file", "{}", "") + chatFinishFrame + chatDoneFrame,
				"named failure":  chatFinishFrame + "event: error\ndata: {\"code\":\"overloaded\",\"message\":\"try later\"}\n\n" + chatDoneFrame,
				"damaged frame":  chatFinishFrame + "data: {\"choices\":",
				"partial marker": chatFinishFrame + "data: [DONE]",
				"early EOF":      "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n",
			} {
				t.Run(name, func(t *testing.T) {
					var out bytes.Buffer
					err := adapter.run(strings.NewReader(input), &out)
					if strings.Contains(out.String(), adapter.terminal) || (err == nil && !strings.Contains(out.String(), `"type":"response.failed"`)) {
						t.Fatal(err, out.String())
					}
				})
			}
			var out bytes.Buffer
			err := adapter.run(io.MultiReader(strings.NewReader(chatFinishFrame), cancelledStream{}), &out)
			if !errors.Is(err, context.Canceled) || strings.Contains(out.String(), adapter.terminal) {
				t.Fatal(err, out.String())
			}
			if adapter.name == "WorkBuddy" {
				for _, input := range []string{chatDoneFrame, chatFinishFrame, chatDoneFrame + chatFinishFrame} {
					out.Reset()
					if err := adapter.run(strings.NewReader(input), &out); !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(out.String(), adapter.terminal) {
						t.Fatal(err, out.String())
					}
				}
			}
		})
	}
}

type cancelledStream struct{}

func (cancelledStream) Read([]byte) (int, error) { return 0, context.Canceled }

func chatToolFrame(index int, id, name, args, signature string) string {
	call := object{"index": index, "function": object{"name": name, "arguments": args}}
	if id != "" {
		call["id"] = id
	}
	if signature != "" {
		call["extra_content"] = object{"google": object{"thought_signature": signature}}
	}
	return "data: " + string(jsonBytes(object{"choices": []any{object{"index": 0, "delta": object{"tool_calls": []any{call}}}}})) + "\n\n"
}

func TestChatToolNamesWaitForUnambiguousDeclarations(t *testing.T) {
	a := testApp(t, nil)
	for _, client := range []string{"Claude", "WorkBuddy"} {
		t.Run(client, func(t *testing.T) {
			const original = "plugin.read"
			names := workbuddyIdentityNames(t, "read", "read_file", original)
			alias := names.wire(original)
			tools := []any{}
			for _, name := range []string{"read", "read_file", alias} {
				tools = append(tools, object{"type": "function", "name": name})
			}
			req, plan, err := a.workbuddyChatRequest(t.Context(), object{"input": "hi", "tools": tools}, workbuddyNeonRoute(), names)
			if err != nil {
				t.Fatal(err)
			}
			source := chatToolFrame(0, "a", "read", "{", "") +
				chatToolFrame(1, "b", alias[:9], "{", "") +
				chatToolFrame(1, "", alias[9:], "}", "sig-b") +
				chatToolFrame(0, "", "_file", "}", "sig-a") +
				chatToolFrame(2, "c", "read", "", "") +
				strings.Replace(chatFinishFrame, "stop", "tool_calls", 1) + chatDoneFrame
			var out bytes.Buffer
			if client == "Claude" {
				err = translateClaudeStream("chat", strings.NewReader(source), &out, "client", "gemini", 1, arr(req["tools"])...)
			} else {
				err = a.workbuddyChatStream(strings.NewReader(source), &out, plan)
			}
			if err != nil {
				t.Fatal(err)
			}
			expected := map[string]string{"a": "read_file", "b": alias, "c": "read"}
			if client == "WorkBuddy" {
				expected["b"] = original
			}
			seen := map[string]int{}
			order := ""
			for _, raw := range serviceStreamEvents(out.String()) {
				event := obj(raw)
				item := obj(event["content_block"])
				id := str(item["id"])
				if client == "WorkBuddy" {
					item = obj(event["item"])
					id = str(item["call_id"])
				}
				if item["type"] != "tool_use" && item["type"] != "function_call" {
					continue
				}
				if item["name"] != expected[id] {
					t.Fatalf("call %q changed name to %q", id, item["name"])
				}
				if seen[id] == 0 {
					order += id
				}
				seen[id]++
				if event["type"] == "response.output_item.done" && (item["arguments"] != "{}" || (id != "c" && nested(item, "extra_content", "google", "thought_signature") != "sig-"+id)) {
					t.Fatal(item)
				}
			}
			if order != "abc" {
				t.Fatalf("parallel calls overtook pending names: %s", order)
			}
			want := 1
			if client == "WorkBuddy" {
				want = 2
			}
			for id := range expected {
				if seen[id] != want {
					t.Fatalf("call %q seen %d times, want %d", id, seen[id], want)
				}
			}
		})
	}
}

func TestCodexSSEAliasRetainsExactExtensions(t *testing.T) {
	input := "event: response.completed\r\ndata: {\"response\":{\"model\":\"model-fast\",\"future_id\":9007199254740993,\"decimal\":1.00e3}}\r\n\r\n"
	var out bytes.Buffer
	if err := normalizeSSEAlias(strings.NewReader(input), &out, nil, modelAlias{"model-fast", "model"}); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{`"future_id":9007199254740993`, `"decimal":1.00e3`, `"model":"model"`, "\r\n\r\n"} {
		if !strings.Contains(out.String(), token) {
			t.Fatalf("lost %q in %s", token, out.String())
		}
	}
}

func BenchmarkChatStreamConversion(b *testing.B) {
	for _, client := range []string{"claude-text", "wb-thinking", "wb-text"} {
		for _, n := range []int{1024, 4096, 8192} {
			b.Run(fmt.Sprintf("%s/%d", client, n), func(b *testing.B) {
				key := "content"
				if client == "wb-thinking" {
					key = "reasoning_content"
				}
				input := strings.Repeat(fmt.Sprintf("data: {\"choices\":[{\"index\":0,\"delta\":{\"%s\":\"0123456789abcdef\"}}]}\n\n", key), n) + chatFinishFrame + chatDoneFrame
				a := &App{}
				plan := &workbuddyChatPlan{app: a, route: workbuddyNeonRoute()}
				b.SetBytes(int64(n * 16))
				b.ReportAllocs()
				for b.Loop() {
					var err error
					if client == "claude-text" {
						err = translateClaudeStream("chat", strings.NewReader(input), io.Discard, "claude", "gemini", 1)
					} else {
						err = a.workbuddyChatStream(strings.NewReader(input), io.Discard, plan)
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// Check synchronously at the next Read, with no assumptions about scheduler
// timing. No converter should wait for the transport to finish to show text.
type streamCheckpoint func() error

func (check streamCheckpoint) Read([]byte) (int, error) {
	if err := check(); err != nil {
		return 0, err
	}
	return 0, io.EOF
}

func TestConvertedChatPublishesEarlyDeltas(t *testing.T) {
	for _, adapter := range convertedChatStreams(t) {
		t.Run(adapter.name, func(t *testing.T) {
			var out bytes.Buffer
			check := func(fragment string) io.Reader {
				return streamCheckpoint(func() error {
					if !strings.Contains(out.String(), fragment) {
						return fmt.Errorf("still buffering %q", fragment)
					}
					return nil
				})
			}
			input := io.MultiReader(
				strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"visible\"}}]}\n\n"), check("visible"),
				strings.NewReader(chatToolFrame(0, "read-1", "read_file", "{", "")),
			)
			// GenAI needs the complete argument object before emitting functionCall.
			if adapter.name != "GenAI" {
				input = io.MultiReader(input, check("read_file"))
			}
			end := chatToolFrame(0, "", "", "}", "") + strings.Replace(chatFinishFrame, "stop", "tool_calls", 1) + chatDoneFrame
			if err := adapter.run(io.MultiReader(input, strings.NewReader(end)), &out); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), adapter.terminal) || !strings.Contains(out.String(), "read_file") {
				t.Fatal(out.String())
			}
		})
	}
}

func TestChatGatewayDoesNotReadPastSplitToolTerminal(t *testing.T) {
	transport := func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/chat/completions" {
			return nil, fmt.Errorf("unexpected mock path %q", r.URL.Path)
		}
		raw := chatToolFrame(0, "call-1", "read_", "{", "") + chatToolFrame(0, "call-1", "file", "}", "") +
			strings.Replace(chatFinishFrame, "stop", "tool_calls", 1) + chatUsageFrame + chatDoneFrame
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(io.MultiReader(strings.NewReader(raw), brokenStreamReader{}))}, nil
	}
	for _, client := range []string{"Claude", "WorkBuddy", "GenAI"} {
		t.Run(client, func(t *testing.T) {
			var w *httptest.ResponseRecorder
			var terminal string
			switch client {
			case "Claude":
				a := testApp(t, transport)
				model := serviceTestModel("gemini-4-neon", "Google", "/chat/completions")
				prepareServiceApp(a, []object{model})
				w = callClaude(a, "/v1/messages", object{"model": claudePickerID(model), "messages": []any{object{"role": "user", "content": "hi"}}, "tools": []any{object{"name": "read_file", "input_schema": object{"type": "object"}}}, "stream": true}, "")
				terminal = "message_stop"
			case "WorkBuddy":
				a := workbuddyTestApp(t, transport)
				model := clone(workbuddyTestModel())
				model["id"], model["vendor"], model["supported_endpoints"] = "gemini-4-neon", "Google", []any{"/chat/completions"}
				a.rawModels = []object{model}
				w = workbuddyCall(t, a, object{"model": "gemini-4-neon", "stream": true, "input": "hi", "tools": []any{object{"type": "function", "name": "read_file"}}}, nil)
				terminal = "response.completed"
			case "GenAI":
				a := antigravityTestApp(t, transport)
				w = antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon:streamGenerateContent", object{"contents": []any{object{"role": "user", "parts": []any{object{"text": "hi"}}}}})
				terminal = `"finishReason":"STOP"`
			}
			result := w.Body.String()
			if w.Code != 200 || !strings.Contains(result, terminal) || !strings.Contains(result, `"name":"read_file"`) || strings.Contains(result, `"name":"read_"`) {
				t.Fatal(w.Code, result)
			}
		})
	}
}

func TestClaudeSummaryDeltasAndSnapshots(t *testing.T) {
	var stream strings.Builder
	for i, word := range []string{"思考", "next"} {
		for _, r := range word {
			fmt.Fprintf(&stream, "data: %s\n\n", jsonBytes(object{"type": "response.reasoning_summary_text.delta", "output_index": 0, "summary_index": i, "delta": string(r)}))
		}
		fmt.Fprintf(&stream, "data: %s\n\n", jsonBytes(object{"type": "response.reasoning_summary_text.done", "output_index": 0, "summary_index": i, "text": word}))
	}
	stream.WriteString("data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"reasoning\",\"id\":\"r\",\"encrypted_content\":\"opaque\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n")
	var out bytes.Buffer
	if err := translateClaudeStream("responses", strings.NewReader(stream.String()), &out, "client", "model", 4); err != nil {
		t.Fatal(err)
	}
	var text, signature string
	for _, e := range serviceStreamEvents(out.String()) {
		text += str(nested(e, "delta", "thinking"))
		signature += str(nested(e, "delta", "signature"))
	}
	item, _ := decodeResponsesReplay(signature, "model")
	if text != "思考\nnext" || reasoningText(item) != text || item["encrypted_content"] != "opaque" {
		t.Fatal(text, item)
	}
}

func TestParallelLongToolStreamsAndCancellation(t *testing.T) {
	for _, adapter := range convertedChatStreams(t) {
		t.Run(adapter.name, func(t *testing.T) {
			// Three independent sessions interleave 128 KiB argument strings. The
			// cancelled one must not commit any tool as completed.
			for i := range 3 {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					t.Parallel()
					id := fmt.Sprintf("tool-%d", i)
					piece := strings.Repeat(fmt.Sprint(i), 512)
					start := chatToolFrame(0, id, "read_", `{"path":"`, "")
					continuation := strings.Repeat(chatToolFrame(0, "", "", piece, ""), 256)
					var source io.Reader = strings.NewReader(start + continuation)
					if i == 2 {
						source = io.MultiReader(source, cancelledStream{})
					} else {
						tail := chatToolFrame(0, "", "file", `"}`, "opaque") + strings.Replace(chatFinishFrame, "stop", "tool_calls", 1) + chatDoneFrame
						source = io.MultiReader(source, strings.NewReader(tail))
					}
					var out bytes.Buffer
					err := adapter.run(source, &out)
					if i == 2 {
						if !errors.Is(err, context.Canceled) || strings.Contains(out.String(), adapter.terminal) {
							t.Fatal("cancellation reported completion", err)
						}
						return
					}
					if err != nil || !strings.Contains(out.String(), adapter.terminal) {
						t.Fatal("tool did not complete", err)
					}
					var got strings.Builder
					for _, value := range serviceStreamEvents(out.String()) {
						event := obj(value)
						switch event["type"] {
						case "content_block_delta":
							got.WriteString(str(nested(event, "delta", "partial_json")))
						case "response.function_call_arguments.delta":
							got.WriteString(str(event["delta"]))
						default:
							for _, candidate := range arr(event["candidates"]) {
								for _, part := range arr(nested(candidate, "content", "parts")) {
									if args := nested(part, "functionCall", "args"); args != nil {
										got.Write(jsonBytes(args))
									}
								}
							}
						}
					}
					if got.String() != `{"path":"`+strings.Repeat(piece, 256)+`"}` {
						t.Fatalf("tool argument fragmented or mixed, got %d bytes", got.Len())
					}
				})
			}
		})
	}
}
