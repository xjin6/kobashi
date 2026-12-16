package desktop

import (
	"strings"
	"time"
)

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

// The switch and launcher reflect an applied configuration, not a saved request.
// Older status responses only expose the boolean enabled fields.
type providerState struct {
	phase, reason, detail string
}

func provider(status map[string]any, field string) providerState {
	all, _ := status["providers"].(map[string]any)
	row, _ := all[strings.TrimSuffix(field, "Enabled")].(map[string]any)
	phase, _ := row["phase"].(string)
	reason, _ := row["reason"].(string)
	detail, _ := row["detail"].(string)
	if phase == "" {
		phase = "paused"
		if status[field] == true {
			phase = "active"
		}
	}
	return providerState{phase, reason, detail}
}

func (p providerState) active() bool {
	return p.phase == "active" || p.phase == "needs_restart"
}

func (p providerState) label() (string, string) {
	switch p.phase {
	case "active":
		return "Active", "active"
	case "paused":
		return "Paused", "paused"
	case "preparing":
		return launchMessages["provider_preparing"], "opening"
	case "pending_restore", "needs_restart":
		return launchMessages["provider_"+p.phase], "error"
	case "failed":
		switch p.reason {
		case "catalog_unavailable", "configuration_failed", "storage_failed", "install_pending", "not_installed", "custom_models_unavailable", "model_format":
			return launchMessages["provider_"+p.reason], "error"
		}
	}
	return launchMessages["provider_failed"], "error"
}

func (p providerState) detailLabel() string {
	if p.detail == "" {
		return ""
	}
	return launchMessages["provider_detail_"+p.detail]
}

type launchNotice struct {
	label, detail string
	until         time.Time
}

type launchNotices map[int]launchNotice

func (notices launchNotices) expire(now time.Time) bool {
	changed := false
	for id, v := range notices {
		if !now.Before(v.until) {
			delete(notices, id)
			changed = true
		}
	}
	return changed
}

func deviceFailureMessage(reason string) string {
	switch reason {
	case "access_denied", "expired_token", "no_copilot", "network":
		return launchMessages["device_"+reason]
	}
	return launchMessages["device_failed"]
}

// Both generations of the control API use pending for normal polling.
// Older cores also set it for terminal errors, so require a waiting reason.
func devicePollDelay(reply map[string]any, interval time.Duration) (time.Duration, bool) {
	if reply["pending"] == true {
		reason, _ := reply["error"].(string)
		if reason == "" {
			reason, _ = reply["reason"].(string)
		}
		switch reason {
		case "slow_down":
			return interval + 5*time.Second, true
		case "authorization_pending":
			return interval, true
		}
	}
	return 0, false
}
