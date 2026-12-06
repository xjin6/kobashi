package desktop

import "time"

const copyFeedbackDuration = 2 * time.Second

func copyButtonFeedback(until, now time.Time) (string, bool) {
	if !until.IsZero() && now.Before(until) {
		return "Copied!", true
	}
	return "Copy", false
}

// Returning to the system's current colour is the established way to leave a
// manual override. Future system changes must then repaint the native window.
func nextAppearance(saved string, systemDark bool) string {
	currentDark := systemDark
	if saved == "dark" {
		currentDark = true
	} else if saved == "light" {
		currentDark = false
	}
	nextDark := !currentDark
	if nextDark == systemDark {
		return "system"
	}
	if nextDark {
		return "dark"
	}
	return "light"
}

// The listener may be up before the saved account is read. Unknown is a
// neutral startup screen; a missing ready field keeps older fixture/API shapes
// compatible. A ready signed-out poll must not erase an in-progress login.
func dashboardViewForStatus(current string, status map[string]any) string {
	if current == "quitting" {
		return current
	}
	if status["ready"] == false {
		return "starting"
	}
	if current == "settings" {
		return current
	}
	if status["connected"] == true {
		return "connected"
	}
	if current == "starting" || current == "connected" {
		return "idle"
	}
	return current
}
