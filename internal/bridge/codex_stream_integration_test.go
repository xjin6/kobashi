package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSSEAliasesOnlyKnownModelAndKeepsOutputIdentities(t *testing.T) {
	source := []object{
		{"type": "response.created", "response": object{"id": "r1", "model": "gpt-x-fast", "headers": object{"openai-model": "gpt-x-fast"}}},
		{"type": "response.output_item.added", "output_index": 0, "item": object{"id": "call-first", "call_id": "tool-first", "type": "function_call"}},
		{"type": "response.function_call_arguments.delta", "output_index": 0, "item_id": "call-random", "delta": "{}"},
		{"type": "response.completed", "response": object{"id": "r-random", "model": "unexpected-upstream-model", "headers": object{"OPENAI-MODEL": "unexpected-upstream-model"}, "output": []any{object{"id": "call-random2", "call_id": "tool-random", "type": "function_call"}}}},
	}
	var input, output bytes.Buffer
	for _, v := range source {
		input.WriteString("data: " + string(jsonBytes(v)) + "\r\n\r\n")
	}
	if err := normalizeSSEAlias(&input, &output, nil, modelAlias{"gpt-x-fast", "gpt-x"}); err != nil {
		t.Fatal(err)
	}
	var events []object
	if err := readSSE(&output, func(e sseEvent) error { v, _ := e.data(); events = append(events, v); return nil }); err != nil {
		t.Fatal(err)
	}
	if nested(events[0], "response", "model") != "gpt-x" || nested(events[0], "response", "headers", "openai-model") != "gpt-x" {
		t.Fatal("known alias not normalized", events[0])
	}
	if events[2]["item_id"] != "call-first" || nested(events[3], "response", "id") != "r1" {
		t.Fatal("unstable response/item ids", events)
	}
	last := obj(events[3]["response"])
	if last["model"] != "unexpected-upstream-model" || nested(last, "headers", "OPENAI-MODEL") != "unexpected-upstream-model" {
		t.Fatal("masked unexpected upstream reroute")
	}
	if obj(arr(last["output"])[0])["call_id"] != "tool-first" {
		t.Fatal("unstable tool id")
	}
}

type closeTrackingBody struct {
	io.Reader
	closed *atomic.Bool
}

func (r closeTrackingBody) Close() error { r.closed.Store(true); return nil }
func TestCodexStreamTruncationClosesUpstreamAndReturns(t *testing.T) {
	var closed atomic.Bool
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		result := response(200, nil)
		result.Header.Set("Content-Type", "text/event-stream")
		result.Body = closeTrackingBody{io.MultiReader(strings.NewReader("data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\"}}\n\n"), brokenStreamReader{}), &closed}
		return result, nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		a.codex(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-test","stream":true}`)))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("truncated stream never ended")
	}
	if !closed.Load() || w.Code != 200 || !strings.Contains(w.Body.String(), "response.created") {
		t.Fatal("truncated stream bytes or body lifetime lost")
	}
}
func TestCodexMalformedJSONPassThroughAndCancellation(t *testing.T) {
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "{invalid" {
			t.Fatal("malformed request rewritten")
		}
		return response(400, object{"error": object{"message": "invalid JSON"}}), nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	w := httptest.NewRecorder()
	a.codex(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader("{invalid")))
	if w.Code != 400 || calls != 1 {
		t.Fatal("malformed data triggered discovery or retry", w.Code, calls)
	}
}
func TestCodexRetryOnlyRepairsEvidenceAndBoundsCompatibility(t *testing.T) {
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["input"] != "unchanged" || number(body["max_output_tokens"]) != 4096 {
			t.Fatal("payload lost", body)
		}
		field := []string{"reasoning.context", "reasoning.summary", "text.verbosity", "reasoning.effort"}[calls-1]
		return response(400, object{"error": object{"message": "Unknown parameter: '" + field + "'."}}), nil
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	w := httptest.NewRecorder()
	a.codex(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-test","input":"unchanged","max_output_tokens":4096,"reasoning":{"context":"all_turns","summary":"auto","effort":"max"},"text":{"verbosity":"low"}}`)))
	if calls != 4 || w.Code != 400 {
		t.Fatal("unbounded compatibility retries", calls, w.Code)
	}
}
func TestCodexClientCancellationReachesUpstream(t *testing.T) {
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() == nil {
			t.Fatal("client context not propagated")
		}
		return nil, r.Context().Err()
	})
	a.state = session{Token: "account", Codex: true}
	a.bearer = "bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	r := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-test"}`))
	ctx, cancel := context.WithCancel(r.Context())
	cancel()
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()
	a.codex(w, r)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "context canceled") {
		t.Fatal("cancellation was hidden", w.Code, w.Body.String())
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal(ctx.Err())
	}
}
