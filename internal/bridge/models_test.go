package bridge

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func compatibleModel(id string) object {
	return object{"id": id, "vendor": "OpenAI", "supported_endpoints": []any{"/responses"}, "capabilities": object{"type": "chat", "supports": object{"streaming": true, "tool_calls": true, "reasoning_effort": []any{"low", "max"}}}}
}
func BenchmarkModelStatus(b *testing.B) {
	for _, count := range []int{10, 50} {
		b.Run(fmt.Sprintf("%d-models", count), func(b *testing.B) {
			m := newModelRegistry(nil)
			for i := 0; i < count; i++ {
				id := fmt.Sprintf("gpt-%d", i+1)
				model := compatibleModel(id)
				model["description"] = strings.Repeat("Model metadata. ", 20)
				m.latest[id] = modelEntry{Model: model}
				m.records[id] = &modelRecord{ID: id, State: "verified"}
			}
			if m.status()["verified"] != count {
				b.Fatal("model status benchmark did not count the fixture models")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.status()
			}
		})
	}
}

func successfulProbe() *http.Response {
	r := response(200, nil)
	r.Header.Set("Content-Type", "text/event-stream")
	r.Body = io.NopCloser(strings.NewReader(`data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","name":"kobashi_capability_check","arguments":"{\"value\":\"OK\"}"}]}}` + "\n\n"))
	return r
}
func TestProbeRequiresCompletedStreamingToolCall(t *testing.T) {
	for _, kind := range []string{"json", "missing-tool", "unfinished", "success"} {
		t.Run(kind, func(t *testing.T) {
			a := testApp(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "api.github.com" {
					return response(200, object{"token": "bearer", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
				}
				result := successfulProbe()
				switch kind {
				case "json":
					result = response(200, object{"output": []any{}})
				case "missing-tool":
					result.Body = io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]}}\n\n"))
				case "unfinished":
					result.Body = io.NopCloser(strings.NewReader("data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"function_call\",\"name\":\"kobashi_capability_check\",\"arguments\":\"{\\\"value\\\":\\\"OK\\\"}\"}}\n\n"))
				}
				return result, nil
			})
			a.state.Token = "account"
			result := a.probe(context.Background(), modelEntry{Model: compatibleModel("gpt-test")})
			if (result.State == "verified") != (kind == "success") {
				t.Fatal(kind, result)
			}
			if kind == "unfinished" && result.State != "transient" {
				t.Fatal("interrupted streams must retain verified snapshots")
			}
		})
	}
}

func TestStrictCatalogRefreshRetriesOnlyTransientResponses(t *testing.T) {
	t.Run("transient-503-recovers", func(t *testing.T) {
		var calls atomic.Int32
		a := testApp(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/models" {
				t.Fatalf("unexpected request: %s", r.URL)
			}
			if calls.Add(1) < 3 {
				return response(http.StatusServiceUnavailable, object{"error": "temporarily unavailable"}), nil
			}
			return response(http.StatusOK, object{"data": []any{compatibleModel("gpt-6-astra")}}), nil
		})
		a.state.Token, a.bearer = "account", "bearer"
		a.expiry = float64(time.Now().Add(time.Hour).Unix())
		models, err := a.discoverStrict(t.Context(), false)
		if err != nil || len(models) != 1 || calls.Load() != 3 || a.rawAt.IsZero() {
			t.Fatalf("transient catalog refresh did not recover: models=%#v calls=%d err=%v", models, calls.Load(), err)
		}
	})

	t.Run("permission-denial-is-not-retried", func(t *testing.T) {
		var calls atomic.Int32
		a := testApp(t, func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return response(http.StatusForbidden, object{"error": "denied"}), nil
		})
		a.state.Token, a.bearer = "account", "bearer"
		a.expiry = float64(time.Now().Add(time.Hour).Unix())
		if models, err := a.discoverStrict(t.Context(), false); err == nil || models != nil || calls.Load() != 1 {
			t.Fatalf("permission denial was retried or authorized: models=%#v calls=%d err=%v", models, calls.Load(), err)
		}
	})

	t.Run("persistent-failure-is-shared-with-waiters", func(t *testing.T) {
		var calls atomic.Int32
		var recover atomic.Bool
		a := testApp(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/models" {
				t.Fatalf("unexpected request: %s", r.URL)
			}
			calls.Add(1)
			if recover.Load() {
				return response(http.StatusOK, object{"data": []any{compatibleModel("gpt-6-astra")}}), nil
			}
			return response(http.StatusServiceUnavailable, object{"error": "still unavailable"}), nil
		})
		a.state.Token, a.bearer = "account", "bearer"
		a.expiry = float64(time.Now().Add(time.Hour).Unix())

		const waiters = 8
		results := make(chan error, waiters)
		for range waiters {
			go func() {
				_, err := a.discoverStrict(t.Context(), false)
				results <- err
			}()
		}
		for range waiters {
			if err := <-results; err == nil || !strings.Contains(err.Error(), "after 3 attempt") {
				t.Fatalf("waiter did not receive the shared strict failure: %v", err)
			}
		}
		if calls.Load() != 3 {
			t.Fatalf("concurrent strict waiters amplified one outage into %d requests", calls.Load())
		}
		if _, err := a.discoverStrict(t.Context(), false); err == nil || calls.Load() != 3 {
			t.Fatalf("immediate client retry did not reuse the strict failure: calls=%d err=%v", calls.Load(), err)
		}

		recover.Store(true)
		a.models.catalogFailureAt = time.Now().Add(-strictCatalogFailureCooldown)
		models, err := a.discoverStrict(t.Context(), false)
		if err != nil || len(models) != 1 || calls.Load() != 4 || a.models.catalogFailure != nil {
			t.Fatalf("successful refresh did not clear the shared failure: models=%#v calls=%d err=%v failure=%v", models, calls.Load(), err, a.models.catalogFailure)
		}
	})

	t.Run("oversized-directory-is-not-retried", func(t *testing.T) {
		var calls atomic.Int32
		a := testApp(t, func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", (4<<20)+1)))}, nil
		})
		a.state.Token, a.bearer = "account", "bearer"
		a.expiry = float64(time.Now().Add(time.Hour).Unix())
		if models, err := a.discoverStrict(t.Context(), false); err == nil || models != nil || calls.Load() != 1 || !strings.Contains(err.Error(), "exceeds limit") {
			t.Fatalf("oversized directory was retried or accepted: models=%#v calls=%d err=%v", models, calls.Load(), err)
		}
	})
}

