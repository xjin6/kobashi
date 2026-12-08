package bridge

import "context"

// resetServiceLocked is called with a.mu held. Epoch contexts ensure an off/on
// transition invalidates existing calls even when no response bytes arrive.
func (a *App) resetServiceLocked(kind string) {
	switch kind {
	case "claude":
		if a.claudeCancel != nil {
			a.claudeCancel()
		}
		a.claudeCtx, a.claudeCancel = context.WithCancel(a.ctx)
	case "grok":
		if a.grokCancel != nil {
			a.grokCancel()
		}
		a.grokCtx, a.grokCancel = context.WithCancel(a.ctx)
	case "antigravity":
		if a.antigravityCancel != nil {
			a.antigravityCancel()
		}
		a.antigravityCtx, a.antigravityCancel = context.WithCancel(a.ctx)
	case "workbuddy":
		if a.workbuddyCancel != nil {
			a.workbuddyCancel()
		}
		a.workbuddyCtx, a.workbuddyCancel = context.WithCancel(a.ctx)
		workbuddyChatHistories.Delete(a)
	}
}

func (a *App) bindSession(parent context.Context, kind string) (context.Context, context.CancelFunc, func() bool) {
	a.mu.RLock()
	epoch := a.ctx
	switch kind {
	case "claude":
		epoch = a.claudeCtx
	case "grok":
		epoch = a.grokCtx
	case "antigravity":
		epoch = a.antigravityCtx
	case "workbuddy":
		epoch = a.workbuddyCtx
	case "image":
		epoch = a.imageCtx
	}
	a.mu.RUnlock()
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(epoch, cancel)
	return ctx, func() { stop(); cancel() }, func() bool { return epoch.Err() != nil }
}
