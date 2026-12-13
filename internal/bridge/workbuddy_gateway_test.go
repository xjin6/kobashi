package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func workbuddyTestApp(t *testing.T, transport roundTripFunc) *App {
	t.Helper()
	a := testApp(t, transport)
	a.state = session{Token: "synthetic-github-account", WorkBuddy: true}
	a.bearer = "synthetic-copilot-token"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.rawModels = []object{workbuddyTestModel()}
	a.rawAt = time.Now()
	return a
}

func workbuddyCall(t *testing.T, a *App, body object, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	key, err := a.WorkBuddyGatewayKey()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(jsonBytes(body)))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Cookie", "personal-workbuddy-cookie-must-not-leak")
	r.Header.Set("X-WorkBuddy-Account", "personal-account-must-not-leak")
	if mutate != nil {
		mutate(r)
	}
	w := httptest.NewRecorder()
	a.workbuddyGateway(w, r)
	return w
}

func TestWorkBuddyGatewayPreservesNativeResponsesHarnessAndCredentialBoundary(t *testing.T) {
	request := object{
		"model": "gpt-6.2-sol", "stream": false, "store": false,
		"instructions": "official WorkBuddy harness instructions",
		"include":      []any{"reasoning.encrypted_content"},
		"reasoning":    object{"effort": "high", "summary": "auto"},
		"input": []any{
			object{"role": "user", "content": []any{object{"type": "input_text", "text": "inspect"}, object{"type": "input_image", "image_url": "data:image/png;base64,cG5n"}}},
			object{"type": "reasoning", "id": "rs_1", "encrypted_content": "opaque-reasoning"},
			object{"type": "function_call", "id": "fc_1", "call_id": "call_1", "name": "Read", "arguments": `{"path":"a"}`},
			object{"type": "function_call_output", "call_id": "call_1", "output": []any{object{"type": "input_text", "text": "result"}, object{"type": "input_image", "image_url": "data:image/png;base64,b3V0"}}},
		},
		"tools":       []any{object{"type": "function", "name": "Read", "description": "native tool", "parameters": object{"type": "object", "properties": object{"path": object{"type": "string"}}, "required": []any{"path"}}, "strict": true}},
		"tool_choice": object{"type": "function", "name": "Read"},
		"metadata":    object{"workbuddy": "keep", "large": json.Number("9007199254740993")},
	}
	original := jsonBytes(request)
	var upstream []byte
	a := workbuddyTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.githubcopilot.com" || r.URL.Path != "/responses" {
			t.Errorf("unexpected upstream route: %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-copilot-token" {
			t.Errorf("local key was forwarded or Copilot token missing: %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-WorkBuddy-Account") != "" {
			t.Errorf("personal WorkBuddy credentials leaked upstream: %#v", r.Header)
		}
		upstream, _ = io.ReadAll(r.Body)
		return response(200, object{
			"id": "resp_1", "object": "response", "model": "gpt-6.2-sol", "status": "completed",
			"output": []any{object{"type": "message", "id": "msg_1", "role": "assistant", "phase": "final_answer", "content": []any{object{"type": "output_text", "text": "done"}}}},
			"usage":  object{"input_tokens": 9, "output_tokens": 2},
		}), nil
	})
	w := workbuddyCall(t, a, request, nil)
	if w.Code != 200 {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	if !bytes.Equal(upstream, original) {
		t.Fatalf("native Responses request changed\nwant: %s\n got: %s", original, upstream)
	}
	var reply object
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || nested(reply, "output") == nil || nested(reply, "usage", "input_tokens") != float64(9) {
		t.Fatalf("native response changed: %s, %v", w.Body.String(), err)
	}
}

func TestWorkBuddyTitleEffortNoneUsesLeastSupportedReasoning(t *testing.T) {
	route := workbuddyModels([]object{workbuddyTestModel()})[0]
	route.Efforts = []string{"medium", "high", "low"}
	request := object{
		"model":             route.ID,
		"input":             "Generate a concise session title.",
		"max_output_tokens": 80,
		"reasoning":         object{"effort": "none", "summary": "auto"},
	}
	wire, names, err := prepareWorkBuddyRequest(jsonBytes(request), request, route)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := decodeObject(wire)
	if err != nil || nested(prepared, "reasoning", "effort") != "low" || nested(prepared, "reasoning", "summary") != "auto" {
		t.Fatalf("title effort was not narrowly repaired: %#v, %v", prepared, err)
	}

	chatRoute := route
	chatRoute.Format, chatRoute.Endpoint = "chat", "/chat/completions"
	a := testApp(t, nil)
	payload, _, err := a.workbuddyChatRequest(t.Context(), prepared, chatRoute, names)
	if err != nil || payload["reasoning_effort"] != "low" {
		t.Fatalf("Chat facade lost the repaired title effort: %#v, %v", payload, err)
	}

	for _, unsupported := range []string{"minimal", "ultra-fast", "max"} {
		body := object{"model": route.ID, "input": "title", "reasoning": object{"effort": unsupported}}
		if _, _, err := prepareWorkBuddyRequest(jsonBytes(body), body, route); err == nil {
			t.Fatalf("unsupported ordinary effort %q was silently changed", unsupported)
		}
	}

	allowsNone := route
	allowsNone.Efforts = append([]string{"none"}, route.Efforts...)
	body := object{"model": route.ID, "input": "title", "reasoning": object{"effort": "none"}}
	original := jsonBytes(body)
	unchanged, _, err := prepareWorkBuddyRequest(original, body, allowsNone)
	if err != nil || !bytes.Equal(unchanged, original) {
		t.Fatalf("a supported none effort was rewritten: %s, %v", unchanged, err)
	}
}

func TestWorkBuddyFriendlyClientIDMapsToAndFromNativeUpstreamModel(t *testing.T) {
	const clientID = "GPT-6.2 Sol · Kobashi"
	a := workbuddyTestApp(t, func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		body, _ := decodeObject(data)
		if body["model"] != "gpt-6.2-sol" {
			t.Fatalf("friendly client ID reached Copilot: %#v", body["model"])
		}
		return response(200, object{"id": "resp", "object": "response", "status": "completed", "model": "gpt-6.2-sol", "output": []any{}}), nil
	})
	w := workbuddyCall(t, a, object{"model": clientID, "input": "hi"}, nil)
	if w.Code != 200 {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	var got object
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got["model"] != clientID {
		t.Fatalf("upstream model was not restored to the friendly client ID: %#v", got)
	}
}

func TestWorkBuddyModelsEndpointPublishesOnlyFriendlyClientIDs(t *testing.T) {
	a := workbuddyTestApp(t, nil)
	key, err := a.WorkBuddyGatewayKey()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	a.workbuddyGateway(w, r)
	if w.Code != 200 {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	var got object
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	rows := arr(got["data"])
	if len(rows) != 1 || obj(rows[0])["id"] != "GPT-6.2 Sol · Kobashi" || obj(rows[0])["display_name"] != "GPT-6.2 Sol · Kobashi" || strings.Contains(str(obj(rows[0])["id"]), ":") {
		t.Fatalf("models endpoint leaked the raw model ID: %#v", rows)
	}
}

func TestWorkBuddyGatewayKeepsNeonOnResponsesFacadeWhileRoutingCopilotChat(t *testing.T) {
	neon := clone(workbuddyTestModel())
	neon["id"], neon["name"], neon["vendor"] = "gemini-4-neon", "Gemini 4 Neon", "Google"
	neon["supported_endpoints"] = []any{"/chat/completions"}
	var upstream object
	a := workbuddyTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("Neon did not route to Copilot Chat: %s", r.URL.Path)
		}
		data, _ := io.ReadAll(r.Body)
		upstream, _ = decodeObject(data)
		return response(200, object{
			"id": "chatcmpl-neon", "created": 11, "model": "gemini-4-neon",
			"choices": []any{object{"index": 0, "finish_reason": "stop", "message": object{"role": "assistant", "reasoning_text": "checked", "reasoning_opaque": "opaque", "content": "Neon answer"}}},
			"usage":   object{"prompt_tokens": 9, "completion_tokens": 3, "total_tokens": 12},
		}), nil
	})
	a.rawModels = []object{neon}
	w := workbuddyCall(t, a, object{
		"model": "Gemini 4 Neon · Kobashi", "stream": false, "instructions": "official WorkBuddy harness",
		"reasoning": object{"effort": "medium", "summary": "auto"},
		"input":     []any{object{"role": "user", "content": []any{object{"type": "input_text", "text": "hello"}}}},
	}, nil)
	if w.Code != 200 {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
	}
	if upstream["model"] != "gemini-4-neon" || upstream["reasoning_effort"] != "medium" || obj(arr(upstream["messages"])[0])["role"] != "system" {
		t.Fatalf("Responses harness was not translated to Chat: %#v", upstream)
	}
	var got object
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["object"] != "response" || got["status"] != "completed" || got["model"] != "Gemini 4 Neon · Kobashi" || nested(got, "usage", "input_tokens") != float64(9) {
		t.Fatalf("Chat response was not restored to Responses: %#v", got)
	}
	output := arr(got["output"])
	if len(output) != 2 || obj(output[0])["type"] != "reasoning" || nested(arr(obj(output[1])["content"])[0], "text") != "Neon answer" || nested(arr(obj(output[1])["content"])[0], "annotations") == nil {
		t.Fatalf("Neon reasoning/text lifecycle was not preserved: %#v", output)
	}
}

