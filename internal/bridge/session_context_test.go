package bridge

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestBridgeEpochCancelsQuickOffOnWithoutAffectingOtherBridge(t *testing.T) {
	a := testApp(t, nil)
	claude, cancelClaude, staleClaude := a.bindSession(context.Background(), "claude")
	defer cancelClaude()
	grok, cancelGrok, staleGrok := a.bindSession(context.Background(), "grok")
	defer cancelGrok()
	a.mu.Lock()
	a.resetServiceLocked("claude")
	a.resetServiceLocked("claude")
	a.mu.Unlock()
	select {
	case <-claude.Done():
	case <-time.After(time.Second):
		t.Fatal("old Claude request not cancelled")
	}
	if !staleClaude() || staleGrok() || grok.Err() != nil {
		t.Fatal("cross-bridge cancellation")
	}
	if err := a.Stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-grok.Done():
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel requests")
	}
}

func TestStandaloneGrokUsesPersistedRevisionWithoutOwningOtherConfig(t *testing.T) {
	a := testApp(t, nil)
	data := object{"github_token": "account", "codexEnabled": true, "claudeEnabled": true, "grokEnabled": true, "grokRevision": "one"}
	if err := writeJSON(a.path("session.json"), data); err != nil {
		t.Fatal(err)
	}
	if err := a.LoadGrokSession(); err != nil {
		t.Fatal(err)
	}
	s := a.snapshot()
	if !s.Grok || s.Codex || s.Claude {
		t.Fatal("standalone acquired config ownership", s)
	}
	ctx, cancel, stale := a.bindSession(context.Background(), "grok")
	defer cancel()
	data["grokRevision"] = "two"
	if err := writeJSON(a.path("session.json"), data); err != nil {
		t.Fatal(err)
	}
	if err := a.LoadGrokSession(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("revision did not cancel")
	}
	if !stale() {
		t.Fatal("old revision remained active")
	}
	if err := os.Remove(a.path("session.json")); err != nil {
		t.Fatal(err)
	}
	if err := a.LoadGrokSession(); err != nil {
		t.Fatal(err)
	}
	if a.snapshot().Token != "" || a.snapshot().Grok {
		t.Fatal("missing session did not disable bridge")
	}
}
