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