func TestWorkBuddyResponsesToolAliasesAndSchemaRepairsRoundTrip(t *testing.T) {
	name := "$mcp(chrome_devtools/evaluate_script)"
	body := object{
		"model": "custom-local:gpt-6.2-sol", "stream": true,
		"input":       []any{object{"type": "function_call", "id": "old", "call_id": "call", "name": name, "arguments": `{}`}},
		"tools":       []any{object{"type": "function", "name": name, "parameters": object{"type": "object", "$schema": "https://json-schema.org/draft/2020-12/schema"}}},
		"tool_choice": object{"type": "function", "name": name},
	}
	route := workbuddyModels([]object{workbuddyTestModel()})[0]
	wire, names, err := prepareWorkBuddyRequest(jsonBytes(body), body, route)
	if err != nil {
		t.Fatal(err)
	}
	alias := names.wire(name)
	if alias == name || !copilotToolName.MatchString(alias) {
		t.Fatalf("invalid tool was not mapped safely: %q", alias)
	}
	var prepared object
	if err := json.Unmarshal(wire, &prepared); err != nil {
		t.Fatal(err)
	}
	tool := obj(arr(prepared["tools"])[0])
	if prepared["model"] != route.ID || tool["name"] != alias || nested(tool, "parameters", "$schema") != nil || nested(tool, "parameters", "properties") == nil ||
		obj(arr(prepared["input"])[0])["name"] != alias || nested(prepared, "tool_choice", "name") != alias {
		t.Fatalf("tool request mapping incomplete: %#v", prepared)
	}
	aliases := map[string]string{alias: name}
	responseBytes, err := workbuddyResponse(jsonBytes(object{"output": []any{object{"type": "function_call", "id": "item", "call_id": "call", "name": alias, "arguments": `{}`}}}), aliases, modelAlias{})
	if err != nil {
		t.Fatal(err)
	}
	var restored object
	_ = json.Unmarshal(responseBytes, &restored)
	if obj(arr(restored["output"])[0])["name"] != name {
		t.Fatalf("non-streaming tool name was not restored: %s", responseBytes)
	}

	events := "event: response.created\ndata: " + string(jsonBytes(object{"type": "response.created", "response": object{"id": "resp", "output": []any{}}})) + "\n\n" +
		"event: response.output_item.added\ndata: " + string(jsonBytes(object{"type": "response.output_item.added", "response_id": "resp", "output_index": 0, "item": object{"type": "function_call", "id": "item-one", "call_id": "call-one", "name": alias, "arguments": ""}})) + "\n\n" +
		"event: response.output_item.done\ndata: " + string(jsonBytes(object{"type": "response.output_item.done", "response_id": "wrong", "output_index": 0, "item": object{"type": "function_call", "id": "item-two", "call_id": "call-two", "name": alias, "arguments": `{}`}})) + "\n\n"
	var output bytes.Buffer
	if err := workbuddyStream(strings.NewReader(events), &output, aliases, modelAlias{}, nil); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	if strings.Contains(text, alias) || strings.Count(text, name) != 2 || strings.Contains(text, `"response_id":"wrong"`) || strings.Contains(text, `"id":"item-two"`) || strings.Contains(text, `"call_id":"call-two"`) {
		t.Fatalf("stream aliases/IDs were not normalized: %s", text)
	}
}

