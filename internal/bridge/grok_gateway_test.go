package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGrokDesktopPreservesEachModelsContextAndEffortsFromTheGateway(t *testing.T) {
	first := serviceTestModel("grok-4.6", "xAI", "/responses")
	second := serviceTestModel("grok-4.7", "xAI", "/responses")
	unknown := serviceTestModel("grok-future", "xAI", "/chat/completions")
	obj(first["capabilities"])["limits"] = object{"max_context_window_tokens": 20000000, "max_prompt_tokens": 128000}
	obj(second["capabilities"])["limits"] = object{"max_context_window_tokens": 0, "max_prompt_tokens": 500000}
	obj(unknown["capabilities"])["limits"] = object{"max_context_window_tokens": "300000", "max_prompt_tokens": -1}
	strengths := []string{"low", "medium", "high", "xhigh"}
	obj(first["capabilities"])["reasoning_effort"] = strengths
	obj(nested(first, "capabilities", "supports"))["reasoning_effort"] = nil
	obj(nested(second, "capabilities", "supports"))["reasoning_effort"] = []string{"high"}
	obj(nested(unknown, "capabilities", "supports"))["reasoning_effort"] = []any{}
	a := testApp(t, nil)
	prepareServiceApp(a, []object{first, second, unknown})
	key, err := a.GrokGatewayKey()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	a.grokGateway(w, req)
	var catalog object
	if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil || w.Code != 200 {
		t.Fatalf("catalog HTTP %d, JSON error %v", w.Code, err)
	}
	rows := arr(catalog["data"])
	if len(rows) != 3 || number(obj(rows[0])["context_window"]) != 20000000 ||
		number(obj(rows[1])["context_window"]) != 500000 || obj(rows[2])["context_window"] != nil {
		t.Fatalf("incorrect windows: %+v", rows)
	}
	if !reflect.DeepEqual(stringsOf(obj(rows[0])["reasoning_efforts"]), strengths) ||
		!reflect.DeepEqual(stringsOf(obj(rows[1])["reasoning_efforts"]), []string{"high"}) {
		t.Fatalf("incorrect reasoning options: %+v", rows)
	}
	_, home, err := a.PrepareGrokProfile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	config := string(data)
	tables, err := grokProfileTables(config)
	if err != nil {
		t.Fatal(err)
	}
	parent := tables["kobashi-responses"]
	var picker []object
	if parent == nil || json.Unmarshal([]byte(parent.text("app_models")), &picker) != nil || len(picker) != 2 {
		t.Fatal("missing native picker model rows")
	}
	if number(picker[0]["contextWindow"]) != 20000000 || number(picker[1]["contextWindow"]) != 500000 ||
		len(arr(picker[0]["efforts"])) != 4 || len(arr(picker[1]["efforts"])) != 1 {
		t.Fatalf("incorrect desktop picker metadata: %+v", picker)
	}
	for id, window := range map[string]string{"kobashi-responses": "20000000", "kobashi-responses__1": "20000000", "kobashi-responses__2": "500000"} {
		field := tables[id].fields["context_window"]
		if field == nil || strings.TrimSpace(config[field.start:field.end]) != "context_window = "+window {
			t.Fatalf("%s lost context_window = %s", id, window)
		}
	}
	if tables["kobashi-chat__1"].fields["context_window"] != nil {
		t.Fatal("unadvertised context window written to the managed profile")
	}
}

func TestGrokProfilePreparationReturnsSpecificLauncherErrors(t *testing.T) {
	a := testApp(t, func(*http.Request) (*http.Response, error) { return response(503, object{}), nil })
	prepareServiceApp(a, nil)
	if _, _, err := a.PrepareGrokProfile(context.Background()); err == nil || err.Error() != "catalog_unavailable" {
		t.Fatalf("catalog failure: %v", err)
	}
	prepareServiceApp(a, []object{serviceTestModel("grok-4.7", "xAI", "/responses")})
	if err := os.MkdirAll(a.path("grok-gateway.key"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.PrepareGrokProfile(context.Background()); err == nil || err.Error() != "profile_unavailable" {
		t.Fatalf("profile preparation failure: %v", err)
	}
}

func TestGrokProfilePreparationStopsWhenSessionChangesDuringDiscovery(t *testing.T) {
	discovering := make(chan struct{})
	release := make(chan struct{})
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/models" {
			return nil, errors.New("unexpected model request")
		}
		close(discovering)
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-release:
			return response(200, object{"data": []object{serviceTestModel("grok-4.7", "xAI", "/responses")}}), nil
		}
	})
	prepareServiceApp(a, nil)
	done := make(chan error, 1)
	go func() { _, _, err := a.PrepareGrokProfile(context.Background()); done <- err }()
	<-discovering
	a.mu.Lock()
	a.state.Grok = false
	a.resetServiceLocked("grok")
	a.mu.Unlock()
	close(release)
	if err := <-done; err == nil || err.Error() != "bridge_not_ready" {
		t.Fatalf("session invalidation: %v", err)
	}
	for _, name := range []string{"grok-desktop", "grok-gateway.key"} {
		if _, err := os.Stat(a.path(name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s appeared after the session ended: %v", name, err)
		}
	}
}

func TestGrokSSEHeadersArriveBeforeAnUpstreamThinkingDelta(t *testing.T) {
	reader, writer := io.Pipe()
	a := testApp(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}, nil
	})
	prepareServiceApp(a, []object{serviceTestModel("grok-4.7", "xAI", "/responses")})
	key, err := a.GrokGatewayKey()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(a.grokGateway))
	defer server.Close()
	defer writer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/responses", strings.NewReader(`{"model":"grok-4.7","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	reply, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("client still waiting for headers: %v", err)
	}
	defer reply.Body.Close()
	if reply.StatusCode != 200 || reply.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected stream headers: %d %v", reply.StatusCode, reply.Header)
	}
	if _, err = io.WriteString(writer, "data: [DONE]\n\n"); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	body, err := io.ReadAll(reply.Body)
	if err != nil || string(body) != "data: [DONE]\n\n" {
		t.Fatalf("stream body: %q, %v", body, err)
	}
}
