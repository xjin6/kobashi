package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func antigravityTestModel() object {
	return object{"id": "gemini-4-neon", "name": "Gemini 4 Neon", "vendor": "Google", "model_picker_enabled": true,
		"supported_endpoints": []any{"/chat/completions"}, "capabilities": object{"type": "chat",
			"supports": object{"streaming": true, "tool_calls": true, "parallel_tool_calls": true, "vision": true, "reasoning_effort": []any{"low", "medium", "high", "xhigh"}},
			"limits":   object{"max_context_window_tokens": 1048576, "max_prompt_tokens": 983040, "max_output_tokens": 65536, "vision": object{"max_prompt_images": 10, "max_prompt_image_size": 3145728, "supported_media_types": []any{"image/png", "image/jpeg"}}}}}
}
func antigravityTestApp(t *testing.T, transport roundTripFunc) *App {
	a := testApp(t, transport)
	a.state = session{Token: "synthetic-account", Antigravity: true}
	a.bearer = "synthetic-copilot"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.rawModels = []object{antigravityTestModel()}
	a.rawAt = time.Now()
	return a
}
func antigravityCall(t *testing.T, a *App, method, path string, body object) *httptest.ResponseRecorder {
	t.Helper()
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(jsonBytes(body)))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "native-google-login-must-not-leak")
	w := httptest.NewRecorder()
	a.antigravityGateway(w, r)
	return w
}

func TestAntigravityGenAIEndpointVersions(t *testing.T) {
	for _, version := range []string{"v1beta", "v1"} {
		t.Run(version, func(t *testing.T) {
			calls := 0
			a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				payload, err := readObject(r.Body, 1<<20)
				if err != nil || r.URL.Path != "/chat/completions" || r.Header.Get("X-Goog-Api-Key") != "" || r.Header.Get("Authorization") != "Bearer synthetic-copilot" {
					t.Fatal("unexpected route or credentials", r.URL.Path, err)
				}
				if payload["model"] != "gemini-4-neon" || payload["reasoning_effort"] != "high" || nested(arr(payload["tools"])[0], "function", "name") != "read_file" {
					t.Fatal("lost model, effort or tool declaration", payload)
				}
				if payload["stream"] == true {
					stream := "data: " + string(jsonBytes(object{"choices": []any{object{"index": 0, "delta": object{"content": "answer"}, "finish_reason": "stop"}}})) + "\n\ndata: [DONE]\n\n"
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream))}, nil
				}
				return response(200, object{"choices": []any{object{"message": object{"content": "answer"}, "finish_reason": "stop"}}}), nil
			})
			key, err := a.localGatewayKey("antigravity-gateway.key", true)
			if err != nil {
				t.Fatal(err)
			}
			base := "/" + version + "/models"
			model := "/gemini-4-neon@high"
			body := object{
				"contents": []any{object{"role": "user", "parts": []any{object{"text": "question"}}}},
				"tools":    []any{object{"functionDeclarations": []any{object{"name": "read_file"}}}},
			}
			for _, tc := range []struct {
				method, suffix string
				code           int
				want           string
			}{
				{"GET", "", 200, `"models":[`},
				{"GET", model, 200, `"name":"models/` + strings.TrimPrefix(model, "/") + `"`},
				{"POST", model + ":countTokens", 200, `"totalTokens":`},
				{"POST", model + ":generateContent", 200, `"text":"answer"`},
				{"POST", model + ":streamGenerateContent?alt=sse", 200, `"finishReason":"STOP"`},
				{"POST", model + ":embedContent", 404, ""},
				{"POST", "/gemini-4-neon@max:generateContent", 404, ""},
			} {
				r := httptest.NewRequest(tc.method, base+tc.suffix, bytes.NewReader(jsonBytes(body)))
				r.Header.Set("X-Goog-Api-Key", key)
				r.Header.Set("User-Agent", "Antigravity/99.0.0")
				w := httptest.NewRecorder()
				a.antigravityGateway(w, r)
				if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
					t.Errorf("%s: HTTP %d %s", r.URL, w.Code, w.Body.String())
				}
			}
			if calls != 2 {
				t.Fatalf("expected exactly two inference calls, got %d", calls)
			}
		})
	}
}