func TestWorkBuddyResponseNormalizesStrictCompletionUsageAndAnnotations(t *testing.T) {
	completion := object{
		"type": "response.completed",
		"response": object{
			"status": "completed",
			"output": []any{object{"type": "message", "content": []any{
				object{"type": "output_text", "text": "done"},
			}}},
			"usage": object{
				"input_tokens": 9,
				"input_tokens_details": object{
					"cached_tokens":              4,
					"cache_write_tokens_details": object{"ephemeral_5m_input_tokens": 2},
				},
				"request_usage_entries": []any{object{
					"input_tokens_details": object{
						"cached_tokens":              1,
						"cache_write_tokens_details": object{"ephemeral_5m_input_tokens": 1},
					},
				}},
			},
		},
	}
	data, err := workbuddyResponse(jsonBytes(completion), nil, modelAlias{})
	if err != nil {
		t.Fatal(err)
	}
	var got object
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if nested(got, "response", "usage", "input_tokens_details", "cache_write_tokens_details") != nil ||
		nested(arr(nested(got, "response", "usage", "request_usage_entries"))[0], "input_tokens_details", "cache_write_tokens_details") != nil {
		t.Fatalf("WorkBuddy-incompatible cache write details survived: %s", data)
	}
	if nested(got, "response", "usage", "input_tokens_details", "cached_tokens") != float64(4) ||
		nested(arr(nested(got, "response", "output"))[0], "content") == nil {
		t.Fatalf("standard usage/output fields changed: %s", data)
	}
	part := obj(arr(nested(arr(nested(got, "response", "output"))[0], "content"))[0])
	if annotations, exists := part["annotations"]; !exists || len(arr(annotations)) != 0 {
		t.Fatalf("strict output_text annotations were not supplied: %#v", part)
	}

	// An already numeric extension is valid for WorkBuddy and remains intact.
	nested(completion, "response", "usage", "input_tokens_details").(object)["cache_write_tokens_details"] = 2
	data, err = workbuddyResponse(jsonBytes(completion), nil, modelAlias{})
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(data, &got)
	if nested(got, "response", "usage", "input_tokens_details", "cache_write_tokens_details") != float64(2) {
		t.Fatalf("numeric cache write detail was removed: %s", data)
	}
}