func completedProbe(items ...any) *http.Response {
	result := successfulProbe()
	result.Body = io.NopCloser(strings.NewReader("data: " + string(jsonBytes(object{"type": "response.completed",
		"response": object{"status": "completed", "output": items}})) + "\n\n"))
	return result
}
func TestModelRoundsLimitConcurrencyAndDiscardLateAccounts(t *testing.T) {
	var active, max, requests atomic.Int32
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			return response(200, object{"data": []any{compatibleModel("gpt-1"), compatibleModel("gpt-2"), compatibleModel("gpt-3"), compatibleModel("gpt-4")}}), nil
		}
		count := active.Add(1)
		requests.Add(1)
		for old := max.Load(); count > old && !max.CompareAndSwap(old, count); old = max.Load() {
		}
		defer active.Add(-1)
		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return successfulProbe(), nil
	})
	a.state.Token = "account-a"
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.options.NativeCatalog = func(context.Context, string) ([]object, error) { return nil, nil }
	a.models.setAccount("account-a")
	if err := a.models.beginRound(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("workers did not start")
		}
	}
	if max.Load() != 2 || a.models.status()["queued"] != 2 {
		t.Fatal(max.Load(), a.models.status())
	}
	if err := a.models.ensureSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatal("duplicate startup round")
	}
	a.models.setAccount("account-b")
	close(release)
	a.models.wg.Wait()
	if len(a.models.visible()) != 0 || max.Load() != 2 {
		t.Fatal("late account results were published")
	}
}
func TestModelMetadataAndAccountCache(t *testing.T) {
	a := testApp(t, nil)
	model := compatibleModel("gpt-6-sol-2029-01-01")
	if modelLess(str(model["id"]), "gpt-6.1-sol") {
		t.Fatal("variant date treated as a model version")
	}
	model["vendor"] = "NotOpenAI"
	if len(selectModels([]object{model})) != 0 {
		t.Fatal("unrelated vendor accepted")
	}
	model["vendor"] = "OpenAI"
	model["kobashi_verified"] = object{"native": nil, "constraints": object{"text.verbosity": nil, "reasoning.summary": []any{"concise"}}}
	catalog := buildCatalog(nil, []object{model})
	record := obj(arr(catalog["models"])[0])
	if record["support_verbosity"] != false || record["default_reasoning_summary"] != "concise" {
		t.Fatal("JSON constraints ignored", record)
	}
	a.models.setAccount("a")
	a.models.mu.Lock()
	a.models.latest["gpt-6-sol"] = modelEntry{Model: compatibleModel("gpt-6-sol"), Signature: "fingerprint"}
	a.models.records["gpt-6-sol"] = &modelRecord{ID: "gpt-6-sol", Signature: "fingerprint", State: "verified", Constraints: constraints{}, CheckedAt: time.Now().UnixMilli()}
	a.models.persistLocked()
	a.models.mu.Unlock()
	reloaded, err := New(a.options)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Stop()
	reloaded.models.setAccount("a")
	if len(reloaded.models.visible()) != 1 {
		t.Fatal("verified cache not restored")
	}
	reloaded.models.setAccount("b")
	if len(reloaded.models.visible()) != 0 {
		t.Fatal("cache crossed accounts")
	}
}
func TestCodexAuthRetryIsSharedAcrossCompatibilityAttempts(t *testing.T) {
	calls, refreshes := 0, 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.github.com" {
			refreshes++
			return response(200, object{"token": "fresh", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		}
		calls++
		if calls == 2 {
			return response(400, object{"error": object{"param": "text.verbosity", "message": "Unknown parameter: 'text.verbosity'."}}), nil
		}
		return response(401, object{"error": object{"message": "Expired token"}}), nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "expired"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	w := httptest.NewRecorder()
	a.codex(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-test","input":"unchanged","text":{"verbosity":"low"}}`)))
	if calls != 3 || refreshes != 1 || w.Code != 401 {
		t.Fatal(calls, refreshes, w.Code)
	}
}
