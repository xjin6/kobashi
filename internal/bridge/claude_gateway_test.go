package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func serviceTestModel(id, vendor, path string) object {
	return object{"id": id, "name": id, "vendor": vendor, "model_picker_enabled": true, "policy": object{"state": "enabled"}, "supported_endpoints": []any{path}, "capabilities": object{"type": "chat", "supports": object{"tool_calls": true, "streaming": true, "reasoning_effort": []any{"low", "medium", "high", "xhigh", "max"}}}}
}
func prepareServiceApp(a *App, raw []object) {
	a.mu.Lock()
	a.state = session{Token: "synthetic-account", Claude: true, Grok: true, GrokRevision: "revision"}
	a.rawModels = raw
	a.rawAt = time.Now()
	a.bearer = "copilot-bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.mu.Unlock()
}
func callClaude(a *App, path string, body object, key string) *httptest.ResponseRecorder {
	method := "POST"
	if body == nil {
		method = "GET"
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(jsonBytes(body)))
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	r.Header.Set("anthropic-beta", "test-beta")
	w := httptest.NewRecorder()
	a.claudeGateway(w, r)
	return w
}
func decodedServiceResponse(t *testing.T, w *httptest.ResponseRecorder) object {
	t.Helper()
	var out object
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(w.Body.String(), err)
	}
	return out
}
func TestClaudeNativeGatewayModelsProtocolsAndCredentials(t *testing.T) {
	for _, format := range []string{"messages", "responses", "chat"} {
		t.Run(format, func(t *testing.T) {
			path := map[string]string{"messages": "/v1/messages", "responses": "/responses", "chat": "/chat/completions"}[format]
			model := serviceTestModel("gpt-6-test", "OpenAI", path)
			if format == "messages" {
				model = serviceTestModel("claude-sonnet-4.6", "Anthropic", path)
			}
			var calls int
			var sent object
			a := testApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != path {
					t.Fatalf("path %s", r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer copilot-bearer" {
					t.Fatal("client credentials forwarded")
				}
				if format == "messages" {
					if r.Header.Get("anthropic-beta") != "test-beta" || r.Header.Get("anthropic-version") != "2023-06-01" {
						t.Fatal("native headers missing")
					}
				} else if r.Header.Get("anthropic-beta") != "" {
					t.Fatal("native beta forwarded to other protocol")
				}
				_ = json.NewDecoder(r.Body).Decode(&sent)
				switch format {
				case "messages":
					return response(200, object{"id": "native", "content": []any{object{"type": "text", "text": "native"}}, "type": "message"}), nil
				case "responses":
					return response(200, object{"id": "responses", "status": "completed", "output": []any{object{"type": "message", "content": []any{object{"type": "output_text", "text": "native"}}}}}), nil
				default:
					return response(200, object{"id": "chat", "choices": []any{object{"message": object{"content": "native"}, "finish_reason": "stop"}}}), nil
				}
			})
			prepareServiceApp(a, []object{model})
			key, err := a.claudeGatewayKey()
			if err != nil {
				t.Fatal(err)
			}
			alias := buildClaudeRoutes([]object{model})[0].ID
			if w := callClaude(a, "/claude-desktop/v1/models", nil, "bad-key"); w.Code != 401 || calls != 0 {
				t.Fatal("bad key accepted")
			}
			w := callClaude(a, "/claude-desktop/v1/models", nil, key)
			if w.Code != 200 || obj(arr(decodedServiceResponse(t, w)["data"])[0])["id"] != alias {
				t.Fatal(w.Body.String())
			}
			body := object{"model": alias, "messages": []any{object{"role": "user", "content": "hello"}}, "max_tokens": 100, "output_config": object{"effort": "xhigh"}, "tools": []any{object{"name": "read", "input_schema": object{"type": "object"}}}}
			w = callClaude(a, "/claude-desktop/v1/messages", body, key)
			if w.Code != 200 || calls != 1 {
				t.Fatal(w.Code, w.Body.String(), calls)
			}
			if sent["model"] != model["id"] {
				t.Fatal("alias not resolved", sent)
			}
			if format == "messages" {
				want := clone(body)
				want["model"] = model["id"]
				if !reflect.DeepEqual(canonicalServiceValue(sent), canonicalServiceValue(want)) {
					t.Fatal("native message fields changed")
				}
			}
			if w := callClaude(a, "/v1/messages", object{"model": "claude-sonnet-kb-000000-000000", "messages": body["messages"]}, ""); w.Code != 404 || calls != 1 {
				t.Fatal("removed model silently remapped", w.Body.String())
			}
		})
	}
}
func searchFixtureOutput() object {
	return object{"id": "search", "status": "completed", "output": []any{object{"type": "web_search_call", "id": "search1", "status": "completed", "action": object{"type": "search", "query": "query", "sources": []any{object{"url": "https://example.com/verified", "title": "Verified"}}}}, object{"type": "message", "content": []any{object{"type": "output_text", "text": "Verified result.", "annotations": []any{object{"type": "url_citation", "url": "https://example.com/verified", "title": "Verified"}}}}}}, "usage": object{"input_tokens": 9, "output_tokens": 5}}
}
func TestClaudeHostedSearchOnlyRetriesUnsupportedToolAndOncePerAuthentication(t *testing.T) {
	for _, scenario := range []string{"fallback", "permission", "filter", "refresh-once", "native"} {
		t.Run(scenario, func(t *testing.T) {
			models := []object{serviceTestModel("gpt-6-main", "OpenAI", "/responses"), serviceTestModel("gpt-5.6-sol", "OpenAI", "/responses")}
			if scenario == "native" {
				models[0] = serviceTestModel("claude-sonnet-4.6", "Anthropic", "/v1/messages")
			}
			sent := []object{}
			refreshes := 0
			a := testApp(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "api.github.com" {
					refreshes++
					return response(200, object{"token": "refreshed-bearer", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
				}
				var payload object
				_ = json.NewDecoder(r.Body).Decode(&payload)
				sent = append(sent, payload)
				n := len(sent)
				if scenario == "permission" {
					return response(403, object{"error": object{"message": "Search disabled by organization"}}), nil
				}
				if scenario == "filter" {
					return response(400, object{"error": object{"param": "tools[0].filters.blocked_domains", "message": "web_search does not support blocked_domains"}}), nil
				}
				if scenario == "refresh-once" && (n == 1 || n == 3) {
					return response(401, object{"error": object{"message": "Token rejected"}}), nil
				}
				if n == 1 || (scenario == "refresh-once" && n == 2) {
					return response(400, object{"error": object{"param": "tools[0].type", "message": "This model does not support web_search"}}), nil
				}
				return response(200, searchFixtureOutput()), nil
			})
			prepareServiceApp(a, models)
			alias := claudePickerID(models[0])
			body := object{"model": alias, "messages": []any{object{"role": "user", "content": "Perform a web search for the query: query"}}, "tools": []any{object{"name": "web_search", "type": "web_search_20250305", "max_uses": 1}}, "max_tokens": 1000}
			w := callClaude(a, "/v1/messages", body, "")
			if scenario == "permission" || scenario == "filter" {
				if len(sent) != 1 || w.Code < 400 {
					t.Fatal(len(sent), w.Body.String())
				}
				return
			}
			if scenario == "refresh-once" {
				if w.Code != 401 || len(sent) != 3 || refreshes != 1 {
					t.Fatal(w.Code, len(sent), refreshes, w.Body.String())
				}
				return
			}
			if w.Code != 200 || len(sent) != 2 || sent[1]["model"] != "gpt-5.6-sol" {
				t.Fatal(w.Code, len(sent), w.Body.String())
			}
			answer := decodedServiceResponse(t, w)
			if obj(arr(answer["content"])[0])["type"] != "server_tool_use" {
				t.Fatal(answer)
			}
			if sent[1]["stream"] != false || obj(arr(sent[1]["input"])[0])["content"] != "query" {
				t.Fatal("search context leaked", sent[1])
			}
		})
	}
}
func TestServiceGatewaysCancelQuietUpstreamAcrossRapidToggle(t *testing.T) {
	for _, kind := range []string{"claude", "grok"} {
		t.Run(kind, func(t *testing.T) {
			entered := make(chan struct{})
			cancelled := make(chan struct{})
			a := testApp(t, func(r *http.Request) (*http.Response, error) {
				close(entered)
				<-r.Context().Done()
				close(cancelled)
				return nil, r.Context().Err()
			})
			model := serviceTestModel("gpt-6-test", "OpenAI", "/responses")
			if kind == "grok" {
				model = serviceTestModel("grok-4.3", "xAI", "/responses")
			}
			prepareServiceApp(a, []object{model})
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				w := httptest.NewRecorder()
				if kind == "claude" {
					body := object{"model": model["id"], "messages": []any{object{"role": "user", "content": "x"}}}
					r := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(jsonBytes(body)))
					a.claudeGateway(w, r)
				} else {
					key, e := a.GrokGatewayKey()
					if e != nil {
						return
					}
					body := object{"model": model["id"], "input": "x"}
					r := httptest.NewRequest("POST", "/v1/responses", bytes.NewReader(jsonBytes(body)))
					r.Header.Set("Authorization", "Bearer "+key)
					a.grokGateway(w, r)
				}
				done <- w
			}()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream never entered")
			}
			a.mu.Lock()
			a.resetServiceLocked(kind)
			if kind == "grok" {
				a.state.GrokRevision = "next"
			}
			a.mu.Unlock()
			select {
			case <-cancelled:
			case <-time.After(2 * time.Second):
				t.Fatal("quiet upstream not cancelled")
			}
			select {
			case w := <-done:
				if w.Code != 401 {
					t.Fatal(w.Code, w.Body.String())
				}
			case <-time.After(2 * time.Second):
				t.Fatal("gateway stuck")
			}
		})
	}
}
func TestGrokGatewayStrictModelPathAuthenticationAndRawResponse(t *testing.T) {
	var sent object
	var calls int
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		_ = json.NewDecoder(r.Body).Decode(&sent)
		if r.Header.Get("Authorization") != "Bearer copilot-bearer" || r.URL.Path != "/responses" {
			t.Fatal(r.Header, r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}, "Retry-After": []string{"7"}}, Body: io.NopCloser(strings.NewReader("{\"raw\":  true, \"unicode\":\"你好\"}"))}, nil
	})
	prepareServiceApp(a, []object{serviceTestModel("grok-4.3", "xAI", "/responses")})
	key, e := a.GrokGatewayKey()
	if e != nil {
		t.Fatal(e)
	}
	request := func(model, path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"`+model+`","input":"x","future":{"keep":true}}`))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		a.grokGateway(w, r)
		return w
	}
	for _, tc := range []struct {
		model, path, key string
		status           int
	}{{"grok-4.3", "/v1/responses", "wrong", 401}, {"gpt-6", "/v1/responses", key, 404}, {"grok-4.3", "/v1/chat/completions", key, 400}} {
		if w := request(tc.model, tc.path, tc.key); w.Code != tc.status {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if calls != 0 {
		t.Fatal("rejected requests went upstream")
	}
	w := request("grok-4.3", "/v1/responses", key)
	if w.Code != 200 || w.Body.String() != "{\"raw\":  true, \"unicode\":\"你好\"}" || w.Header().Get("Retry-After") != "7" || nested(sent, "future", "keep") != true {
		t.Fatal(w.Code, w.Body.String(), sent)
	}
}
func TestClaudeStreamingProgressBeforeTerminal(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	var mu sync.Mutex
	output := &serviceProgressWriter{}
	done := make(chan error, 1)
	go func() { done <- translateClaudeStream("responses", reader, output, "caller", "gpt-6-test", 0) }()
	first := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\"}}\n\ndata: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"delta\":\"progress\"}\n\n"
	_, _ = writer.Write([]byte(first))
	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		seen := strings.Contains(output.snapshot(), "progress")
		mu.Unlock()
		if seen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("buffered entire turn")
		}
		time.Sleep(time.Millisecond)
	}
	_, _ = writer.Write([]byte("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"progress\"}]}]}}\n\n"))
	_ = writer.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.snapshot(), "message_stop") != 2 {
		t.Fatal("terminal event count")
	}
}

type serviceProgressWriter struct {
	mu sync.Mutex
	bytes.Buffer
}

func (w *serviceProgressWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Buffer.Write(p)
}
func (w *serviceProgressWriter) snapshot() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Buffer.String()
}

func TestDesktopLauncherSingleFlightAndNoArbitraryProgram(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	l := &desktopLauncher{Platform: "windows", Home: t.TempDir(), CodexHome: t.TempDir(), Exists: func(string) bool { return false }, Wait: waitLaunch, pending: map[string]*launchOperation{}, Run: func(ctx context.Context, file string, args, env []string) (string, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if file != "powershell.exe" || args[len(args)-1] != windowsClaudeOpen {
			return "", errors.New("unexpected executable")
		}
		if n == 1 {
			close(entered)
		}
		select {
		case <-release:
			return "opened", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}}
	done := make(chan error, 2)
	go func() { _, e := l.open(context.Background(), "claude"); done <- e }()
	<-entered
	go func() { _, e := l.open(context.Background(), "claude"); done <- e }()
	time.Sleep(20 * time.Millisecond)
	close(release)
	for i := 0; i < 2; i++ {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatal("duplicate desktop process launch", calls)
	}
}