func TestWorkBuddyStreamNormalizesCompletionAfterTextWasDelivered(t *testing.T) {
	events := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"done\"}\n\n" +
		"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"model\":\"gpt-6.2-sol\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"done\"}]}],\"usage\":{\"input_tokens\":9,\"input_tokens_details\":{\"cached_tokens\":4,\"cache_write_tokens_details\":{\"ephemeral_5m_input_tokens\":2}}}}}\n\n"
	var output bytes.Buffer
	if err := workbuddyStream(strings.NewReader(events), &output, nil, modelAlias{From: "gpt-6.2-sol", To: "GPT-6.2 Sol · Kobashi"}, nil); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	if !strings.Contains(text, `"delta":"done"`) || strings.Contains(text, "cache_write_tokens_details") || !strings.Contains(text, `"annotations":[]`) || !strings.Contains(text, `"model":"GPT-6.2 Sol · Kobashi"`) || !strings.Contains(text, "response.completed") {
		t.Fatalf("stream completion was not made WorkBuddy-safe: %s", text)
	}
}

func TestWorkBuddyGatewayRejectsLocalAuthAndPermissionFailuresBeforeInference(t *testing.T) {
	var calls atomic.Int32
	a := workbuddyTestApp(t, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("network must not be used")
	})
	w := workbuddyCall(t, a, object{"model": "gpt-6.2-sol", "input": "hi"}, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer wrong")
	})
	if w.Code != 401 || calls.Load() != 0 {
		t.Fatalf("invalid local key reached upstream: HTTP %d calls %d", w.Code, calls.Load())
	}

	a.rawModels, a.rawAt = nil, time.Time{}
	a.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.URL.Path == "/models" {
			return response(503, object{"error": object{"message": "catalog unavailable"}}), nil
		}
		return nil, errors.New("inference must not run after permission refresh failed")
	})
	w = workbuddyCall(t, a, object{"model": "gpt-6.2-sol", "input": "hi"}, nil)
	if w.Code != 503 || calls.Load() != 3 || !strings.Contains(w.Body.String(), "model directory refresh failed after 3 attempt") {
		t.Fatalf("permission failure used stale catalog or inferred: HTTP %d calls %d body %s", w.Code, calls.Load(), w.Body.String())
	}
}

