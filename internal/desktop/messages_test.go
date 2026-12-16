package desktop

import (
	"strings"
	"testing"
)

func TestNativeLaunchErrorsUseSharedUserMessages(t *testing.T) {
	for _, path := range []string{"/api/claude/open", "/api/codex/open", "/api/grok/open", "/api/workbuddy/open"} {
		message := launchError(path, "desktop_not_found")
		if !strings.Contains(message, launchName(path)) || !strings.Contains(message, "Install") {
			t.Fatal(message)
		}
		message = launchError(path, "private backend detail")
		if strings.Contains(message, "private") || strings.Contains(message, "{app}") {
			t.Fatal("unsafe fallback", message)
		}
	}
}

func TestWorkBuddyCompatibilityHintDistinguishesEditions(t *testing.T) {
	status := map[string]any{"workbuddyCompatibility": []any{
		map[string]any{"edition": "international", "version": "5.13.1", "reason": ""},
		map[string]any{"edition": "domestic", "version": "8.0.0", "reason": "custom_models_unavailable"},
		map[string]any{"edition": "domestic", "version": "", "reason": "not_verified"},
	}}
	if got := workBuddyCompatibilityHint(status); got != "WorkBuddy 8.0.0 — Custom models unavailable" {
		t.Fatal(got)
	}
	if got := workBuddyCompatibilityHint(nil); got != "" {
		t.Fatal("unexpected hint", got)
	}
}

func TestWorkBuddyInstallationIssuesHaveNativeExplanations(t *testing.T) {
	for reason, want := range map[string]string{
		"install_pending": "update finish", "not_installed": "Install WorkBuddy",
		"custom_models_unavailable": "settings unchanged", "model_format": "models.json",
	} {
		state := providerState{phase: "failed", reason: reason, detail: "workbuddy_" + reason}
		if got := state.detailLabel(); !strings.Contains(got, want) {
			t.Errorf("missing %s detail in %q", reason, got)
		}
		if launchMessages[state.detail] == "" {
			t.Errorf("missing %s launch message", reason)
		}
	}
}
