package bridge

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"time"
)

var providers = []string{"claude", "antigravity", "workbuddy", "grok", "codex"}

// requested is the user's intent. The old *Enabled fields on the wire always
// describe availability, including while an interrupted write is being undone.
type providerState struct {
	Requested bool   `json:"requested"`
	Phase     string `json:"phase"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail,omitempty"`
	Revision  uint64 `json:"revision"`
}

func (s *session) flag(name string) *bool {
	switch name {
	case "codex":
		return &s.Codex
	case "claude":
		return &s.Claude
	case "grok":
		return &s.Grok
	case "antigravity":
		return &s.Antigravity
	case "workbuddy":
		return &s.WorkBuddy
	default:
		panic("unknown provider")
	}
}

func (a *App) providerLocked(name string) providerState {
	if status, ok := a.providers[name]; ok {
		return status
	}
	enabled := *a.state.flag(name)
	phase := "paused"
	if enabled {
		phase = "active"
	}
	return providerState{Requested: enabled, Phase: phase}
}

func (a *App) markLocked(name string, requested bool, phase, reason string, detail ...string) {
	if a.providers == nil {
		a.providers = map[string]providerState{}
	}
	safeDetail := ""
	if len(detail) > 0 {
		safeDetail = detail[0]
	}
	a.revision++
	a.providers[name] = providerState{Requested: requested, Phase: phase, Reason: reason, Detail: safeDetail, Revision: a.revision}
}

// The installation can change between enabling a bridge and opening its
// client. Incomplete discovery leaves recovery evidence with the file owner.
func (a *App) workBuddyIssue(err error) string {
	if errors.Is(err, errWorkBuddyUpdating) {
		return "install_pending"
	}
	if errors.Is(err, errWorkBuddyUnsupported) {
		for _, installation := range a.workbuddyCompatibilitySnapshot() {
			if installation.Reason == "unsupported_version" {
				return "unsupported_version"
			}
		}
		return "not_installed"
	}
	return ""
}

func (a *App) markWorkBuddyUnavailable(issue string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.resetProviderLocked("workbuddy")
	a.markLocked("workbuddy", true, "failed", issue, "workbuddy_"+issue)
}

// The control API exposes only fixed diagnostic codes. Raw filesystem errors
// can contain user names, private paths or client data and stay in local logs.
func safeProviderDetail(err error) string {
	if err == nil {
		return ""
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "codex-model-catalog"), strings.Contains(message, "model catalog"):
		return "catalog_write"
	case strings.Contains(message, "used by another process"), strings.Contains(message, "sharing violation"),
		strings.Contains(message, "access is denied"), strings.Contains(message, "permission denied"):
		return "file_access"
	case strings.Contains(message, "invalid toml"), strings.Contains(message, "valid toml"),
		strings.Contains(message, "already defined"), strings.Contains(message, "ambiguous"):
		return "invalid_config"
	case strings.Contains(message, "changed during"), strings.Contains(message, "changed outside"),
		strings.Contains(message, "conflict"), strings.Contains(message, "already belongs"), strings.Contains(message, "journal does not match"),
		strings.Contains(message, "ownership journal"):
		return "external_change"
	case strings.Contains(message, "session.json"):
		return "state_save"
	}
	return ""
}

func (a *App) activeLocked(name string) bool {
	state := a.providerLocked(name)
	return *a.state.flag(name) && (state.Phase == "active" || state.Phase == "needs_restart")
}

func (a *App) active(name string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.activeLocked(name)
}

func (a *App) providerSummaryLocked(out object) {
	out["workbuddyCompatibility"] = a.workbuddyCompatibility
	rows := map[string]providerState{}
	for _, name := range providers {
		rows[name] = a.providerLocked(name)
		out[name+"Enabled"] = a.activeLocked(name)
	}
	out["providers"] = rows
}
func (a *App) providerSummary(out object) object {
	a.mu.RLock()
	defer a.mu.RUnlock()
	a.providerSummaryLocked(out)
	return out
}

// Intent records contain no settings, tokens or paths. Actual recovery only
// uses each adapter's bounded ownership evidence, never an entire file copy.
func (a *App) recoveryPath(name string) string { return a.path("restore-" + name + ".json") }

