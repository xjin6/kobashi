package desktop

import (
	"encoding/json"
	"github.com/xjin6/kobashi/assets"
	"strings"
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
