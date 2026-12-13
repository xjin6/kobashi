package bridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestGrokInlinePDFToolAndToolNameRoundTrip(t *testing.T) {
	pdf, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	const name = "mcp__demo.read"
	const id = "call-17"
	model := serviceTestModel("grok-test", "xAI", "/chat/completions")
	obj(nested(model, "capabilities", "supports"))["vision"] = true
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("X-Initiator") != "agent" || r.Header.Get("Copilot-Vision-Request") != "true" {
			t.Fatal("unexpected Grok continuation", r.URL.Path, r.Header.Get("X-Initiator"))
		}
		wire, err := readObject(r.Body, 10<<20)
		if err != nil {
			t.Fatal(err)
		}
		fn := obj(nested(arr(wire["tools"])[0], "function"))
		alias := str(fn["name"])
		if alias == name || !copilotToolName.MatchString(alias) || obj(nested(fn, "parameters", "properties")) == nil || fn["strict"] != true {
			t.Fatal("declaration", fn)
		}
		messages := arr(wire["messages"])
		call := obj(arr(obj(messages[0])["tool_calls"])[0])
		if nested(call, "function", "name") != alias || nested(wire, "tool_choice", "function", "name") != alias || nested(call, "function", "arguments") != `{"value":9007199254740993}` {
			t.Fatal("call history, choice or precision changed")
		}
		if len(messages) != 3 || obj(messages[1])["tool_call_id"] != id || obj(messages[2])["role"] != "user" {
			t.Fatal("tool association lost")
		}
		var images int
		for _, p := range arr(obj(messages[2])["content"]) {
			if obj(p)["type"] == "image_url" {
				images++
			}
		}
		if images != 2 {
			t.Fatalf("expected two PDF pages, got %d", images)
		}
		return response(200, object{"choices": []any{object{"message": object{"tool_calls": []any{call}}}}}), nil
	})
	prepareServiceApp(a, []object{model})
	key, err := a.GrokGatewayKey()
	if err != nil {
		t.Fatal(err)
	}
	call := object{"id": id, "type": "function", "function": object{"name": name, "arguments": `{"value":9007199254740993}`}}
	body := object{"model": "grok-test", "messages": []any{
		object{"role": "assistant", "content": nil, "tool_calls": []any{call}},
		object{"role": "tool", "tool_call_id": id, "content": []any{object{"type": "file", "file": object{"filename": "fixture.pdf", "file_data": base64.StdEncoding.EncodeToString(pdf)}}}},
	}, "tools": []any{object{"type": "function", "function": object{"name": name, "strict": true, "parameters": object{"type": "object"}}}},
		"tool_choice": object{"type": "function", "function": object{"name": name}}}
	r := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(jsonBytes(body)))
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	a.grokGateway(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), name) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestGrokResponsesPreservesFilesAndToolResultVision(t *testing.T) {
	pdf, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	model := serviceTestModel("grok-test", "xAI", "/responses")
	source := object{"model": "grok-test", "future": json.Number("9007199254740993"), "input": []any{
		object{"role": "user", "content": []any{object{"type": "input_file", "filename": "fixture.pdf", "file_data": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdf)}}},
		object{"type": "function_call_output", "call_id": "c", "output": []any{object{"type": "input_image", "image_url": "data:image/png;base64,fixture"}}}}}
	wire, err := json.MarshalIndent(source, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		if !bytes.Equal(data, wire) || r.Header.Get("Copilot-Vision-Request") != "true" || r.Header.Get("X-Initiator") != "agent" {
			t.Fatal("Responses bytes or image/continuation headers were lost")
		}
		return response(200, object{"output": []any{}}), nil
	})
	prepareServiceApp(a, []object{model})
	key, err := a.GrokGatewayKey()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/responses", bytes.NewReader(wire))
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	a.grokGateway(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestGrokResponsesStreamingRewritesOnlyWireToolNames(t *testing.T) {
	unchanged := ": heartbeat\r\n\r\n"
	frame := `{"type":"response.output_item.added","item":{"type":"function_call","name":"wire_name","call_id":"c"},"metadata":{"type":"function","name":"wire_name"},"future":9007199254740993}`
	w := httptest.NewRecorder()
	err := restoreGrokResponsesStream(strings.NewReader(unchanged+"data: "+frame+"\n\ndata: [DONE]\n\n"), w, map[string]string{"wire_name": "mcp:call"})
	output := w.Body.String()
	if err != nil || !strings.HasPrefix(output, unchanged) || !strings.Contains(output, `"name":"mcp:call"`) || !strings.Contains(output, `"name":"wire_name"`) || !strings.Contains(output, "9007199254740993") || !strings.HasSuffix(output, "data: [DONE]\n\n") {
		t.Fatal(err, output)
	}
}
