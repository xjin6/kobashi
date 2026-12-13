package bridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestClaudeWireNativeJSONPreservesToolParameters(t *testing.T) {
	const reply = `{"type":"message","id":"native","role":"assistant","content":[{"type":"tool_use","id":"tool_1","name":"lookup","input":{"record":9007199254740993}}]}`
	model := serviceTestModel("claude-sonnet-4.6", "Anthropic", "/v1/messages")
	app := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/messages" {
			t.Fatalf("unexpected upstream: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	prepareServiceApp(app, []object{model})
	request := object{"model": buildClaudeRoutes([]object{model})[0].ID, "messages": []any{object{"role": "user", "content": "Find it"}}}
	got := callClaude(app, "/v1/messages", request, "")
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"record":9007199254740993`) {
		t.Fatalf("native tool parameter changed: %d %s", got.Code, got.Body.String())
	}
}

func TestClaudeWirePreservesSystemPromptBoundaries(t *testing.T) {
	model := object{"id": "model"}
	for _, format := range []string{"chat", "responses"} {
		t.Run(format, func(t *testing.T) {
			request := object{"messages": []any{}, "system": []any{
				object{"type": "text", "text": "Use these rules:"},
				object{"type": "text", "text": "Do not edit generated files."},
			}}
			out, err := translateClaudeRequest(t.Context(), format, request, model)
			if err != nil {
				t.Fatal(err)
			}
			system := out["instructions"]
			if format == "chat" {
				system = obj(arr(out["messages"])[0])["content"]
			}
			if system != "Use these rules:\n\nDo not edit generated files." {
				t.Errorf("system prompt lost its paragraph boundary: %q", system)
			}
			request["system"] = append(arr(request["system"]), object{"type": "future_system_block"})
			if _, err := translateClaudeRequest(t.Context(), format, request, model); err == nil || !strings.Contains(err.Error(), "future_system_block") {
				t.Fatalf("unsupported system block was silently discarded: %v", err)
			}
		})
	}
}

func TestClaudeWireConvertsEffortFromEitherCatalogField(t *testing.T) {
	for _, format := range []string{"chat", "responses"} {
		t.Run(format, func(t *testing.T) {
			caps := object{"supports": object{"reasoning_effort": nil}, "reasoning_effort": []any{"low", "high", "extra_high"}}
			model := object{"id": "new-vendor-engine", "capabilities": caps}
			request := object{"messages": []any{}, "thinking": object{"type": "adaptive"}, "output_config": object{"effort": "xhigh"}}
			getEffort := func() any {
				t.Helper()
				out, err := translateClaudeRequest(t.Context(), format, request, model)
				if err != nil {
					t.Fatal(err)
				}
				if format == "chat" {
					return out["reasoning_effort"]
				}
				return nested(out, "reasoning", "effort")
			}
			if effort := getEffort(); effort != "extra_high" {
				t.Errorf("legacy catalog did not preserve actual upstream effort spelling: %v", effort)
			}
			delete(request, "output_config")
			request["thinking"] = object{"type": "enabled"}
			if effort := getEffort(); effort != "high" {
				t.Errorf("enabled thinking without a budget should retain high default: %v", effort)
			}
			obj(caps["supports"])["reasoning_effort"] = []any{}
			if effort := getEffort(); effort != nil {
				t.Errorf("an explicitly empty capability list must suppress effort: %v", effort)
			}
		})
	}
}

func TestClaudeWireIgnoresNonContentResponsesEvents(t *testing.T) {
	// Metadata is not a content block. Some gateways send annotation events
	// with only a response id before the generated item is available.
	stream := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp","model":"backend"}}`,
		`data: {"type":"response.output_text.annotation.added","annotation":{"type":"url_citation","url":"https://example.org"}}`,
		`data: {"type":"response.function_call_arguments.progress","output_index":0}`,
		`data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","call_id":"call_1","name":"Read","arguments":""}}`,
		`data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"file\":\"one\"}"}`,
		`data: {"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","call_id":"call_1","name":"Read","arguments":"{\"file\":\"one\"}"}}`,
		`data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":9,"output_tokens":4}}}`,
	}, "\n\n") + "\n\n"
	var output bytes.Buffer
	if err := translateClaudeStream("responses", &tinyServiceReader{data: []byte(stream)}, &output, "picker", "backend", 3); err != nil {
		t.Fatal(err)
	}
	var starts, stops int
	for _, v := range serviceStreamEvents(output.String()) {
		event := obj(v)
		switch event["type"] {
		case "content_block_start":
			starts++
			if block := obj(event["content_block"]); block["type"] != "tool_use" || block["id"] != "call_1" || block["name"] != "Read" {
				t.Fatalf("incorrect content block: %v", block)
			}
		case "message_delta":
			if nested(event, "delta", "stop_reason") != "tool_use" || number(nested(event, "usage", "input_tokens")) != 9 {
				t.Fatalf("incorrect final tool stop or usage: %v", event)
			}
		case "message_stop":
			stops++
		}
	}
	if starts != 1 || stops != 1 {
		t.Fatalf("got %d content blocks and %d stops", starts, stops)
	}
}