func TestWorkBuddyGatewayRefreshesCopilotTokenOnceWithoutForwardingGitHubToken(t *testing.T) {
	var inference, refresh atomic.Int32
	a := workbuddyTestApp(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "api.githubcopilot.com":
			n := inference.Add(1)
			if n == 1 {
				if r.Header.Get("Authorization") != "Bearer synthetic-copilot-token" {
					t.Errorf("first Copilot token: %q", r.Header.Get("Authorization"))
				}
				return response(401, object{"error": object{"message": "token expired"}}), nil
			}
			if r.Header.Get("Authorization") != "Bearer refreshed-copilot-token" || strings.Contains(r.Header.Get("Authorization"), "synthetic-github-account") {
				t.Errorf("GitHub account token leaked to inference: %q", r.Header.Get("Authorization"))
			}
			return response(200, object{"id": "resp", "output": []any{}}), nil
		case "api.github.com":
			refresh.Add(1)
			if r.URL.Path != "/copilot_internal/v2/token" || r.Header.Get("Authorization") != "token synthetic-github-account" {
				t.Errorf("unexpected token refresh request: %s %#v", r.URL, r.Header)
			}
			return response(200, object{"token": "refreshed-copilot-token", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		default:
			return nil, errors.New("unexpected host")
		}
	})
	w := workbuddyCall(t, a, object{"model": "gpt-6.2-sol", "input": "hi"}, nil)
	if w.Code != 200 || inference.Load() != 2 || refresh.Load() != 1 {
		t.Fatalf("bounded auth retry failed: HTTP %d inference %d refresh %d body %s", w.Code, inference.Load(), refresh.Load(), w.Body.String())
	}
}

func TestWorkBuddyEpochCancelsOnlyWorkBuddyRequests(t *testing.T) {
	a := testApp(t, nil)
	workbuddy, cancelWorkBuddy, staleWorkBuddy := a.bindSession(context.Background(), "workbuddy")
	defer cancelWorkBuddy()
	claude, cancelClaude, staleClaude := a.bindSession(context.Background(), "claude")
	defer cancelClaude()
	a.mu.Lock()
	a.resetServiceLocked("workbuddy")
	a.mu.Unlock()
	select {
	case <-workbuddy.Done():
	case <-time.After(time.Second):
		t.Fatal("WorkBuddy off/on did not cancel its old request")
	}
	if !staleWorkBuddy() || staleClaude() || claude.Err() != nil {
		t.Fatal("WorkBuddy cancellation crossed into Claude")
	}
}

func TestWorkBuddyGatewayRequestStopsWhenBridgeIsDisabled(t *testing.T) {
	entered := make(chan struct{})
	a := workbuddyTestApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- workbuddyCall(t, a, object{"model": "gpt-6.2-sol", "input": "hi"}, nil) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("request never reached synthetic upstream")
	}
	a.mu.Lock()
	a.state.WorkBuddy = false
	a.resetServiceLocked("workbuddy")
	a.mu.Unlock()
	select {
	case w := <-done:
		if w.Code != 401 {
			t.Fatalf("cancelled session returned HTTP %d: %s", w.Code, w.Body.String())
		}
	case <-time.After(time.Second):
		t.Fatal("disabled WorkBuddy request did not stop")
	}
}