func TestAntigravityStableGenAIBoundaries(t *testing.T) {
	a, calls := antigravitySearchApp(t)
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		t.Fatal(err)
	}
	list := antigravityCall(t, a, "GET", "/v1/models", nil)
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"object":"list"`) || strings.Contains(list.Body.String(), `"models":`) {
		t.Fatal("Bearer OpenAI model list changed", list.Body.String())
	}
	body := object{
		"systemInstruction": object{"parts": []any{object{"text": "private workspace"}}},
		"contents":          []any{object{"role": "user", "parts": []any{object{"text": "Go stable"}}}},
		"tools":             []any{object{"googleSearch": object{}}},
		"generationConfig":  object{"temperature": 0, "topP": 1},
	}
	for _, tc := range []struct {
		path, localKey string
		code           int
	}{
		{"/v1/models/gemini-3-flash-preview:generateContent", key, 404},
		{"/v1/models/gemini-4-neon:generateContent", "wrong-key", 401},
		{"/v1/chat/completions", key, 401},
		{"/v2/models/gemini-4-neon:generateContent", key, 404},
	} {
		r := httptest.NewRequest("POST", tc.path, bytes.NewReader(jsonBytes(body)))
		r.Header.Set("X-Goog-Api-Key", tc.localKey)
		r.Header.Set("User-Agent", "GeminiCLI-tui/"+geminiCLIReviewedVersion+"/gemini-4-neon (darwin; arm64; terminal)")
		w := httptest.NewRecorder()
		a.antigravityGateway(w, r)
		if w.Code != tc.code || *calls != 0 {
			t.Fatal("unexpected protocol, authentication or CLI utility scope", tc.path, w.Code, *calls)
		}
	}
}

func TestAntigravityCatalogUsesRealLimitsAndEfforts(t *testing.T) {
	m := antigravityTestModel()
	models := antigravityModels([]object{m})
	if len(models) != 4 {
		t.Fatal(models)
	}
	profile, err := antigravityConfigModels(models, "genai")
	if err != nil {
		t.Fatal(err)
	}
	if profile["defaultModelId"] != "gemini-4-neon@medium" {
		t.Fatal(profile)
	}
	extra := obj(arr(profile["list"])[3])
	if extra["modelId"] != "gemini-4-neon@xhigh" || extra["displayName"] != "Gemini 4 Neon (XHigh)" || number(extra["maxTokens"]) != 1048576 || number(extra["maxOutputTokens"]) != 65536 || extra["supportsImages"] != true {
		t.Fatal(extra)
	}
	if number(antigravityPublicModel(models[3])["inputTokenLimit"]) != 983040 {
		t.Fatal("input and total context were conflated")
	}
	for _, patch := range []object{{"vendor": "Other"}, {"policy": object{"state": "disabled"}}, {"model_picker_enabled": false}, {"supported_endpoints": []any{"/responses"}}, {"id": "../../gemini-4-neon"}, {"description": "Internal only"}} {
		bad := clone(m)
		for k, v := range patch {
			bad[k] = v
		}
		if len(antigravityModels([]object{bad})) != 0 {
			t.Fatal("ineligible model published", patch)
		}
	}
	if resolveAntigravityModel(models, "gemini-4-neon@max") != nil || resolveAntigravityModel(models, "other") != nil {
		t.Fatal("unknown model/effort fell back")
	}
}

func TestAntigravityManagedProfilePreservesPersonalLogin(t *testing.T) {
	a := antigravityTestApp(t, nil)
	personal := []byte("{\n \"plugins\":{\"keep\":true},\"userSettings\":{\"id\":9007199254740993}\n}\n")
	if err := writeAtomic(a.antigravityUserConfigPath(), personal); err != nil {
		t.Fatal(err)
	}
	login := filepath.Join(a.options.Home, ".gemini", "antigravity", "native-login-fixture.json")
	credential := []byte(`{"nativeLogin":"synthetic-do-not-change"}`)
	if err := writeAtomic(login, credential); err != nil {
		t.Fatal(err)
	}
	if err := a.injectAntigravity(a.ctx); err != nil {
		t.Fatal(err)
	}
	actualPersonal, _ := os.ReadFile(a.antigravityUserConfigPath())
	if !bytes.Equal(actualPersonal, personal) {
		t.Fatal("managed bridge changed the personal Antigravity profile")
	}
	managed, applied, err := antigravityReadConfig(a.antigravityConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if nested(managed, "gateway", "wireProtocol") != "genai" || nested(managed, "gateway", "enabled") != true || nested(managed, "models", "defaultModelId") != "gemini-4-neon@medium" {
		t.Fatal(managed)
	}
	before, _ := os.Stat(a.antigravityConfigPath())
	if err := a.injectAntigravity(a.ctx); err != nil {
		t.Fatal("repeat injection", err)
	}
	after, _ := os.Stat(a.antigravityConfigPath())
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged injection rewrote file")
	}
	managed, _, _ = antigravityReadConfig(a.antigravityConfigPath())
	managed["runtimeEdit"] = object{"enabled": true}
	if err := writeJSON(a.antigravityConfigPath(), managed); err != nil {
		t.Fatal(err)
	}
	if err := a.injectAntigravity(a.ctx); err != nil {
		t.Fatal(err)
	}
	managed, _, _ = antigravityReadConfig(a.antigravityConfigPath())
	if nested(managed, "runtimeEdit", "enabled") != true || nested(managed, "gateway", "enabled") != true {
		t.Fatal("managed profile edits or gateway were lost")
	}
	actual, _ := os.ReadFile(login)
	if !bytes.Equal(actual, credential) {
		t.Fatal("native login was changed")
	}
	if bytes.Equal(applied, personal) {
		t.Fatal("fixture did not exercise gateway injection")
	}
	if _, err := os.Stat(a.path("antigravity-config-state.json")); !os.IsNotExist(err) {
		t.Fatal("new managed profiles must not acquire ownership of the personal config")
	}
}

func TestAntigravityManagedConfigFailureDoesNotTouchPersonalProfile(t *testing.T) {
	a := antigravityTestApp(t, nil)
	path := a.antigravityConfigPath()
	personal := []byte(`{"userSettings":{"keep":true}}`)
	if err := writeAtomic(a.antigravityUserConfigPath(), personal); err != nil {
		t.Fatal(err)
	}
	broken := []byte("{\"userSettings\":")
	if err := writeAtomic(path, broken); err != nil {
		t.Fatal(err)
	}
	if a.injectAntigravity(a.ctx) == nil {
		t.Fatal("invalid JSON was accepted")
	}
	actual, _ := os.ReadFile(path)
	if !bytes.Equal(actual, broken) {
		t.Fatal("invalid JSON was rewritten")
	}
	actualPersonal, _ := os.ReadFile(a.antigravityUserConfigPath())
	if !bytes.Equal(actualPersonal, personal) {
		t.Fatal("managed config failure changed the personal profile")
	}
}

func TestAntigravityLegacyGlobalInjectionMigratesToManagedProfile(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "clean", true: "external-edit"}[conflict], func(t *testing.T) {
			a := antigravityTestApp(t, nil)
			original := []byte("{\n \"plugins\":{\"keep\":true},\"userSettings\":{\"id\":9007199254740993}\n}\n")
			injected := object{"gateway": object{"enabled": true, "url": "http://127.0.0.1:18925", "apiKey": "legacy-key", "wireProtocol": "genai"}, "models": object{"defaultModelId": "gemini-4-neon@medium", "list": []any{}}}
			live := object{"plugins": object{"keep": true}, "userSettings": object{"id": json.Number("9007199254740993")}, "gateway": injected["gateway"], "models": injected["models"]}
			legacyApplied, _ := json.MarshalIndent(live, "", "  ")
			legacyApplied = append(legacyApplied, '\n')
			if conflict {
				live["gateway"] = object{"enabled": true, "url": "https://user-chosen.test", "apiKey": "user-key"}
			}
			current, _ := json.MarshalIndent(live, "", "  ")
			current = append(current, '\n')
			if err := writeAtomic(a.antigravityUserConfigPath(), current); err != nil {
				t.Fatal(err)
			}
			journal := antigravityJournal{Version: 1, Original: original, Applied: legacyApplied, Injected: injected}
			if err := writeJSON(a.path("antigravity-config-state.json"), journal); err != nil {
				t.Fatal(err)
			}
			err := a.injectAntigravity(a.ctx)
			personal, _, readErr := antigravityReadConfig(a.antigravityUserConfigPath())
			if readErr != nil {
				t.Fatal(readErr)
			}
			if conflict {
				if err == nil || nested(personal, "gateway", "url") != "https://user-chosen.test" || personal["models"] != nil {
					t.Fatal("conflicting personal fields were overwritten or matching fields were not restored", err, personal)
				}
				if _, statErr := os.Stat(a.path("antigravity-config-state.json")); statErr != nil {
					t.Fatal("unresolved recovery evidence was discarded", statErr)
				}
				// Preserve evidence is the product assertion; remove only this
				// synthetic journal so the shared test cleanup does not retry it.
				if removeErr := removeOptional(a.path("antigravity-config-state.json")); removeErr != nil {
					t.Fatal(removeErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			personalBytes, _ := os.ReadFile(a.antigravityUserConfigPath())
			if !bytes.Equal(personalBytes, original) {
				t.Fatal("legacy personal profile did not recover exact bytes")
			}
			if _, statErr := os.Stat(a.path("antigravity-config-state.json")); !os.IsNotExist(statErr) {
				t.Fatal("resolved legacy journal remains", statErr)
			}
			managed, _, _ := antigravityReadConfig(a.antigravityConfigPath())
			if nested(managed, "gateway", "enabled") != true {
				t.Fatal("managed profile was not created")
			}
		})
	}
}

func TestAntigravityToolSearchImageAndSignatureRoundTrip(t *testing.T) {
	model := antigravityTestModel()
	route := antigravityModels([]object{model})[3]
	input := `{"systemInstruction":{"parts":[{"text":"Keep source links."}]},"contents":[
{"role":"user","parts":[{"text":"Find the docs and inspect the screenshot."}]},
{"role":"model","parts":[{"functionCall":{"id":"call-search","name":"search_web","args":{"query":"docs","large":9007199254740993}},"thoughtSignature":"c2lnbmF0dXJl"}]},
{"role":"user","parts":[{"functionResponse":{"name":"search_web","id":"call-search","response":{"results":[{"title":"Docs","url":"https://example.test/docs"}]},"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}}]}}]}],
"tools":[{"functionDeclarations":[{"name":"search_web","parameters":{"type":"OBJECT","properties":{"query":{"type":"STRING"}},"propertyOrdering":["query"]}}]}],
"generationConfig":{"maxOutputTokens":2048,"thinkingConfig":{"thinkingLevel":"LOW","thinkingBudget":1024}}}`
	body, err := readObject(strings.NewReader(input), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	original := jsonBytes(body)
	chat, err := antigravityChatRequest(t.Context(), body, route, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(jsonBytes(body), original) {
		t.Fatal("conversion mutated original history")
	}
	toolNames := takeAntigravityToolNames(chat)
	if chat["reasoning_effort"] != "xhigh" || number(chat["max_tokens"]) != 2048 {
		t.Fatal("selected effort/budget not respected", chat)
	}
	wire := string(jsonBytes(chat))
	for _, must := range []string{"9007199254740993", "https://example.test/docs", "c2lnbmF0dXJl", "data:image/png;base64,aW1hZ2U=", "search_web"} {
		if !strings.Contains(wire, must) {
			t.Fatal("round-trip data lost", must)
		}
	}
	if nested(obj(arr(chat["tools"])[0]), "function", "parameters", "type") != "object" {
		t.Fatal("GenAI schema not converted")
	}
	answer := object{"id": "resp", "choices": []any{object{"message": object{"content": "See the docs.", "reasoning_opaque": "opaque", "tool_calls": []any{object{"id": "call-2", "function": object{"name": "read_file", "arguments": `{"id":9007199254740993}`}, "extra_content": object{"google": object{"thought_signature": "c2lnMg=="}}}}}, "finish_reason": "tool_calls"}}, "usage": object{"prompt_tokens": 100, "completion_tokens": 20, "completion_tokens_details": object{"reasoning_tokens": 5}}}
	converted, err := antigravityChatResponse(answer, route, toolNames)
	if err != nil {
		t.Fatal(err)
	}
	result := string(jsonBytes(converted))
	if !strings.Contains(result, "9007199254740993") || !strings.Contains(result, "c2lnMg==") {
		t.Fatal(result)
	}
	if number(nested(converted, "usageMetadata", "candidatesTokenCount")) != 15 || number(nested(converted, "usageMetadata", "totalTokenCount")) != 120 {
		t.Fatal("reasoning usage double counted")
	}
}

func TestAntigravityInvalidDesktopToolNamesRoundTripThroughSafeAliases(t *testing.T) {
	route := antigravityModels([]object{antigravityTestModel()})[0]
	originalName := "$mcp(chrome_devtools/evaluate_script)"
	body := object{
		"contents": []any{object{"role": "user", "parts": []any{object{"text": "inspect"}}}},
		"tools": []any{
			object{"functionDeclarations": []any{
				object{"name": originalName, "description": "evaluate", "parameters": object{
					"type": "OBJECT", "properties": object{"script": object{"type": "STRING"}}, "required": []any{"script"},
				}},
			}},
		},
		"toolConfig": object{"functionCallingConfig": object{"mode": "ANY", "allowedFunctionNames": []any{originalName}}},
	}
	chat, err := antigravityChatRequest(t.Context(), body, route, true)
	if err != nil {
		t.Fatal(err)
	}
	names := takeAntigravityToolNames(chat)
	wire := str(nested(arr(chat["tools"])[0], "function", "name"))
	if !copilotToolName.MatchString(wire) || wire == originalName || len(wire) > 64 || names.original(wire) != originalName {
		t.Fatal("unsafe or irreversible tool alias", wire, names)
	}
	if nested(chat, "tool_choice", "function", "name") != wire {
		t.Fatal("forced tool choice did not use the safe alias", chat["tool_choice"])
	}
	answer := object{"id": "r", "choices": []any{object{"message": object{"tool_calls": []any{object{"id": "c", "function": object{"name": wire, "arguments": `{"script":"1+1"}`}}}}, "finish_reason": "tool_calls"}}}
	converted, err := antigravityChatResponse(answer, route, names)
	candidate := obj(arr(converted["candidates"])[0])
	part := obj(arr(nested(candidate, "content", "parts"))[0])
	if err != nil || nested(part, "functionCall", "name") != originalName {
		t.Fatal("non-streaming tool name was not restored", converted, err)
	}
	frame := object{"id": "r", "choices": []any{object{"index": 0, "delta": object{"tool_calls": []any{object{"index": 0, "id": "c", "function": object{"name": wire, "arguments": `{}`}}}}, "finish_reason": "tool_calls"}}}
	var output bytes.Buffer
	if err = antigravityChatStream(strings.NewReader("data: "+string(jsonBytes(frame))+"\n\ndata: [DONE]\n\n"), &output, route, names); err != nil || !strings.Contains(output.String(), originalName) || strings.Contains(output.String(), wire) {
		t.Fatal("streamed tool name was not restored", output.String(), err)
	}
}

func TestAntigravityDesktopToolSetRemovesDialectMetadataWithoutRenamingProperties(t *testing.T) {
	route := antigravityModels([]object{antigravityTestModel()})[0]
	declarations := []any{}
	for i := 0; i < 18; i++ {
		name := fmt.Sprintf("desktop_tool_%d", i)
		if i == 17 {
			name = "$mcp(chrome_devtools/evaluate_script)"
		}
		declarations = append(declarations, object{"name": name, "parameters": object{
			"$schema": "https://json-schema.org/draft/2020-12/schema", "$id": "fixture", "type": "OBJECT",
			"properties": object{"$schema": object{"type": "STRING"}, "value": object{"type": "INTEGER", "minimum": 0}},
			"required":   []any{"value"}, "additionalProperties": false,
		}})
	}
	body := object{"contents": []any{object{"role": "user", "parts": []any{object{"text": "test"}}}}, "tools": []any{object{"functionDeclarations": declarations}}}
	chat, err := antigravityChatRequest(t.Context(), body, route, true)
	if err != nil {
		t.Fatal(err)
	}
	names := takeAntigravityToolNames(chat)
	if len(arr(chat["tools"])) != 18 || len(names.changed()) != 1 || chat[antigravityToolNamesField] != nil {
		t.Fatal("Desktop tool set normalization lost declarations or leaked its mapping")
	}
	for _, tool := range arr(chat["tools"]) {
		parameters := obj(nested(tool, "function", "parameters"))
		if parameters["$schema"] != nil || parameters["$id"] != nil || parameters["type"] != "object" {
			t.Fatal("schema dialect metadata reached Copilot", parameters)
		}
		if nested(parameters, "properties", "$schema", "type") != "string" {
			t.Fatal("a user property named $schema was removed", parameters)
		}
		if !copilotToolName.MatchString(str(nested(tool, "function", "name"))) {
			t.Fatal("unsafe tool name reached Copilot", nested(tool, "function", "name"))
		}
	}
}

func TestAntigravitySchemaKeepsLiteralArguments(t *testing.T) {
	literal := object{"type": "MyCaseSensitiveValue", "$id": "literal", "properties": object{"$schema": "data"}}
	schema := object{
		"type": "OBJECT", "properties": object{"$id": object{"type": "STRING"}},
		"enum": []any{literal}, "const": literal, "default": literal, "examples": []any{literal},
		"anyOf": []any{object{"type": "OBJECT", "$comment": "annotation", "properties": object{"type": object{"type": "INTEGER"}}}},
	}
	result := obj(antigravitySchema(schema))
	for _, k := range []string{"enum", "const", "default", "examples"} {
		if !bytes.Equal(jsonBytes(result[k]), jsonBytes(schema[k])) {
			t.Errorf("%s literal was rewritten: %s", k, jsonBytes(result[k]))
		}
	}
	nestedSchema := obj(arr(result["anyOf"])[0])
	if nested(result, "properties", "$id", "type") != "string" || nestedSchema["$comment"] != nil || nested(nestedSchema, "properties", "type", "type") != "integer" {
		t.Fatal("schema-valued keywords were not normalized", result)
	}
}

func TestAntigravityStreamingToolsAndInterruptedStreams(t *testing.T) {
	route := antigravityModels([]object{antigravityTestModel()})[0]
	frames := []object{
		{"id": "resp", "choices": []any{object{"index": 0, "delta": object{"reasoning_content": "思考", "content": "Hello ", "tool_calls": []any{object{"index": 0, "id": "c1", "function": object{"name": "search_web", "arguments": `{"query":"`}}}}}}},
		{"choices": []any{object{"index": 0, "delta": object{"content": "世界", "tool_calls": []any{object{"index": 0, "function": object{"arguments": `文档","id":9007199254740993}`}, "extra_content": object{"google": object{"thought_signature": "c2ln"}}}}}, "finish_reason": "tool_calls"}}},
		{"choices": []any{}, "usage": object{"prompt_tokens": 9, "completion_tokens": 4}},
	}
	var upstream strings.Builder
	for _, frame := range frames {
		upstream.WriteString("data: " + string(jsonBytes(frame)) + "\n\n")
	}
	upstream.WriteString("data: [DONE]\n\n")
	var out bytes.Buffer
	if err := antigravityChatStream(strings.NewReader(upstream.String()), &out, route, antigravityToolNames{}); err != nil {
		t.Fatal(err)
	}
	for _, must := range []string{"思考", "世界", "9007199254740993", "c2ln", "STOP", "usageMetadata"} {
		if !strings.Contains(out.String(), must) {
			t.Fatal("stream lost data", must)
		}
	}
	if strings.Count(out.String(), `"functionCall"`) != 1 {
		t.Fatal("tool call emitted more than once")
	}
	out.Reset()
	if err := antigravityChatStream(strings.NewReader("data: "+string(jsonBytes(frames[0]))+"\n\n"), &out, route, antigravityToolNames{}); err == nil || strings.Contains(out.String(), `"finishReason":"STOP"`) {
		t.Fatal("incomplete stream reported success")
	}
	out.Reset()
	if err := antigravityChatStream(strings.NewReader("data: {broken\n\n"+upstream.String()), &out, route, antigravityToolNames{}); err == nil || strings.Contains(out.String(), `"finishReason":"STOP"`) {
		t.Fatal("malformed stream silently lost content")
	}
}

func TestAntigravityGatewayCredentialBoundaryAndRetry(t *testing.T) {
	var calls atomic.Int32
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.github.com" {
			return response(200, object{"token": "synthetic-refreshed", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		}
		if r.URL.Path != "/chat/completions" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Goog-Api-Key") != "" {
			t.Error("native credentials or wrong endpoint forwarded")
		}
		b, _ := readObject(r.Body, 1<<20)
		if b["model"] != "gemini-4-neon" || b["reasoning_effort"] != "high" {
			t.Error(b)
		}
		if calls.Add(1) == 1 {
			return response(401, object{"error": object{"message": "unauthorized"}}), nil
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-refreshed" {
			t.Error("wrong upstream credentials")
		}
		return response(200, object{"id": "r", "choices": []any{object{"message": object{"content": "ok"}, "finish_reason": "stop"}}}), nil
	})
	body := object{"contents": []any{object{"role": "user", "parts": []any{object{"text": "hello"}}}}}
	w := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon@high:generateContent", body)
	if w.Code != 200 || calls.Load() != 2 || !strings.Contains(w.Body.String(), "ok") {
		t.Fatal(w.Code, w.Body.String(), calls.Load())
	}
	bad := httptest.NewRequest("GET", "/v1beta/models", nil)
	bad.Header.Set("Authorization", "Bearer native-google-token")
	rec := httptest.NewRecorder()
	a.antigravityGateway(rec, bad)
	if rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	w = antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon@max:generateContent", body)
	if w.Code != 404 || calls.Load() != 2 {
		t.Fatal("unsupported effort reached upstream")
	}
}

func TestAntigravityEpochCancelsOnlyItsRequests(t *testing.T) {
	entered := make(chan struct{})
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	other, cancel, stale := a.bindSession(context.Background(), "claude")
	defer cancel()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon@low:generateContent", object{"contents": []any{object{"role": "user", "parts": []any{object{"text": "test"}}}}})
	}()
	<-entered
	a.mu.Lock()
	a.resetServiceLocked("antigravity")
	a.resetServiceLocked("antigravity")
	a.mu.Unlock()
	select {
	case result := <-done:
		if result.Code != 401 {
			t.Fatal(result.Code, result.Body.String())
		}
	case <-time.After(time.Second):
		t.Fatal("old Antigravity request not cancelled")
	}
	if stale() || other.Err() != nil {
		t.Fatal("Antigravity toggle cancelled Claude")
	}
}

func TestAntigravityOldSessionsStayOptIn(t *testing.T) {
	a := testApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("no network") })
	if err := writeJSON(a.path("session.json"), object{"github_token": "synthetic", "codexEnabled": false, "claudeEnabled": false, "grokEnabled": false}); err != nil {
		t.Fatal(err)
	}
	s, err := a.readStartupSession()
	if err != nil || s.Antigravity {
		t.Fatal("upgrade enabled a new bridge", s, err)
	}
	if _, err := os.Stat(a.antigravityConfigPath()); !os.IsNotExist(err) {
		t.Fatal("upgrade touched Antigravity")
	}
}

