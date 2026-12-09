package bridge

import (
	"context"
	"testing"
)

func TestDesktopLaunchRequiresItsMatchingBridge(t *testing.T) {
	a := testApp(t, nil)
	base := session{
		Token:       "synthetic-account",
		Codex:       true,
		Claude:      true,
		Grok:        true,
		Antigravity: true,
		WorkBuddy:   true,
	}
	tests := []struct {
		name    string
		disable func(*session)
	}{
		{"codex", func(state *session) { state.Codex = false }},
		{"claude", func(state *session) { state.Claude = false }},
		{"grok", func(state *session) { state.Grok = false }},
		{"antigravity", func(state *session) { state.Antigravity = false }},
		{"workbuddy", func(state *session) { state.WorkBuddy = false }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := base
			test.disable(&state)
			a.mu.Lock()
			a.state = state
			a.mu.Unlock()
			if _, err := a.openDesktop(context.Background(), test.name); err == nil || err.Error() != "bridge_not_ready" {
				t.Fatalf("disabled %s launcher reached the desktop adapter: %v", test.name, err)
			}
		})
	}
}