func (a *App) needsRestore(name string) bool {
	files := []string{a.recoveryPath(name)}
	switch name {
	case "codex":
		files = append(files, a.path("codex-config-state.json"), a.path("environment.json"))
	case "claude":
		files = append(files, a.path("claude-desktop-state.json"), a.path("claude-cli-state.json"))
	case "workbuddy":
		files = append(files, a.workbuddyJournalPath(), a.workbuddyPendingPath())
	case "antigravity":
		files = append(files, a.path("antigravity-config-state.json"))
	}
	for _, path := range files {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

func (a *App) restoreProvider(name string) error {
	var err error
	switch name {
	case "codex":
		err = a.restoreCodex()
	case "claude":
		err = a.restoreClaude()
	case "antigravity":
		err = a.restoreAntigravity()
	case "workbuddy":
		err = a.restoreWorkBuddy()
	}
	if err == nil {
		err = removeOptional(a.recoveryPath(name))
	}
	return err
}
func (a *App) finishRestore(name string) error {
	err := a.restoreProvider(name)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.markLocked(name, false, "pending_restore", "restore_conflict")
	} else {
		a.markLocked(name, false, "paused", "")
	}
	return err
}

func (a *App) resetProviderLocked(name string) {
	if name == "codex" {
		a.resetImagesLocked()
	} else {
		a.resetServiceLocked(name)
	}
}

// Network preparation may block. Release the action lock before starting it.
// Only the owner of this exact revision can commit to client files afterwards.
func (a *App) preflight(ctx context.Context, name string) ([]object, error) {
	switch name {
	case "codex":
		if len(a.models.visible()) == 0 {
			_ = a.models.ensureSession(ctx)
			a.models.waitForProbes(ctx)
		}
	case "claude":
		raw, _ := a.discover(ctx, false)
		return raw, ctx.Err() // A same-account cached picker can still be prepared offline.
	case "antigravity", "workbuddy":
		return a.discoverStrict(ctx, false)
	}
	return nil, ctx.Err()
}

func (a *App) injectProvider(name string, raw []object) error {
	if name != "grok" {
		if err := writeJSON(a.recoveryPath(name), object{"version": 1}); err != nil {
			return err
		}
	}
	switch name {
	case "codex":
		native, err := a.nativeAuthPreference()
		if err != nil {
			return err
		}
		return a.commitCodex(a.snapshot(), native)
	case "claude":
		return a.applyClaudeCatalog(raw)
	case "antigravity":
		if err := a.restoreAntigravity(); err != nil {
			return err
		}
		ctx, cancel, stale := a.bindSession(a.ctx, "antigravity")
		defer cancel()
		return a.applyAntigravityCatalog(ctx, raw, a.snapshot(), stale)
	case "workbuddy":
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		err := a.applyWorkBuddyCatalog(ctx, raw)
		if err != nil {
			// Failed validation has not installed any rows. Do not claim
			// an unrelated malformed models.json for recovery.
			if _, e := os.Stat(a.workbuddyJournalPath()); errors.Is(e, os.ErrNotExist) && !workbuddyPathExists(a.workbuddyPendingPath()) {
				return errors.Join(err, removeOptional(a.recoveryPath(name)))
			}
		}
		return err
	default:
		return a.prepareGrok()
	}
}

// Called with actions held. Never restore a whole old session on failure:
// a different provider may have committed while preflight was running.
func (a *App) enableProvider(name string, persist bool) error {
	a.mu.Lock()
	if a.state.Token == "" || a.ctx.Err() != nil {
		a.mu.Unlock()
		return errors.New("not connected")
	}
	before := *a.state.flag(name)
	token, gen := a.state.Token, a.accountGeneration
	a.markLocked(name, true, "preparing", "")
	rev := a.revision
	ctx, cancel := context.WithCancel(a.ctx)
	if a.preparing == nil {
		a.preparing = map[string]context.CancelFunc{}
	}
	a.preparing[name] = cancel
	a.mu.Unlock()
	defer cancel()
	if name == "codex" {
		a.models.setAccount(token)
	}
	a.actions.Unlock()
	raw, err := a.preflight(ctx, name)
	a.actions.Lock()
	a.mu.Lock()
	if a.accountGeneration != gen || a.providerLocked(name).Revision != rev {
		a.mu.Unlock()
		return context.Canceled
	}
	delete(a.preparing, name)
	// If another operation published a newer directory while waiting for
	// the commit lock, never publish an older catalog over it.
	if name == "workbuddy" || name == "antigravity" {
		if a.rawModels == nil || time.Since(a.rawAt) >= time.Minute {
			err = errors.New("catalog unavailable at commit")
		} else {
			raw = a.rawModels
		}
	} else if name == "claude" && a.rawModels != nil {
		raw = a.rawModels
	}
	if ctx.Err() != nil {
		a.mu.Unlock()
		return ctx.Err()
	}
	if err != nil {
		a.markLocked(name, true, "failed", "catalog_unavailable", safeProviderDetail(err))
		a.mu.Unlock()
		return err
	}
	*a.state.flag(name) = true
	priorGrok := a.state.GrokRevision
	if name == "grok" && persist {
		a.state.GrokRevision = rand.Text()
	}
	a.resetProviderLocked(name)
	a.mu.Unlock()

	err = a.injectProvider(name, raw)
	reason := "configuration_failed"
	if err == nil && persist {
		err = a.saveSession()
		reason = "storage_failed"
	}
	if err != nil {
		if name == "workbuddy" {
			if issue := a.workBuddyIssue(err); issue != "" {
				// No partial writes to compensate: the transaction either
				// deferred all changes or only retired the incompatible overlay.
				a.mu.Lock()
				a.state.WorkBuddy = before
				a.mu.Unlock()
				a.markWorkBuddyUnavailable(issue)
				return err
			}
		}
		a.mu.Lock()
		*a.state.flag(name) = before
		if name == "grok" {
			a.state.GrokRevision = priorGrok
		}
		a.resetProviderLocked(name)
		a.mu.Unlock()
		var undo error
		if a.needsRestore(name) {
			undo = a.restoreProvider(name)
		}
		a.mu.Lock()
		if undo != nil {
			a.markLocked(name, false, "pending_restore", "restore_conflict", safeProviderDetail(undo))
		} else {
			detail := safeProviderDetail(err)
			if reason == "storage_failed" && detail == "" {
				detail = "state_save"
			}
			a.markLocked(name, true, "failed", reason, detail)
		}
		a.mu.Unlock()
		return errors.Join(err, undo)
	}
	a.mu.Lock()
	a.markLocked(name, true, "active", "")
	a.mu.Unlock()
	return nil
}

func (a *App) stopProvider(name string) error {
	state := a.snapshot()
	if *state.flag(name) {
		*state.flag(name) = false
		if name == "grok" {
			state.GrokRevision = rand.Text()
		}
		if state.Token != "" {
			if err := writeJSON(a.path("session.json"), state); err != nil {
				return err
			}
		}
	}
	a.mu.Lock()
	if cancel := a.preparing[name]; cancel != nil {
		cancel()
		delete(a.preparing, name)
	}
	a.state = state
	a.resetProviderLocked(name)
	a.markLocked(name, false, "paused", "")
	a.mu.Unlock()
	return a.finishRestore(name)
}

func (a *App) toggleProvider(name string, cancelOnly bool) error {
	if !contains(providers, name) {
		return errors.New("unknown bridge")
	}
	a.mu.RLock()
	row := a.providerLocked(name)
	connected := a.state.Token != ""
	a.mu.RUnlock()
	if cancelOnly {
		if row.Phase == "preparing" {
			return a.stopProvider(name)
		}
		return nil
	}
	if row.Phase == "pending_restore" {
		return a.stopProvider(name)
	}
	if !connected {
		return errors.New("not connected")
	}
	switch row.Phase {
	case "preparing":
		return errors.New("bridge is preparing")
	case "active", "needs_restart":
		return a.stopProvider(name)
	default:
		return a.enableProvider(name, true)
	}
}

func (a *App) initializeRowsLocked(s session) {
	for _, cancel := range a.preparing {
		cancel()
	}
	a.preparing = nil
	for _, name := range providers {
		if *s.flag(name) {
			a.markLocked(name, true, "preparing", "")
		} else {
			a.markLocked(name, false, "paused", "")
		}
	}
}

func (a *App) prepareProviders(gen uint64) error {
	var result error
	// Snapshot only the startup/login work. A user can cancel or enable
	// an unrelated row while the first row waits on the network.
	staged := map[string]uint64{}
	a.mu.RLock()
	for _, name := range providers {
		if row := a.providerLocked(name); row.Phase == "preparing" && a.preparing[name] == nil {
			staged[name] = row.Revision
		}
	}
	a.mu.RUnlock()
	for _, name := range providers {
		a.mu.RLock()
		same := gen == a.accountGeneration && a.ctx.Err() == nil
		row := a.providerLocked(name)
		a.mu.RUnlock()
		if !same {
			return context.Canceled
		}
		if row.Phase != "preparing" || staged[name] != row.Revision {
			continue
		}
		if err := a.enableProvider(name, false); err != nil && !errors.Is(err, context.Canceled) {
			a.report(err)
			result = errors.Join(result, err)
		}
	}
	return result
}

func (a *App) controlBridge(path string) (object, error) {
	cancel := strings.HasPrefix(path, "/api/cancel-")
	name := strings.TrimPrefix(strings.TrimPrefix(path, "/api/toggle-"), "/api/cancel-")
	err := a.toggleProvider(name, cancel)
	return a.providerSummary(object{"ok": err == nil}), err
}