func TestCopilotGatewayErrorPreservesActionableShapes(t *testing.T) {
	for _, tc := range []struct {
		body object
		want []string
	}{
		{object{"error": object{"message": "unsupported value", "code": "unsupported_value", "param": "tools[4].function.parameters"}}, []string{"unsupported value", "unsupported_value", "tools[4].function.parameters"}},
		{object{"message": "top-level failure", "code": "bad_request"}, []string{"top-level failure", "bad_request"}},
		{object{"error": "plain error"}, []string{"plain error"}},
	} {
		got := copilotGatewayError(jsonBytes(tc.body), 400)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Fatalf("%q missing %q", got, want)
			}
		}
	}
	for _, tc := range []struct{ body, want string }{
		{"Bad Request\n", "Bad Request"},
		{`[{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"bad declaration"}}]`, "bad declaration (code INVALID_ARGUMENT)"},
		{"event: error\ndata: {\"error\":{\"message\":\"invalid input\"}}\n\n", "invalid input"},
		{"<html>private proxy dump</html>", "Copilot returned HTTP 400"},
		{"", "Copilot returned HTTP 400"},
	} {
		if got := copilotGatewayError([]byte(tc.body), 400); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
	summary := antigravityRequestSummary(object{"reasoning_effort": "xhigh", "stream": true, "messages": []any{object{"content": "private prompt"}}, "tools": []any{object{"type": "function", "function": object{"name": "private_tool", "description": "private description", "parameters": object{"type": "object", "properties": object{"secretField": object{"type": "string"}}, "required": []any{"secretField"}}}}}, "max_tokens": 2048}, 4096)
	for _, want := range []string{"effort=xhigh", "messages=1", "tools=1", "maxTokens=2048", "schemaKeywords=properties,required,type"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary %q missing %q", summary, want)
		}
	}
	for _, secret := range []string{"private prompt", "private_tool", "private description", "secretField"} {
		if strings.Contains(summary, secret) {
			t.Fatalf("request summary leaked %q", secret)
		}
	}
	context := copilotGatewayErrorContext(jsonBytes(object{"error": object{"message": "private prompt", "code": "unsupported_value", "param": "tools[4]"}}))
	if context != "code=unsupported_value param=tools[4]" || strings.Contains(context, "private") {
		t.Fatal("safe error context leaked a message", context)
	}
	if got := copilotGatewayErrorContext(jsonBytes(object{"error": object{"type": "bad\ninjected log", "param": "tools[2].function.parameters.properties.privateField"}})); got != "shape=unclassified" {
		t.Fatal("untrusted error metadata reached log", got)
	}
}

