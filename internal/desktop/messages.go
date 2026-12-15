package desktop

import (
	"encoding/json"
	"strings"

	"github.com/xjin6/kobashi/assets"
)

var launchMessages = func() map[string]string {
	messages := map[string]string{}
	_ = json.Unmarshal(assets.NativeMessages, &messages)
	return messages
}()

func launchName(path string) string {
	for name, route := range map[string]string{"Claude": "/api/claude/open", "Codex": "/api/codex/open", "Grok": "/api/grok/open", "Antigravity": "/api/antigravity/open", "WorkBuddy": "/api/workbuddy/open"} {
		if path == route {
			return name
		}
	}
	return ""
}

func launchError(path, code string) string {
	name := launchName(path)
	if name == "" {
		return code
	}
	message := launchMessages[code]
	if message == "" {
		message = launchMessages["launch_failed"]
	}
	return strings.ReplaceAll(message, "{app}", name)
}

func workBuddyCompatibilityHint(status map[string]any) string {
	installations, _ := status["workbuddyCompatibility"].([]any)
	var hints []string
	for _, entry := range installations {
		row, _ := entry.(map[string]any)
		edition, _ := row["edition"].(string)
		name := map[string]string{"domestic": "WorkBuddy", "international": "WorkBuddy AI", "custom": "WorkBuddy"}[edition]
		reason, _ := row["reason"].(string)
		version, _ := row["version"].(string)
		explanation := launchMessages["workbuddy_"+reason]
		if name == "" || explanation == "" || (version == "" && reason == "not_verified") {
			continue
		}
		if version != "" {
			name += " " + version
		}
		hints = append(hints, name+" — "+explanation)
	}
	return strings.Join(hints, "\r\n")
}
