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
		map[string]any{"edition": "international", "version": "5.13.1", "reason": "unsupported_version"},
		map[string]any{"edition": "domestic", "version": "5.12.3", "reason": ""},
		map[string]any{"edition": "domestic", "version": "", "reason": "not_verified"},
	}}
	if got := workBuddyCompatibilityHint(status); got != "WorkBuddy AI 5.13.1 — Unsupported version" {
		t.Fatal(got)
	}
	if got := workBuddyCompatibilityHint(nil); got != "" {
		t.Fatal("unexpected hint", got)
	}
}
