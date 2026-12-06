package bridge

import (
	"bytes"
	"io"
	"net/http"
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
			out, err := translateClaudeRequest(format, request, model)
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
			if _, err := translateClaudeRequest(format, request, model); err == nil || !strings.Contains(err.Error(), "future_system_block") {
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
				out, err := translateClaudeRequest(format, request, model)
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
