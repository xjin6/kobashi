package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAntigravityNativeChatPreservesDesktopEnvelope(t *testing.T) {
	var expected []byte
	const answer = "{ \"choices\" : [{\"message\":{\"role\":\"assistant\",\"content\":\"received\"}}], \"providerCounter\":9007199254740997 }"
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.githubcopilot.com/chat/completions" || r.Header.Get("Authorization") != "Bearer synthetic-copilot" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Goog-Api-Key") != "" {
			t.Fatal("unexpected upstream route or credentials")
		}
		wire, _ := io.ReadAll(r.Body)
		if !bytes.Equal(wire, expected) {
			t.Fatal("base model request bytes changed")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(answer))}, nil
	})
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		t.Fatal(err)
	}
	expected = []byte(`{ "model": "gemini-4-neon", "messages":[{"role":"user","content":"x"}], "new_field":9007199254740993 }`)
	req := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(expected))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Cookie", "local-cookie")
	req.Header.Set("X-Goog-Api-Key", "local-google")
	w := httptest.NewRecorder()
	a.antigravityGateway(w, req)
	if w.Code != 200 || w.Body.String() != answer {
		t.Fatalf("native Chat response changed: %d %q", w.Code, w.Body.String())
	}
	models := antigravityModels([]object{antigravityTestModel()})
	route := *resolveAntigravityModel(models, "gemini-4-neon@high")
	declarations := []any{}
	for i := 0; i < 18; i++ {
		declarations = append(declarations, object{"type": "function", "function": object{"name": fmt.Sprintf("native_%d", i), "description": strings.Repeat("Long description. ", 85), "parameters": object{"type": "object", "properties": object{"limit": object{"type": "integer", "minimum": json.Number("9007199254740993")}}}}})
	}
	b := object{"model": route.ID, "reasoning_effort": "low", "max_completion_tokens": 65536, "messages": []any{object{"role": "system", "content": []any{object{"type": "text", "text": "system"}}}, object{"role": "assistant", "tool_calls": []any{object{"id": "a", "type": "function", "function": object{"name": "native_1", "arguments": `{"value":9007199254740993}`}, "extra_content": object{"google": object{"thought_signature": "sig"}}}}}, object{"role": "tool", "tool_call_id": "a", "content": "result"}}, "tools": declarations, "stream": true, "stream_options": object{"include_usage": true}, "x-future": json.Number("9007199254740995")}
	raw := jsonBytes(b)
	expectedBody, _ := decodeObject(raw)
	expectedBody["model"] = "gemini-4-neon"
	expectedBody["reasoning_effort"] = "high"
	input, _ := decodeObject(raw)
	wire, names, err := nativeAgyPayload(t.Context(), raw, input, route)
	if err != nil || len(names.changed()) > 0 {
		t.Fatal(err, names.changed())
	}
	got, err := decodeObject(wire)
	if err != nil || !reflect.DeepEqual(expectedBody, got) {
		t.Fatal("effort selection changed tools, numeric precision, signatures or message history")
	}
}