func TestAntigravityTogglePersistenceFailureRollsBackConfiguration(t *testing.T) {
	for _, wasEnabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "enable", true: "disable"}[wasEnabled], func(t *testing.T) {
			a := antigravityTestApp(t, nil)
			personal := []byte(`{"userSettings":{"keep":true}}`)
			if err := writeAtomic(a.antigravityUserConfigPath(), personal); err != nil {
				t.Fatal(err)
			}
			if wasEnabled {
				if err := a.injectAntigravity(a.ctx); err != nil {
					t.Fatal(err)
				}
			}
			a.state.Antigravity = wasEnabled
			// A directory at the session filename makes persistence fail without
			// changing permissions on any real account or configuration directory.
			if err := os.MkdirAll(a.path("session.json"), 0700); err != nil {
				t.Fatal(err)
			}
			result := controlCall(a, "/api/toggle-antigravity", object{})
			if result.Code != 400 || a.snapshot().Antigravity != wasEnabled {
				t.Fatal(result.Code, result.Body.String(), a.snapshot().Antigravity)
			}
			live, _, err := antigravityReadConfig(a.antigravityConfigPath())
			if err != nil {
				t.Fatal(err)
			}
			if nested(live, "gateway", "enabled") != true {
				t.Fatal("failed state persistence corrupted the managed profile")
			}
			actualPersonal, _ := os.ReadFile(a.antigravityUserConfigPath())
			if !bytes.Equal(actualPersonal, personal) {
				t.Fatal("toggle rollback changed the personal profile")
			}
		})
	}
}