func TestClaudeGatewayPDFAndToolRoundTrip(t *testing.T) {
	data, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	pdf := object{"type": "document", "title": "report.pdf", "source": object{"type": "base64", "media_type": "application/pdf", "data": encoded}}
	const large = "9007199254740993"
	for _, tc := range []struct{ model, vendor, path string }{
		{"claude-sonnet-4.6", "Anthropic", "/v1/messages"},
		{"gpt-6-test", "OpenAI", "/responses"},
		{"gemini-vision", "Google", "/chat/completions"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			if tc.path == "/chat/completions" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
				t.Skip("requires a supported native PDF decoder")
			}
			model := serviceTestModel(tc.model, tc.vendor, tc.path)
			obj(nested(model, "capabilities", "supports"))["vision"] = true
			obj(model["capabilities"])["limits"] = object{"vision": object{"max_prompt_images": 6}}
			var calls int
			app := testApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				body, err := readObject(r.Body, 16<<20)
				if err != nil || r.URL.Path != tc.path || !strings.Contains(string(jsonBytes(body)), large) {
					t.Fatalf("wrong endpoint, missing tool argument or invalid body: %s, %v", r.URL.Path, err)
				}
				declaration := obj(arr(body["tools"])[0])
				if tc.path == "/chat/completions" {
					declaration = obj(declaration["function"])
				}
				if declaration["name"] != "read" || declaration["strict"] != true {
					t.Fatal("strict client tool declaration changed")
				}
				args := object{"record": json.Number(large)}
				tool := object{"id": "next", "type": "tool_use", "name": "read", "input": args}
				switch tc.path {
				case "/v1/messages":
					rows := arr(body["messages"])
					for _, p := range []object{obj(arr(obj(rows[0])["content"])[0]), obj(arr(obj(arr(obj(rows[2])["content"])[0])["content"])[0])} {
						if !bytes.Equal(jsonBytes(p), jsonBytes(pdf)) {
							t.Fatal("native document changed")
						}
					}
					return response(200, object{"type": "message", "content": []any{tool}}), nil
				case "/responses":
					items := arr(body["input"])
					if len(items) != 3 || obj(items[2])["call_id"] != "call_read" {
						t.Fatal("Responses tool linkage changed")
					}
					for _, p := range []object{obj(arr(obj(items[0])["content"])[0]), obj(arr(obj(items[2])["output"])[0])} {
						if p["type"] != "input_file" || p["filename"] != "report.pdf" || p["file_data"] != "data:application/pdf;base64,"+encoded {
							t.Fatal("Responses lost the PDF bytes or filename")
						}
					}
					return response(200, object{"status": "completed", "output": []any{object{"type": "function_call", "call_id": "next", "name": "read", "arguments": string(jsonBytes(args))}}}), nil
				default:
					rows := arr(body["messages"])
					if len(rows) != 4 || obj(rows[2])["tool_call_id"] != "call_read" || r.Header.Get("Copilot-Vision-Request") != "true" {
						t.Fatal("missing Chat tool result or vision header")
					}
					for _, row := range []any{rows[0], rows[3]} {
						var pages []string
						for _, v := range arr(obj(row)["content"]) {
							p := obj(v)
							if p["type"] == "image_url" {
								pages = append(pages, str(nested(p, "image_url", "url")))
							}
						}
						if len(pages) != 2 || pages[0] == pages[1] || !strings.HasPrefix(pages[0], "data:image/") || !strings.HasPrefix(pages[1], "data:image/") {
							t.Fatal("expected a distinct image for every page of the direct and tool PDF")
						}
					}
					call := object{"id": "next", "type": "function", "function": object{"name": "read", "arguments": string(jsonBytes(args))}}
					return response(200, object{"choices": []any{object{"finish_reason": "tool_calls", "message": object{"tool_calls": []any{call}}}}}), nil
				}
			})
			prepareServiceApp(app, []object{model})
			key, err := app.claudeGatewayKey()
			if err != nil {
				t.Fatal(err)
			}
			request := object{"model": claudePickerID(model), "tools": []any{object{"name": "read", "strict": true, "input_schema": object{"type": "object", "properties": object{"record": object{"type": "integer"}}, "required": []any{"record"}, "additionalProperties": false}}}, "messages": []any{
				object{"role": "user", "content": []any{pdf, object{"type": "text", "text": "Read the attachments"}}},
				object{"role": "assistant", "content": []any{object{"type": "tool_use", "id": "call_read", "name": "read", "input": object{"record": json.Number(large)}}}},
				object{"role": "user", "content": []any{object{"type": "tool_result", "tool_use_id": "call_read", "content": []any{pdf}}}},
			}}
			w := callClaude(app, "/claude-desktop/v1/messages", request, key)
			if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), `"record":9007199254740993`) {
				t.Fatalf("tool reply or precision lost: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestClaudeChatRejectsUnreadableAttachmentsBeforeInference(t *testing.T) {
	raw, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	pdf := object{"type": "document", "source": object{"type": "base64", "media_type": "application/pdf", "data": base64.StdEncoding.EncodeToString(raw)}}
	im := object{"type": "image", "source": object{"type": "base64", "media_type": "image/png", "data": "AA=="}}
	for _, tc := range []struct {
		name   string
		vision bool
		parts  []any
	}{
		{"text-only", false, []any{pdf}},
		{"pages plus photo exceed limit", true, []any{pdf, im}},
		{"remote URL", true, []any{object{"type": "document", "source": object{"type": "url", "url": "https://example.invalid/a.pdf"}}}},
		{"file reference", true, []any{object{"type": "document", "source": object{"type": "file", "file_id": "anthropic-file"}}}},
		{"document citations", true, []any{object{"type": "document", "source": pdf["source"], "citations": object{"enabled": true}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := serviceTestModel("gemini-vision", "Google", "/chat/completions")
			obj(nested(model, "capabilities", "supports"))["vision"] = tc.vision
			obj(model["capabilities"])["limits"] = object{"vision": object{"max_prompt_images": 2}}
			app := testApp(t, func(*http.Request) (*http.Response, error) {
				t.Fatal("sent unsupported PDF to inference")
				return nil, nil
			})
			prepareServiceApp(app, []object{model})
			w := callClaude(app, "/v1/messages", object{"model": claudePickerID(model), "messages": []any{object{"role": "user", "content": tc.parts}}}, "")
			if w.Code != 400 || str(nested(decodedServiceResponse(t, w), "error", "message")) == "" {
				t.Fatalf("%d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestClaudeCountTokensIncludesDirectAndToolPDF(t *testing.T) {
	data := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 240))
	doc := object{"type": "document", "source": object{"type": "base64", "media_type": "application/pdf", "data": data}}
	app := testApp(t, func(*http.Request) (*http.Response, error) { t.Fatal("count_tokens used network"); return nil, nil })
	prepareServiceApp(app, nil)
	for _, content := range []any{doc, object{"type": "tool_result", "tool_use_id": "read", "content": []any{doc}}} {
		w := callClaude(app, "/v1/messages/count_tokens", object{"messages": []any{object{"role": "user", "content": []any{content}}}}, "")
		if w.Code != 200 || number(decodedServiceResponse(t, w)["input_tokens"]) != 30 {
			t.Fatalf("PDF estimate %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestClaudeContentSourcePreservesInterleavedTextAndImages(t *testing.T) {
	source := object{"type": "content", "content": []any{
		object{"type": "text", "text": "Before"},
		object{"type": "image", "source": object{"type": "base64", "media_type": "image/png", "data": "AA=="}},
		object{"type": "text", "text": "After"},
	}}
	doc := object{"type": "document", "title": "Figure 1", "context": "Use SI units", "source": source}
	request := object{"messages": []any{object{"role": "user", "content": []any{doc}}}}
	for _, format := range []string{"chat", "responses", "messages"} {
		t.Run(format, func(t *testing.T) {
			payload, err := translateClaudeRequest(t.Context(), format, request, object{"id": "model"})
			if err != nil {
				t.Fatal(err)
			}
			header := claudeRequestHeaders("synthetic", claudeRoute{Format: format}, request, payload, nil)
			if header.Get("Copilot-Vision-Request") != "true" {
				t.Fatal("missing vision header for document image")
			}
			if format == "messages" {
				return
			}
			rows := arr(payload["messages"])
			if format == "responses" {
				rows = arr(payload["input"])
			}
			parts := arr(obj(rows[0])["content"])
			if len(parts) != 5 || obj(parts[0])["text"] != "Figure 1" || obj(parts[1])["text"] != "Use SI units" || obj(parts[2])["text"] != "Before" || !claudeContentHasImages(parts[3:4]) || obj(parts[4])["text"] != "After" {
				t.Fatalf("structured document lost content or order: %v", parts)
			}
		})
	}
}

func TestClaudeParallelChatToolImagesRemainLinked(t *testing.T) {
	content := []any{}
	for _, id := range []string{"left", "right"} {
		img := object{"type": "image", "source": object{"type": "url", "url": "https://example.invalid/" + id + ".png"}}
		content = append(content, object{"type": "tool_result", "tool_use_id": id, "content": []any{img}})
	}
	request := object{"messages": []any{object{"role": "user", "content": content}}}
	out, err := translateClaudeRequest(t.Context(), "chat", request, object{"id": "model"})
	if err != nil {
		t.Fatal(err)
	}
	rows := arr(out["messages"])
	if len(rows) != 3 || obj(rows[0])["tool_call_id"] != "left" || obj(rows[1])["tool_call_id"] != "right" {
		t.Fatal("parallel tool messages were separated")
	}
	media := arr(obj(rows[2])["content"])
	if len(media) != 4 {
		t.Fatalf("missing parallel attachment labels: %v", media)
	}
	for i, id := range []string{"left", "right"} {
		if !strings.Contains(str(obj(media[2*i])["text"]), id) || nested(obj(media[2*i+1]), "image_url", "url") != "https://example.invalid/"+id+".png" {
			t.Fatalf("tool %s received the wrong image", id)
		}
	}
}

func TestClaudeInitiatorTracksToolResultsWithSiblingAttachments(t *testing.T) {
	assistant := object{"role": "assistant", "content": []any{object{"type": "tool_use", "id": "read", "name": "Read"}, object{"type": "tool_use", "id": "show", "name": "View"}}}
	result := object{"type": "tool_result", "tool_use_id": "read", "content": "PDF file read: example.pdf"}
	image := object{"type": "image", "source": object{"type": "base64", "media_type": "image/png", "data": "AA=="}}
	doc := object{"type": "document", "source": object{"type": "base64", "media_type": "application/pdf", "data": "AA=="}}
	text := object{"type": "text", "text": "Here is my next question."}
	user := func(parts ...any) object { return object{"role": "user", "content": parts} }
	for _, tc := range []struct {
		name, initiator string
		messages        []any
	}{
		{"client PDF tool", "agent", []any{assistant, user(result, doc)}},
		{"client image tool", "agent", []any{assistant, user(result, image)}},
		{"parallel", "agent", []any{assistant, user(result, doc), user(object{"type": "tool_result", "tool_use_id": "show", "content": "done"}, image)}},
		{"user attachment", "user", []any{user(doc)}},
		{"only image after assistant", "user", []any{assistant, user(image)}},
		{"explicit user prompt", "user", []any{assistant, user(result, doc, text)}},
		{"unknown tool", "user", []any{assistant, user(object{"type": "tool_result", "tool_use_id": "foreign", "content": "done"}, doc)}},
		{"unlinked result", "user", []any{user(result, doc)}},
		{"duplicate result", "user", []any{assistant, user(result, result, doc)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := object{"messages": tc.messages}
			for _, format := range []string{"messages", "responses", "chat"} {
				got := claudeRequestHeaders("test", claudeRoute{Format: format}, request, object{}, nil).Get("X-Initiator")
				if got != tc.initiator {
					t.Fatalf("%s initiator: got %s want %s", format, got, tc.initiator)
				}
			}
		})
	}
}

func TestClaudeParallelSiblingAttachmentsStayOnTheirCalls(t *testing.T) {
	makeCall := func(id string) object { return object{"type": "tool_use", "id": id, "name": "Read", "input": object{}} }
	result := func(id string) object {
		return object{"type": "tool_result", "tool_use_id": id, "content": "image file read"}
	}
	image := func(id string) object {
		return object{"type": "image", "source": object{"type": "url", "url": "https://example.invalid/" + id + ".png"}}
	}
	user := func(parts ...any) object { return object{"role": "user", "content": parts} }
	assistant := object{"role": "assistant", "content": []any{makeCall("a"), makeCall("b")}}
	for _, tc := range []struct {
		name  string
		users []any
	}{
		{"separate Messages", []any{user(result("b"), image("b")), user(result("a"), image("a"))}},
		{"one Messages entry", []any{user(result("b"), image("b"), result("a"), image("a"))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := object{"messages": append([]any{assistant}, tc.users...)}
			before := string(jsonBytes(request))
			out, err := translateClaudeRequest(t.Context(), "chat", request, object{"id": "model"})
			if err != nil {
				t.Fatal(err)
			}
			rows := arr(out["messages"])
			if len(rows) != 4 || obj(rows[1])["tool_call_id"] != "b" || obj(rows[2])["tool_call_id"] != "a" || obj(rows[3])["role"] != "user" {
				t.Fatal("parallel Chat outputs were separated by a user attachment")
			}
			parts := arr(obj(rows[3])["content"])
			if len(parts) != 4 {
				t.Fatalf("expected two attachment labels and two images, got %v", parts)
			}
			for i, id := range []string{"b", "a"} {
				if obj(parts[i*2])["text"] != "Attachment from tool call "+id+":" || nested(parts[i*2+1], "image_url", "url") != "https://example.invalid/"+id+".png" {
					t.Fatalf("wrong Chat attachment for %q", id)
				}
			}
			out, err = translateClaudeRequest(t.Context(), "responses", request, object{"id": "model"})
			if err != nil {
				t.Fatal(err)
			}
			items := arr(out["input"])
			if len(items) != 4 {
				t.Fatalf("expected two Responses calls and their two outputs, got %v", items)
			}
			for i, id := range []string{"b", "a"} {
				res := obj(items[2+i])
				parts := arr(res["output"])
				if res["type"] != "function_call_output" || res["call_id"] != id || len(parts) != 2 || obj(parts[1])["image_url"] != "https://example.invalid/"+id+".png" {
					t.Fatalf("wrong Responses attachment for %q", id)
				}
			}
			if string(jsonBytes(request)) != before {
				t.Fatal("mutated the original Messages document or tool results")
			}
		})
	}
	req := object{"messages": []any{assistant, user(result("a"), image("upload"), object{"type": "text", "text": "My new question"})}}
	out, err := translateClaudeRequest(t.Context(), "responses", req, object{"id": "model"})
	if err != nil {
		t.Fatal(err)
	}
	items := arr(out["input"])
	if len(items) != 4 || obj(items[2])["output"] != "image file read" || obj(items[3])["role"] != "user" {
		t.Fatalf("claimed an actual user's upload as a tool result: %v", items)
	}
}

func TestClaudeGroupedReadPDFsUseResultCompletionOrder(t *testing.T) {
	makeCall := func(id, name string) object {
		return object{"type": "tool_use", "id": id, "name": name, "input": object{"file_path": "/tmp/" + id + ".pdf"}}
	}
	result := func(id, description string) object {
		return object{"type": "tool_result", "tool_use_id": id, "content": description}
	}
	document := func(char byte, n int) object {
		return object{"type": "document", "source": object{"type": "base64", "media_type": "application/pdf", "data": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{char}, n))}}
	}
	docA, docB := document('a', 10023), document('b', 14541)
	a, b := result("a", "PDF file read: /tmp/a.pdf (9.8KB)"), result("b", "PDF file read: /tmp/b.pdf (14.2KB)")
	for _, tc := range []struct {
		name, secondTool string
		blocks           []any
		pair             bool
	}{
		{"grouped PDF Read", "Read", []any{b, a, docB, docA}, true},
		{"fewer files", "Read", []any{b, a, docA}, false},
		{"more files", "Read", []any{a, docA, docB}, false},
		{"mixed tools", "Other", []any{b, a, docB, docA}, false},
		{"ordinary tool output", "Read", []any{result("b", "a text result"), a, docB, docA}, false},
		{"ordinary single tool output", "Read", []any{result("a", "a text result"), docA}, false},
		{"contradictory size or order", "Read", []any{b, a, docA, docB}, false},
		{"contradictory call path", "Read", []any{result("b", "PDF file read: /tmp/other.pdf (14.2KB)"), a, docB, docA}, false},
		{"user-supplied text", "Read", []any{b, a, docB, docA, object{"type": "text", "text": "I attached these myself"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := object{"messages": []any{object{"role": "assistant", "content": []any{makeCall("a", "Read"), makeCall("b", tc.secondTool)}}, object{"role": "user", "content": tc.blocks}}}
			before := string(jsonBytes(request))
			out, err := translateClaudeRequest(t.Context(), "responses", request, object{"id": "model"})
			if err != nil {
				t.Fatal(err)
			}
			items := arr(out["input"])[2:]
			if tc.pair {
				if len(items) != 2 {
					t.Fatalf("expected two bound function outputs, got %d", len(items))
				}
				for i, v := range []struct {
					id  string
					doc object
				}{{"b", docB}, {"a", docA}} {
					item := obj(items[i])
					parts := arr(item["output"])
					if item["call_id"] != v.id || len(parts) != 2 || obj(parts[1])["file_data"] != "data:application/pdf;base64,"+str(nested(v.doc, "source", "data")) {
						t.Fatalf("wrong PDF on call %s", v.id)
					}
				}
			} else {
				files := 0
				for _, raw := range items {
					item := obj(raw)
					if item["type"] == "function_call_output" && arr(item["output"]) != nil {
						t.Fatal("bound a file without unambiguous Read evidence")
					}
					for _, p := range arr(item["content"]) {
						if obj(p)["type"] == "input_file" {
							files++
						}
					}
				}
				expected := 0
				for _, p := range tc.blocks {
					if obj(p)["type"] == "document" {
						expected++
					}
				}
				if files != expected {
					t.Fatalf("lost unbound files: got %d want %d", files, expected)
				}
			}
			if string(jsonBytes(request)) != before {
				t.Fatal("mutated native Messages history")
			}
		})
	}
}
