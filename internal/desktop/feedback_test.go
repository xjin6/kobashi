package desktop

import (
	"testing"
	"time"
)

func TestCopyFeedbackExpiresAtTwoSeconds(t *testing.T) {
	now := time.Unix(1000, 0)
	until := now.Add(copyFeedbackDuration)
	for _, tc := range []struct {
		delta  time.Duration
		label  string
		active bool
	}{{0, "Copied!", true}, {1999 * time.Millisecond, "Copied!", true}, {2 * time.Second, "Copy", false}, {3 * time.Second, "Copy", false}} {
		label, active := copyButtonFeedback(until, now.Add(tc.delta))
		if label != tc.label || active != tc.active {
			t.Fatalf("feedback at %v: %q/%t", tc.delta, label, active)
		}
	}
	if label, active := copyButtonFeedback(time.Time{}, now); label != "Copy" || active {
		t.Fatal("fresh device page must not claim a copy")
	}
}
func TestReturningToSystemThemeRestoresAutomaticAppearance(t *testing.T) {
	for _, tc := range []struct {
		saved      string
		systemDark bool
		want       string
	}{{"", true, "light"}, {"system", true, "light"}, {"light", true, "system"}, {"dark", true, "light"}, {"", false, "dark"}, {"system", false, "dark"}, {"dark", false, "system"}, {"light", false, "dark"}} {
		if got := nextAppearance(tc.saved, tc.systemDark); got != tc.want {
			t.Fatalf("%+v produced %q", tc, got)
		}
	}
}

func TestStartupStatusNeverTreatsUnknownAsSignedOut(t *testing.T) {
	for _, tc := range []struct {
		current string
		status  map[string]any
		want    string
	}{
		{"starting", map[string]any{"ready": false, "initializing": true}, "starting"},
		{"starting", map[string]any{"ready": false, "connected": false}, "starting"},
		{"starting", map[string]any{"ready": true, "connected": true}, "connected"},
		{"starting", map[string]any{"ready": true, "connected": false}, "idle"},
		{"starting", map[string]any{"ready": true, "connected": false, "error": "Invalid saved session"}, "idle"},
		{"starting", map[string]any{"connected": true}, "connected"},
		{"starting", map[string]any{"connected": false}, "idle"},
		{"device", map[string]any{"ready": true, "connected": false}, "device"},
		{"token", map[string]any{"ready": true, "connected": false}, "token"},
		{"settings", map[string]any{"ready": true, "connected": true}, "settings"},
		{"quitting", map[string]any{"ready": false}, "quitting"},
	} {
		if got := dashboardViewForStatus(tc.current, tc.status); got != tc.want {
			t.Fatalf("%+v produced %q", tc, got)
		}
	}
}