func TestAntigravityPermissionRefreshFailureDoesNotUseStaleCatalog(t *testing.T) {
	var upstream atomic.Int32
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			return response(503, object{"error": "temporary"}), nil
		}
		upstream.Add(1)
		return nil, errors.New("unexpected inference")
	})
	a.rawAt = time.Now().Add(-2 * time.Minute)
	w := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon@high:generateContent", object{"contents": []any{object{"role": "user", "parts": []any{object{"text": "test"}}}}})
	if w.Code != 503 || upstream.Load() != 0 {
		t.Fatal("stale model permission used", w.Code, w.Body.String())
	}
}

func TestStandaloneGrokCannotRestoreAntigravityOrDeleteDesktopSession(t *testing.T) {
	owner := antigravityTestApp(t, nil)
	if err := owner.injectAntigravity(owner.ctx); err != nil {
		t.Fatal(err)
	}
	if err := owner.saveSession(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(owner.antigravityConfigPath())
	sessionBefore, _ := os.ReadFile(owner.path("session.json"))
	probe, err := New(Options{Home: owner.options.Home, CodexHome: owner.options.CodexHome})
	if err != nil {
		t.Fatal(err)
	}
	if err = probe.Stop(); err != nil {
		t.Fatal(err)
	}
	untouched, _ := os.ReadFile(owner.antigravityConfigPath())
	if !bytes.Equal(untouched, before) {
		t.Fatal("an unstarted app restored another instance's configuration")
	}
	worker, err := New(Options{Home: owner.options.Home, CodexHome: owner.options.CodexHome})
	if err != nil {
		t.Fatal(err)
	}
	if err = worker.LoadGrokSession(); err != nil {
		t.Fatal(err)
	}
	if worker.snapshot().Antigravity {
		t.Fatal("standalone inherited Antigravity configuration ownership")
	}
	if worker.disconnect() == nil {
		t.Fatal("standalone could disconnect the desktop account")
	}
	if err = worker.Stop(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(owner.antigravityConfigPath())
	sessionAfter, _ := os.ReadFile(owner.path("session.json"))
	if !bytes.Equal(before, after) || !bytes.Equal(sessionBefore, sessionAfter) {
		t.Fatal("standalone changed desktop-owned files")
	}
}
