package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fastPair(id string) []object {
	base := compatibleModel(id)
	obj(base["capabilities"])["limits"] = object{"max_context_window_tokens": 1048576, "max_prompt_tokens": 1000000, "max_output_tokens": 32768}
	obj(nested(base, "capabilities", "supports"))["vision"] = true
	obj(nested(base, "capabilities", "supports"))["parallel_tool_calls"] = true
	obj(nested(base, "capabilities", "supports"))["structured_outputs"] = true
	base["kobashi_verified"] = object{}
	fast := clone(base)
	fast["id"] = id + "-fast"
	fast["vendor"] = "Experimental"
	fast["name"] = "Internal only Fast"
	return []object{base, fast}
}
func setVerifiedModels(a *App, models []object) {
	a.models.setAccount(a.snapshot().Token)
	a.models.mu.Lock()
	defer a.models.mu.Unlock()
	for _, model := range models {
		id := str(model["id"])
		a.models.latest[id] = modelEntry{Model: clone(model), Signature: "verified-" + id}
		a.models.records[id] = &modelRecord{ID: id, Signature: "verified-" + id, State: "verified", Constraints: constraints{}, VerifiedModel: clone(model), CheckedAt: time.Now().UnixMilli()}
	}
	a.models.sessionStarted = true
	a.models.persistLocked()
}
func TestFastCandidatesAreAccountScopedExactSiblings(t *testing.T) {
	pair := fastPair("gpt-6-astra")
	extra := compatibleModel("gpt-secret")
	extra["name"] = "Internal only"
	unrelated := compatibleModel("gpt-6-astra-fast-fast")
	unrelated["vendor"] = "Experimental"
	all := append(append([]object{}, pair...), extra, unrelated)
	if got := selectModels(all); len(got) != 2 {
		t.Fatal("overbroad experimental exception", got)
	}
	if got := selectModels(pair[1:]); len(got) != 0 {
		t.Fatal("orphan experimental Fast accepted")
	}
	for _, field := range []string{"policy", "endpoint", "picker", "streaming", "tools"} {
		bad := clone(pair[1])
		switch field {
		case "policy":
			bad["policy"] = object{"state": "disabled"}
		case "endpoint":
			bad["supported_endpoints"] = []any{"/chat/completions"}
		case "picker":
			bad["model_picker_enabled"] = false
		case "streaming":
			obj(nested(bad, "capabilities", "supports"))["streaming"] = false
		case "tools":
			obj(nested(bad, "capabilities", "supports"))["tool_calls"] = false
		}
		if got := findFastModel(str(pair[0]["id"]), []object{pair[0], bad}); got != nil {
			t.Fatal("ineligible Fast chosen", field)
		}
	}
}
func TestFastSwitchPreservesAllBaseCapabilities(t *testing.T) {
	for _, field := range []string{"effort", "max_context_window_tokens", "max_prompt_tokens", "max_output_tokens", "vision", "parallel_tool_calls", "structured_outputs"} {
		pair := fastPair("o3")
		switch field {
		case "effort":
			obj(nested(pair[1], "capabilities", "supports"))["reasoning_effort"] = []any{"low"}
		case "vision", "parallel_tool_calls", "structured_outputs":
			obj(nested(pair[1], "capabilities", "supports"))[field] = false
		default:
			obj(nested(pair[1], "capabilities", "limits"))[field] = 1
		}
		if findFastModel("o3", pair) != nil {
			t.Fatal("Fast loses base capability", field)
		}
		if findFastModel("o3-fast", pair) == nil {
			t.Fatal("explicit endpoint must use its own capacity", field)
		}
	}
}
func TestServiceTierResolutionPreservesPayloadAndIdentity(t *testing.T) {
	for _, id := range []string{"gpt-6-astra", "gpt-5.6-sol", "o3"} {
		pair := fastPair(id)
		for _, tier := range []any{nil, "default", "auto", "fast", "priority", "flex", false, object{"bad": true}} {
			body := object{"model": id, "service_tier": tier, "input": []any{object{"role": "user", "content": "keep"}}, "tools": []any{object{"name": "read"}}, "max_output_tokens": 1234, "reasoning": object{"effort": "max"}, "future_field": object{"value": json.Number("9007199254740993")}}
			before := jsonBytes(body)
			got, alias, failure := resolveServiceTier(body, pair)
			expectedFailure := tier != nil && tier != "default" && tier != "auto" && tier != "fast" && tier != "priority"
			if expectedFailure {
				if failure == nil {
					t.Fatal("invalid tier accepted", tier)
				}
				continue
			}
			if failure != nil {
				t.Fatal(failure)
			}
			want := clone(body)
			delete(want, "service_tier")
			if tier == "priority" || tier == "fast" {
				want["model"] = id + "-fast"
				if alias != (modelAlias{id + "-fast", id}) {
					t.Fatal(alias)
				}
			}
			if !bytes.Equal(jsonBytes(got), jsonBytes(want)) || !bytes.Equal(jsonBytes(body), before) {
				t.Fatal("payload mutated", got, want)
			}
		}
		if _, _, failure := resolveServiceTier(object{"model": id, "service_tier": "priority"}, pair[:1]); failure == nil {
			t.Fatal("unavailable Fast silently downgraded")
		}
		unverified := clone(pair[1])
		delete(unverified, "kobashi_verified")
		if _, _, failure := resolveServiceTier(object{"model": id, "service_tier": "priority"}, []object{pair[0], unverified}); failure == nil {
			t.Fatal("unverified Fast routed")
		}
		got, alias, failure := resolveServiceTier(object{"model": id + "-fast", "input": "direct"}, pair)
		if failure != nil || got["model"] != id+"-fast" || alias != (modelAlias{id, id + "-fast"}) {
			t.Fatal("direct Fast identity", got, alias, failure)
		}
	}
}
func TestCatalogHidesFastAndNeverInheritsUnverifiedSpeed(t *testing.T) {
	pair := fastPair("gpt-6-astra")
	native := fallbackModel("gpt-6-astra", "Native Astra", 1)
	native["supported_reasoning_levels"] = []any{object{"effort": "low"}, object{"effort": "ultra"}}
	native["multi_agent_reasoning_effort"] = "max"
	native["additional_speed_tiers"] = []any{"fast"}
	native["service_tiers"] = []any{object{"id": "priority"}}
	native["default_service_tier"] = "priority"
	for _, withFast := range []bool{true, false} {
		models := pair
		if !withFast {
			models = pair[:1]
		}
		catalog := buildCatalog([]object{native}, models)
		records := arr(catalog["models"])
		if len(records) != 1 {
			t.Fatal("Fast exposed in picker", catalog)
		}
		record := obj(records[0])
		if record["slug"] != "gpt-6-astra" || (len(arr(record["service_tiers"])) == 1) != withFast || (len(arr(record["additional_speed_tiers"])) == 1) != withFast {
			t.Fatal("speed controls disagree", record)
		}
		if _, ok := record["default_service_tier"]; ok {
			t.Fatal("inherited speed default")
		}
		if !nativeHasUltra(record) || record["context_window"] != 1000000 || record["auto_compact_token_limit"] != 900000 {
			t.Fatal("native capability regression", record)
		}
	}
	noExact := clone(pair[0])
	noExact["kobashi_verified"] = object{"native": nil}
	record := obj(arr(buildCatalog([]object{native}, []object{noExact})["models"])[0])
	if nativeHasUltra(record) {
		t.Fatal("borrowed native Ultra")
	}
}
func TestProbeUsesBaseUltraEffortOnFastWithoutAdvertisingUltra(t *testing.T) {
	pair := fastPair("gpt-6-astra")
	native := fallbackModel("gpt-6-astra", "Astra", 1)
	native["supported_reasoning_levels"] = []any{object{"effort": "ultra"}}
	entry := modelEntry{Model: pair[1], Native: nil, ProbeNative: native}
	body := probeRequest(entry)
	if nested(body, "reasoning", "effort") != "max" {
		t.Fatal("Fast did not validate underlying Ultra effort", body)
	}
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) { calls++; return successfulProbe(), nil })
	a.state.Token, a.bearer = "account", "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	result := a.probe(context.Background(), entry)
	if result.State != "verified" || result.CheckedEffort != "max" || calls != 1 {
		t.Fatal("probe added unrequested agent round trips", result, calls)
	}
}
func TestImageToolInstructionsPreserveNativeShape(t *testing.T) {
	for _, text := range []string{"", "native", "native\n", "native\n\n", "native  "} {
		for _, template := range []bool{false, true} {
			record := object{"base_instructions": text}
			if template {
				record = object{"model_messages": object{"instructions_template": text, "other": "keep"}}
			}
			addImageToolInstructions(record)
			first := jsonBytes(record)
			addImageToolInstructions(record)
			if !bytes.Equal(jsonBytes(record), first) {
				t.Fatal("instructions duplicated")
			}
			if template {
				if _, exists := record["base_instructions"]; exists {
					t.Fatal("competing instruction shape")
				}
				if nested(record, "model_messages", "other") != "keep" {
					t.Fatal("metadata lost")
				}
			}
		}
	}
}
func TestFastHTTPRoutingAndFailureIsolation(t *testing.T) {
	pair := fastPair("gpt-6-astra")
	calls := 0
	fail := false
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.githubcopilot.com" || r.URL.Path != "/v1/responses" {
			t.Fatal("unexpected discovery or auth", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer copilot" {
			t.Fatal("client credentials forwarded")
		}
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if _, exists := body["service_tier"]; exists {
			t.Fatal("service tier leaked")
		}
		if body["model"] != "gpt-6-astra-fast" || nested(body, "reasoning", "effort") != "max" {
			t.Fatal("wrong Fast route", body)
		}
		if fail {
			return response(403, object{"error": object{"code": "model_access_denied", "message": "permission revoked"}}), nil
		}
		result := response(200, nil)
		result.Header.Set("Content-Type", "text/event-stream")
		result.Header.Set("OpenAI-Model", "gpt-6-astra-fast")
		result.Body = io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"model\":\"gpt-6-astra-fast\",\"headers\":{\"OpenAI-Model\":\"gpt-6-astra-fast\"},\"output\":[]}}\n\n"))
		return result, nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "copilot"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	setVerifiedModels(a, pair)
	invoke := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-6-astra","service_tier":"priority","input":"unchanged","reasoning":{"effort":"max"},"stream":true}`))
		r.Header.Set("Authorization", "Bearer synthetic-chatgpt")
		a.codex(w, r)
		return w
	}
	w := invoke()
	if w.Code != 200 || w.Header().Get("OpenAI-Model") != "gpt-6-astra" || strings.Contains(w.Body.String(), "gpt-6-astra-fast") {
		t.Fatal("model alias not restored", w.Header(), w.Body.String())
	}
	list := httptest.NewRecorder()
	a.codex(list, httptest.NewRequest("GET", "/v1/models?x=1", nil))
	if list.Code != 200 || strings.Contains(list.Body.String(), "-fast") || calls != 1 {
		t.Fatal("endpoint exposed or list re-probed", list.Body.String(), calls)
	}
	fail = true
	w = invoke()
	if w.Code != 403 || calls != 2 {
		t.Fatal("access failure retried", w.Code, calls)
	}
	if a.models.records["gpt-6-astra"].State != "verified" || a.models.records["gpt-6-astra-fast"].State != "unavailable" {
		t.Fatal("Fast revoked Standard")
	}
	w = invoke()
	if w.Code != 400 || calls != 2 {
		t.Fatal("unavailable Fast sent upstream", w.Code, calls)
	}
}
func TestFastCacheSurvivesRestartWithoutCrossAccountLeak(t *testing.T) {
	a := testApp(t, nil)
	a.state.Token = "account"
	setVerifiedModels(a, fastPair("gpt-6-astra"))
	b, err := New(a.options)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	b.models.setAccount("account")
	if len(b.models.visible()) != 2 || findFastModel("gpt-6-astra", b.models.visible()) == nil {
		t.Fatal("paired experimental model lost in cache")
	}
	b.models.setAccount("another-account")
	if len(b.models.visible()) != 0 {
		t.Fatal("model permission crossed accounts")
	}
}
