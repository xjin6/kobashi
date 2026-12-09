package bridge

import (
	"context"
	"runtime"
	"time"
)

func grokDesktopSupported() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "windows" }

// Usage is an account-scoped server counter. It must never be estimated from
// requests or token refreshes, and failures retain only this account's value.
func (a *App) getUsage(ctx context.Context) object {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	a.mu.RLock()
	account, gen, previous, at := a.state.Token, a.accountGeneration, a.usage, a.usageAt
	a.mu.RUnlock()
	if account == "" {
		return nil
	}
	if previous != nil && time.Since(at) < time.Minute {
		return previous
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status, value, err := a.github(bounded, "/copilot_internal/user", account)
	a.mu.Lock()
	defer a.mu.Unlock()
	if gen != a.accountGeneration || account != a.state.Token {
		return nil
	}
	snapshot := obj(nested(value, "quota_snapshots", "premium_interactions"))
	if err != nil || status != 200 || snapshot == nil {
		return previous
	}
	entitlement := number(snapshot["entitlement"])
	reset := value["quota_reset_date_utc"]
	if reset == nil {
		reset = value["quota_reset_date"]
	}
	a.usage = object{"creditsUsed": number(snapshot["credits_used"]), "entitlement": entitlement, "unlimited": snapshot["unlimited"] == true || entitlement <= 0, "resetDate": reset}
	a.usageAt = time.Now()
	return a.usage
}