func TestWorkBuddyGatewayHandlesUserAndParallelToolPDFsOnBothTransports(t *testing.T) {
	data, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"/responses", "/chat/completions"} {
		t.Run(endpoint, func(t *testing.T) {
			if endpoint == "/chat/completions" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
				t.Skip("requires a supported native PDF decoder")
			}
			model := workbuddyNeonRoute().Model
			model["supported_endpoints"] = []any{endpoint}
			file := object{"type": "input_file", "filename": "report.pdf", "file_data": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(data)}
			input := []any{
				object{"role": "user", "content": []any{object{"type": "input_text", "text": "read the document"}, file}},
				object{"type": "function_call", "name": "read", "arguments": "{}", "call_id": "pdf"},
				object{"type": "function_call", "name": "stat", "arguments": "{}", "call_id": "size"},
				object{"type": "function_call_output", "call_id": "pdf", "output": []any{file}},
				object{"type": "function_call_output", "call_id": "size", "output": "two pages"},
			}
			calls := 0
			a := workbuddyTestApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				payload, err := readObject(r.Body, 16<<20)
				if err != nil || r.URL.Path != endpoint || r.Header.Get("X-Initiator") != "agent" {
					t.Fatalf("incorrect attachment route, initiator or body: %s %s %v", r.URL.Path, r.Header.Get("X-Initiator"), err)
				}
				if endpoint == "/responses" {
					if !bytes.Equal(jsonBytes(payload["input"]), jsonBytes(input)) {
						t.Fatal("original Responses file or parallel invocation was rewritten")
					}
					return response(200, object{"id": "resp-test", "output": []any{}}), nil
				}
				turns := arr(payload["messages"])
				if len(turns) != 5 || obj(turns[2])["tool_call_id"] != "pdf" || obj(turns[3])["tool_call_id"] != "size" || obj(turns[4])["role"] != "user" {
					t.Fatalf("interrupted parallel tool reply sequence: %d messages", len(turns))
				}
				if r.Header.Get("Copilot-Vision-Request") != "true" || strings.Contains(string(jsonBytes(turns)), "data:application/pdf") {
					t.Fatal("Chat-only PDF pages were not submitted as vision")
				}
				for _, turn := range []any{turns[0], turns[4]} {
					images := []string{}
					for _, p := range arr(obj(turn)["content"]) {
						if obj(p)["type"] != "image_url" {
							continue
						}
						url := str(nested(p, "image_url", "url"))
						header, encoded, ok := strings.Cut(url, ",")
						raw, err := base64.StdEncoding.DecodeString(encoded)
						if !ok || !strings.HasPrefix(header, "data:image/") || err != nil {
							t.Fatal("page did not contain image data")
						}
						if config, _, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || config.Width == 0 || config.Height == 0 {
							t.Fatal("undecodable PDF page")
						}
						images = append(images, url)
					}
					if len(images) != 2 || images[0] == images[1] || !strings.Contains(string(jsonBytes(turn)), "report.pdf") {
						t.Fatal("PDF pages or filename missing")
					}
				}
				return response(200, object{"id": "chat-pdf", "choices": []any{object{"finish_reason": "stop", "message": object{"role": "assistant", "content": "read"}}}}), nil
			})
			a.rawModels = []object{model}
			result := workbuddyCall(t, a, object{"model": "gemini-4-neon", "input": input}, nil)
			if result.Code != 200 || calls != 1 {
				t.Fatalf("HTTP %d, calls %d, %s", result.Code, calls, result.Body.String())
			}
		})
	}
}

func TestWorkBuddyOpaqueDataWithToolShapedObjectsIsPreserved(t *testing.T) {
	name := "mcp/namespaced"
	literal := object{"type": "function", "name": name}
	body := object{"model": "gpt-6.2-sol", "input": []any{object{"type": "function_call_output", "call_id": "c", "output": literal}},
		"tools":    []any{object{"type": "function", "name": name, "parameters": object{"type": "object", "examples": []any{literal}}}},
		"metadata": literal}
	_, mapping, err := prepareWorkBuddyRequest(jsonBytes(body), body, workbuddyModels([]object{workbuddyTestModel()})[0])
	if err != nil || mapping.wire(name) == name || str(literal["name"]) != name {
		t.Fatalf("protocol names were not isolated from user data: %+v, %v", literal, err)
	}
	opaque := object{"type": "function_call", "name": mapping.wire(name), "cache_write_tokens_details": object{"verbatim": true}}
	result, err := workbuddyResponse(jsonBytes(object{"metadata": opaque}), map[string]string{mapping.wire(name): name}, modelAlias{})
	if err != nil || !bytes.Equal(result, jsonBytes(object{"metadata": opaque})) {
		t.Fatalf("output metadata was rewritten: %s, %v", result, err)
	}
}