func TestAntigravityNativeChatStreamsAndToolRoundTrip(t *testing.T) {
	base := antigravityTestModel()
	route := *resolveAntigravityModel(antigravityModels([]object{base}), "gemini-4-neon")
	const original = "$mcp(example/read)"
	raw := []byte(`{"model":"gemini-4-neon","tools":[{"type":"function","function":{"name":"$mcp(example/read)"}},{"type":"function","function":{"name":"kobashi"}}],"messages":[{"role":"assistant","tool_calls":[{"id":"call","function":{"name":"$mcp(example/read)","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call","content":"ok"}],"tool_choice":{"type":"function","function":{"name":"$mcp(example/read)"}}}`)
	body, _ := decodeObject(raw)
	wire, names, err := nativeAgyPayload(t.Context(), raw, body, route)
	if err != nil {
		t.Fatal(err)
	}
	alias := names.wire(original)
	if strings.Count(string(wire), alias) != 3 || strings.Contains(string(wire), original) {
		t.Fatal("inconsistent name in declaration/history/forced choice")
	}
	rr := []byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c","function":{"name":"` + alias + `","arguments":"{}"}}]}}]}`)
	restored, err := nativeAgyResponse(rr, map[string]string{alias: original})
	if err != nil || !bytes.Contains(restored, []byte(original)) {
		t.Fatal(string(restored), err)
	}
	// Interleave a split alias and a legitimate short name that prefixes it.
	chunk := func(call int, fn object) string {
		return "data: " + string(jsonBytes(object{"vendor_seq": json.Number("9007199254740997"), "choices": []any{object{"index": 0, "delta": object{"tool_calls": []any{object{"index": call, "function": fn}}}}}})) + "\r\n\r\n"
	}
	tail := "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\r\n\r\ndata: [DONE]\r\n\r\n"
	input := ": keepalive\r\n\r\n" + chunk(0, object{"arguments": "{"}) + chunk(0, object{"name": alias[:7]}) + chunk(1, object{"name": "kobashi", "arguments": "{}"}) + chunk(0, object{"name": alias[7:], "arguments": "}"}) + tail
	var out bytes.Buffer
	if err := nativeAgyStream(strings.NewReader(input), &out, nil); err != nil || out.String() != input {
		t.Fatal("unaliased native SSE changed", err)
	}
	out.Reset()
	if err := nativeAgyStream(strings.NewReader(input), &out, map[string]string{alias: original}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), ": keepalive\r\n\r\n") || !strings.HasSuffix(out.String(), "data: [DONE]\r\n\r\n") || !strings.Contains(out.String(), "9007199254740997") {
		t.Fatal("native SSE metadata lost")
	}
	compiled := map[int]string{}
	arguments := map[int]string{}
	if err := readSSE(bytes.NewReader(out.Bytes()), func(e sseEvent) error {
		v, _ := e.data()
		for _, c := range arr(v["choices"]) {
			for _, call := range arr(nested(c, "delta", "tool_calls")) {
				index := int(number(obj(call)["index"]))
				compiled[index] += str(nested(call, "function", "name"))
				arguments[index] += str(nested(call, "function", "arguments"))
				if arguments[index] != "" && compiled[index] == "" {
					t.Fatal("sent arguments before the client knew the tool name", index)
				}
			}
		}
		return nil
	}); err != nil || compiled[0] != original || compiled[1] != "kobashi" || arguments[0] != "{}" || arguments[1] != "{}" {
		t.Fatal("wrong streamed tool identity", compiled, err)
	}
	out.Reset()
	if err := nativeAgyStream(strings.NewReader(chunk(0, object{"name": alias[:5]})), &out, map[string]string{alias: original}); err == nil {
		t.Fatal("unexpected EOF during a pending name was treated as successful")
	}
	if err := nativeAgyStream(strings.NewReader(chunk(0, object{"arguments": "{}"})+tail), &out, map[string]string{alias: original}); err == nil {
		t.Fatal("accepted a finished call with arguments but no tool name")
	}
}

func TestAntigravityManagedWireMigration(t *testing.T) {
	a := antigravityTestApp(t, nil)
	if err := writeJSON(a.antigravityConfigPath(), object{"gateway": object{"wireProtocol": "genai"}, "runtimeField": object{"thread": json.Number("9007199254740993")}}); err != nil {
		t.Fatal(err)
	}
	check := func(protocol string, images bool) {
		t.Helper()
		if err := a.injectAntigravity(context.Background()); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := antigravityReadConfig(a.antigravityConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		entry := obj(arr(nested(cfg, "models", "list"))[0])
		if nested(cfg, "gateway", "wireProtocol") != protocol || (entry["supportsImages"] == true) != images || nested(cfg, "runtimeField", "thread") != json.Number("9007199254740993") {
			t.Fatalf("incorrect managed %s profile", protocol)
		}
	}
	check("genai", true)
	if err := writeJSON(a.path("antigravity-wire.json"), object{"wireProtocol": "openai"}); err != nil {
		t.Fatal(err)
	}
	check("openai", false)
	before, _ := os.ReadFile(a.antigravityConfigPath())
	if err := writeJSON(a.path("antigravity-wire.json"), object{"wireProtocol": "typo"}); err != nil {
		t.Fatal(err)
	}
	if a.injectAntigravity(context.Background()) == nil {
		t.Fatal("invalid preference accepted")
	}
	after, _ := os.ReadFile(a.antigravityConfigPath())
	if !bytes.Equal(before, after) {
		t.Fatal("invalid preference altered a usable profile")
	}
}

func TestAntigravityNativeChatBoundaries(t *testing.T) {
	hits := 0
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		hits++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://elsewhere.invalid/secret"}}, Body: io.NopCloser(strings.NewReader("redirect"))}, nil
	})
	req := httptest.NewRequest("GET", "/v1/models", nil)
	req.Header.Set("X-Goog-Api-Key", "synthetic-google")
	w := httptest.NewRecorder()
	a.antigravityGateway(w, req)
	if w.Code != 401 || hits != 0 {
		t.Fatal("Chat model list allowed non-Bearer auth")
	}
	list := antigravityCall(t, a, "GET", "/v1/models", nil)
	if list.Code != 200 || !strings.Contains(list.Body.String(), "gemini-4-neon@medium") {
		t.Fatal("invalid native catalog", list.Code)
	}
	if x := antigravityCall(t, a, "POST", "/v1/models", nil); x.Code != 405 {
		t.Fatal("model discovery allowed a POST")
	}
	if x := antigravityCall(t, a, "POST", "/v1/chat/completions", object{"model": "wrong"}); x.Code != 404 {
		t.Fatal("routed unsupported model")
	}
	x := antigravityCall(t, a, "POST", "/v1/chat/completions", object{"model": "gemini-4-neon", "messages": []any{object{"role": "user", "content": "fixture"}}})
	if x.Code != 307 || hits != 1 || x.Header().Get("Location") != "" {
		t.Fatal("redirect forwarded to a client or followed upstream", x.Code, hits)
	}
}

