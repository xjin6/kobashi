package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInterruptedEnableRestoresEvenWithoutEnabledSession(t *testing.T) {
	a := reliabilityApp(t, nil)
	codex := filepath.Join(a.options.CodexHome, "config.toml")
	claude := filepath.Join(a.options.Home, ".claude", "settings.json")
	original := []byte("model_provider = \"other\"\n")
	if err := writeAtomic(codex, original); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(claude, object{"env": object{"ANTHROPIC_MODEL": "keep-me"}, "theme": "original"}); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(claude+".bak", []byte("independent backup")); err != nil {
		t.Fatal(err)
	}
	a.state.Codex = true
	a.state.Claude = true
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	if err := a.injectCodex(); err != nil {
		t.Fatal(err)
	}
	if err := a.injectClaudeSettings(); err != nil {
		t.Fatal(err)
	}
	live, _, err := readSettingsObject(claude)
	if err != nil {
		t.Fatal(err)
	}
	live["theme"] = "new"
	obj(live["env"])["ANTHROPIC_BASE_URL"] = "external-edit"
	if err = writeJSON(claude, live); err != nil {
		t.Fatal(err)
	}
	// Drop the first owner before the session commit, without its normal Stop.
	a.mu.Lock()
	a.passiveSession = true
	a.mu.Unlock()
	b, err := New(a.options)
	if err != nil {
		t.Fatal(err)
	}
	b.initialize()
	if b.snapshot().Token != "" || b.needsRestore("codex") || b.needsRestore("claude") {
		t.Fatal("incomplete recovery")
	}
	restored, err := os.ReadFile(codex)
	if err != nil || !bytes.Equal(bytes.TrimSpace(restored), bytes.TrimSpace(original)) {
		t.Fatal(string(restored), err)
	}
	settings, _, err := readSettingsObject(claude)
	if err != nil || settings["theme"] != "new" || nested(settings, "env", "ANTHROPIC_MODEL") != "keep-me" || nested(settings, "env", "ANTHROPIC_BASE_URL") != "external-edit" || nested(settings, "env", "ANTHROPIC_AUTH_TOKEN") != nil {
		t.Fatal(settings, err)
	}
	if data, err := os.ReadFile(claude + ".bak"); err != nil || string(data) != "independent backup" {
		t.Fatal("unrelated backup changed")
	}
	if err = b.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestCancelPendingEnableIsIdempotent(t *testing.T) {
	entered := make(chan struct{})
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- controlCall(a, "/api/toggle-workbuddy", object{}).Code }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("no catalog")
	}
	for range 2 {
		w := controlCall(a, "/api/cancel-workbuddy", object{})
		if w.Code != 200 || nested(decodedServiceResponse(t, w), "providers", "workbuddy", "phase") != "paused" {
			t.Fatal(w.Body)
		}
	}
	select {
	case code := <-done:
		if code == 200 {
			t.Fatal("superseded operation committed")
		}
	case <-time.After(time.Second):
		t.Fatal("cancel hung")
	}
	saved, err := a.readStartupSession()
	if err != nil || saved.WorkBuddy || a.snapshot().WorkBuddy || a.needsRestore("workbuddy") {
		t.Fatal("cancel enabled client", err)
	}
}

func TestCatalogPublicationFailureKeepsV313CodexBehavior(t *testing.T) {
	a := reliabilityApp(t, nil)
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	path := a.path("codex-model-catalog.json")
	if err := removeOptional(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	w := controlCall(a, "/api/toggle-codex", object{})
	if w.Code != 200 || !a.active("codex") {
		t.Fatal("v3.1.3 catalog failure behavior was not retained", w.Body)
	}
}

func TestModelSourcesAreLocalMetadataOnly(t *testing.T) {
	a := reliabilityApp(t, nil)
	m := compatibleModel("gpt-test")
	setVerifiedModels(a, []object{m})
	w := controlCall(a, "/api/model-sources", nil)
	var result object
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(arr(nested(result, "codex", "models"))) != 1 || strings.Contains(w.Body.String(), "instructions") || strings.Contains(w.Body.String(), "synthetic-account") {
		t.Fatal(w.Body)
	}
}

func TestCancellationOfOneCatalogClientDoesNotAbortAnother(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return response(200, object{"data": []any{compatibleModel("gpt-test")}}), nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := a.discoverStrict(ctx, false); first <- err }()
	<-entered
	go func() { _, err := a.discoverStrict(t.Context(), false); second <- err }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		a.mu.RLock()
		ready := a.catalog != nil && a.catalog.waiters == 2
		a.mu.RUnlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("waiters did not share refresh")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	if err := <-second; err != nil {
		t.Fatal(err)
	}
}
