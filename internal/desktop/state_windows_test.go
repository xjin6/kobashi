//go:build windows

package desktop

import "testing"

func TestStaleStatusCannotRollbackBridgeSwitches(t *testing.T) {
	w := &Window{stateRevision: 2, status: map[string]any{"codexEnabled": true, "claudeEnabled": true, "grokEnabled": true, "workbuddyEnabled": true}}
	w.accept(event{path: "refresh", revision: 1, value: map[string]any{"codexEnabled": false, "claudeEnabled": false, "grokEnabled": false, "workbuddyEnabled": false}})
	for _, field := range []string{"codexEnabled", "claudeEnabled", "grokEnabled", "workbuddyEnabled"} {
		if w.status[field] != true {
			t.Fatal("stale refresh changed", field)
		}
	}
}