func TestAntigravityDesktopZeroArgumentDeclaration(t *testing.T) {
	// A mock that enforces the specific 400 observed with the desktop tool set.
	for _, protocol := range []string{"openai", "genai"} {
		t.Run(protocol, func(t *testing.T) {
			count := 0
			a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
				count++
				b, err := readObject(r.Body, 2<<20)
				if err != nil {
					return nil, err
				}
				tools := arr(b["tools"])
				if len(tools) != 18 {
					return nil, fmt.Errorf("lost tools: %d", len(tools))
				}
				params := obj(nested(tools[0], "function", "parameters"))
				if params["type"] != "object" || obj(params["properties"]) == nil || len(obj(params["properties"])) != 0 {
					return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader("Bad Request\n")), Header: http.Header{"Content-Type": {"text/plain"}}}, nil
				}
				openMap := obj(nested(tools[1], "function", "parameters", "properties", "Args"))
				if openMap["type"] != "object" || len(openMap) != 2 || openMap["description"] != "arbitrary workflow arguments" {
					t.Fatal("nested open map changed", openMap)
				}
				fixed := obj(nested(tools[2], "function", "parameters"))
				if fixed["additionalProperties"] != false || str(arr(fixed["required"])[0]) != "minItems" || number(nested(fixed, "properties", "minItems", "minItems")) != 2 {
					t.Fatal("existing parameter contract changed", fixed)
				}
				return response(200, object{"id": "fixture", "object": "chat.completion", "choices": []any{object{"index": 0, "message": object{"role": "assistant", "content": "fixture answer"}, "finish_reason": "stop"}}}), nil
			})
			declarations := []any{object{"name": "list_plugin_accounts", "parameters": object{"type": "object"}}, object{"name": "run_workflow", "parameters": object{"type": "object", "properties": object{"Args": object{"description": "arbitrary workflow arguments", "type": "object"}}}}}
			for i := 2; i < 18; i++ {
				declarations = append(declarations, object{"name": fmt.Sprintf("fixture_%d", i), "parameters": object{"type": "object", "properties": object{"minItems": object{"type": "array", "minItems": 2, "items": object{"type": "string"}}}, "required": []any{"minItems"}, "additionalProperties": false}})
			}
			path := "/v1/chat/completions"
			chatTools := []any{}
			for _, fn := range declarations {
				chatTools = append(chatTools, object{"type": "function", "function": fn})
			}
			// No @effort: a root schema fix on its own must reach the wire.
			body := object{"model": "gemini-4-neon", "tools": chatTools, "messages": []any{object{"role": "user", "content": "hello"}}}
			if protocol == "genai" {
				path = "/v1beta/models/gemini-4-neon:generateContent"
				body = object{"contents": []any{object{"role": "user", "parts": []any{object{"text": "hello"}}}}, "tools": []any{object{"functionDeclarations": declarations}}}
			}
			w := antigravityCall(t, a, "POST", path, body)
			if w.Code != 200 || count != 1 || !strings.Contains(w.Body.String(), "fixture answer") {
				t.Fatal(w.Code, count, w.Body.String())
			}
		})
	}
}

func TestAntigravityNativeStreamStopsWhenBridgeDisabled(t *testing.T) {
	first := "data: {\"choices\":[{\"delta\":{\"content\":\"first\"}}]}\n\n"
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		reader, writer := io.Pipe()
		stop := context.AfterFunc(r.Context(), func() { writer.CloseWithError(context.Canceled) })
		go func() {
			defer stop()
			defer writer.Close()
			if _, err := io.WriteString(writer, first); err == nil {
				<-r.Context().Done()
			}
		}()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}, nil
	})
	srv := httptest.NewServer(http.HandlerFunc(a.antigravityGateway))
	defer srv.Close()
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", srv.URL+"/v1/chat/completions", strings.NewReader(`{"model":"gemini-4-neon","stream":true,"messages":[{"role":"user","content":"fixture"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := srv.Client()
	client.Timeout = 4 * time.Second
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	data := make([]byte, len(first))
	if _, err = io.ReadFull(res.Body, data); err != nil || string(data) != first {
		t.Fatal("first chunk did not flush", err)
	}
	a.mu.Lock()
	a.state.Antigravity = false
	a.resetServiceLocked("antigravity")
	a.mu.Unlock()
	rest, err := io.ReadAll(res.Body)
	if err == nil || len(rest) != 0 {
		t.Fatal("stale stream finished normally", string(rest), err)
	}
}
