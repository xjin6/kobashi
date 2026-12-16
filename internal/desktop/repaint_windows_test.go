//go:build windows

package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/xjin6/kobashi/internal/bridge"
)

func isolatedPaintWindow(t testing.TB, dpi int) *Window {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	if active != nil {
		t.Fatal("another UI owns this process")
	}
	if f := user.NewProc("SetThreadDpiAwarenessContext"); f.Find() == nil {
		previous, _, _ := f.Call(^uintptr(3))
		t.Cleanup(func() { f.Call(previous) })
	}
	// The packaged EXE opts into common-controls v6. Go test binaries do not
	// have that manifest, so activate the same native control implementation.
	manifest := filepath.Join(t.TempDir(), "controls.manifest")
	if err := os.WriteFile(manifest, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<assemblyIdentity type="win32" name="Kobashi.Isolated.UI" version="1.0.0.0"/>
<dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="amd64" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
</assembly>`), 0600); err != nil {
		t.Fatal(err)
	}
	var activation struct {
		Size, Flags                  uint32
		Source                       *uint16
		Architecture, Language       uint16
		Directory, Resource, AppName *uint16
		Module                       uintptr
	}
	activation.Size = uint32(unsafe.Sizeof(activation))
	activation.Source = wide(manifest)
	ctx, _, err := kernel.NewProc("CreateActCtxW").Call(uintptr(unsafe.Pointer(&activation)))
	if ctx == ^uintptr(0) {
		t.Fatal("create native v6 context", err)
	}
	t.Cleanup(func() { kernel.NewProc("ReleaseActCtx").Call(ctx) })
	var cookie uintptr
	if ok, _, err := kernel.NewProc("ActivateActCtx").Call(ctx, uintptr(unsafe.Pointer(&cookie))); ok == 0 {
		t.Fatal("activate native v6 controls", err)
	}
	t.Cleanup(func() { kernel.NewProc("DeactivateActCtx").Call(0, cookie) })
	w := &Window{dpi: dpi, view: "connected", noTransitions: true, phase: 1.25, events: make(chan event, 32),
		status: map[string]any{"ready": true, "connected": true, "appearance": "dark", "version": "3.1.0", "username": "example", "claudeEnabled": true, "codexEnabled": true, "grokEnabled": false, "antigravityEnabled": false, "workbuddyEnabled": false,
			"desktopLaunchSupported": true, "claudeDesktopLaunchSupported": true, "grokDesktopLaunchSupported": false, "antigravityDesktopLaunchSupported": true, "workbuddyDesktopLaunchSupported": true, "usage": map[string]any{"creditsUsed": 120.5, "entitlement": 1000.0}},
		settings: map[string]any{"startAtLogin": false, "closeToTray": true}}
	if err := w.loadArtwork(); err != nil {
		t.Fatal(err)
	}
	active = w
	t.Cleanup(func() { active = nil })
	w.fonts()
	w.updateIcons()
	class := windowClass{Procedure: syscall.NewCallback(windowProc), Icon: w.icon, SmallIcon: w.smallIcon, Cursor: proc("LoadCursorW", 0, 32512), Name: wide("KobashiIsolatedPaintTest")}
	class.Size = uint32(unsafe.Sizeof(class))
	if proc("RegisterClassExW", uintptr(unsafe.Pointer(&class))) == 0 {
		t.Fatal("register isolated class")
	}
	t.Cleanup(func() { proc("UnregisterClassW", uintptr(unsafe.Pointer(class.Name)), 0) })
	w.Handle = proc("CreateWindowExW", 0, uintptr(unsafe.Pointer(class.Name)), uintptr(unsafe.Pointer(wide("Kobashi · isolated Windows preview"))), 0x02ca0000, 80, 80, 400, dashboardHeight, 0, 0, 0, 0)
	if w.Handle == 0 {
		t.Fatal("create isolated window")
	}
	t.Cleanup(func() {
		proc("DestroyWindow", w.Handle)
		if w.icon != 0 {
			proc("DestroyIcon", w.icon)
		}
		if w.smallIcon != 0 {
			proc("DestroyIcon", w.smallIcon)
		}
		var msg message
		for proc("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0x12, 0x12, 1) != 0 {
		}
	})
	w.fixedSize(80, 0)
	if err := w.build(); err != nil {
		t.Fatal(err)
	}
	w.render()
	proc("ShowWindow", w.Handle, 4)
	flushNativePaint(w)
	return w
}

func flushNativePaint(w *Window) {
	proc("RedrawWindow", w.Handle, 0, 0, 0x181) // invalidate + all children + update now
	var msg message
	for proc("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
		if msg.Message == 0x12 {
			continue
		}
		proc("TranslateMessage", uintptr(unsafe.Pointer(&msg)))
		proc("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
	}
	gdi.NewProc("GdiFlush").Call()
}

func TestWindowsWindowAndCanvasStayFullyOpaque(t *testing.T) {
	w := isolatedPaintWindow(t, 96)
	const wsExLayered = uintptr(0x00080000)
	if style := proc("GetWindowLongW", w.Handle, ^uintptr(19)); style&wsExLayered != 0 {
		t.Fatalf("dashboard unexpectedly uses whole-window alpha: exstyle=%#x", style)
	}
	for _, point := range [][2]int{{0, 0}, {200, 80}, {399, dashboardHeight - 1}} {
		if alpha := w.surface.NRGBAAt(point[0], point[1]).A; alpha != 255 {
			t.Fatalf("dashboard pixel at %v is translucent: alpha=%d", point, alpha)
		}
	}
}

func TestWindowsLiveHeaderAndNativeStateRepaints(t *testing.T) {
	w := isolatedPaintWindow(t, 144)
	for _, theme := range []string{"dark", "light", "dark", "light"} {
		w.status["appearance"] = theme
		w.render()
		flushNativePaint(w)
		if proc("IsWindowVisible", w.control(12)) != 0 {
			t.Fatal("connected status escaped its provider row")
		}
		var bounds rect
		if w.control(13) != 0 {
			t.Fatal("compact dashboard restored the removed subtitle")
		}
		for _, id := range []int{idTheme, idDisconnect, idClaude} {
			h := w.control(id)
			proc("GetWindowRect", h, uintptr(unsafe.Pointer(&bounds)))
			width, height := int(bounds.Right-bounds.Left), int(bounds.Bottom-bounds.Top)
			before := captureWindowPixels(t, h, width, height, false)
			wanted := captureClient(t, h, width, height)
			if !bytes.Equal(before.Pix, wanted.Pix) {
				t.Errorf("%s control %d live pixels differ from custom paint", theme, id)
			}
			// These messages repaint native controls without sending WM_PAINT.
			// No system button text/background may appear between our frames.
			for _, m := range []struct {
				msg   uint32
				value uintptr
			}{{0xf3, 1}, {0xf3, 0}, {0x31a, 0}} {
				proc("SendMessageW", h, uintptr(m.msg), m.value, 0)
				after := captureWindowPixels(t, h, width, height, false)
				if !bytes.Equal(before.Pix, after.Pix) {
					t.Errorf("%s control %d leaked default drawing after %#x", theme, id, m.msg)
				}
			}
			flushNativePaint(w)
		}
		if dir := os.Getenv("KOBASHI_UI_CAPTURE_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, theme+"-connected-live-144.png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, captureWindowPixels(t, w.Handle, 600, dashboardHeight*144/96, false))
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestWindowsTrayBridgeMenuStates(t *testing.T) {
	w := isolatedPaintWindow(t, 144)
	for _, state := range []struct {
		view            string
		connected, busy bool
	}{{"starting", false, false}, {"idle", false, false}, {"connected", true, false}, {"connected", true, true}, {"quitting", true, false}} {
		w.view, w.status["connected"], w.busy = state.view, state.connected, state.busy
		menu := w.createTrayMenu()
		if menu == 0 {
			t.Fatal("create tray menu")
		}
		for _, row := range trayBridges {
			info := menuItemInfo{Mask: 0x1 | 0x2 | 0x40}
			name := make([]uint16, 32)
			info.Text = &name[0]
			info.Length = uint32(len(name))
			info.Size = uint32(unsafe.Sizeof(info))
			if proc("GetMenuItemInfoW", menu, uintptr(row.id), 0, uintptr(unsafe.Pointer(&info))) == 0 {
				t.Fatal("missing bridge row", row.title)
			}
			if syscall.UTF16ToString(name) != row.title {
				t.Fatal("lost native menu label", row.title, syscall.UTF16ToString(name))
			}
			actionable := w.trayConnected() && !w.busy
			if (info.State&3 == 0) != actionable {
				t.Fatal("incorrect menu action state", state, row.title)
			}
			if (info.State&8 != 0) != (w.trayConnected() && w.status[row.field] == true) {
				t.Fatal("incorrect checked state", row.title)
			}
		}
		about := menuItemInfo{Mask: 0x40}
		name := make([]uint16, 32)
		about.Text, about.Length, about.Size = &name[0], uint32(len(name)), uint32(unsafe.Sizeof(about))
		if proc("GetMenuItemInfoW", menu, trayAboutID, 0, uintptr(unsafe.Pointer(&about))) == 0 || syscall.UTF16ToString(name) != "About Kobashi" {
			t.Fatal("tray menu lost the About entry")
		}
		proc("DestroyMenu", menu)
	}
}

func BenchmarkWindowsThemeSwitch(b *testing.B) {
	w := isolatedPaintWindow(b, 144)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.status["appearance"] = []string{"light", "dark"}[i%2]
		w.render()
		flushNativePaint(w)
	}
}

type previewTransport func(*http.Request) (*http.Response, error)

func (f previewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWindowsAppearanceRespondsBeforePersistenceAndRollsBackFailure(t *testing.T) {
	w := isolatedPaintWindow(t, 144)
	root := t.TempDir()
	a, err := bridge.New(bridge.Options{Home: root, CodexHome: filepath.Join(root, ".codex")})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	defer a.Stop()
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	w.client = &http.Client{Transport: previewTransport(func(r *http.Request) (*http.Response, error) {
		<-release
		return nil, errors.New("synthetic save failure")
	})}
	previousRevision := w.stateRevision
	w.post("/api/appearance", map[string]any{"appearance": "light"})
	if w.dark || w.busy || !w.appearancePending {
		t.Fatal("theme waits for persistence or disables unrelated controls")
	}
	if w.control(13) != 0 || proc("IsWindowVisible", w.control(12)) != 0 {
		t.Fatal("theme change restored removed header content")
	}
	w.accept(event{path: "refresh", revision: previousRevision, value: map[string]any{"appearance": "dark"}})
	if w.dark {
		t.Fatal("old status rolled back immediate appearance")
	}
	once.Do(func() { close(release) })
	select {
	case e := <-w.events:
		w.accept(e)
		if !w.dark || w.appearancePending || !strings.Contains(w.notice, "synthetic save failure") {
			t.Fatal("failed persistence did not restore theme")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("appearance request did not finish")
	}
}

func TestWindowsToggleFailureStaysOnRowAndDeviceErrorIsVisible(t *testing.T) {
	w := isolatedPaintWindow(t, 96)
	root := t.TempDir()
	a, err := bridge.New(bridge.Options{Home: root, CodexHome: filepath.Join(root, ".codex")})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	defer a.Stop()
	w.client = &http.Client{Transport: previewTransport(func(r *http.Request) (*http.Response, error) {
		message := "no verified WorkBuddy installation or explicit profile"
		if r.URL.Path == "/api/start" {
			message = "Couldn't reach GitHub device login. Check your connection or proxy, or use Paste it instead."
		}
		data, _ := json.Marshal(map[string]any{"error": message})
		return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	w.polling.Store(true)
	defer w.polling.Store(false)
	w.post("/api/toggle-workbuddy", map[string]any{})
	select {
	case e := <-w.events:
		w.accept(e)
	case <-time.After(5 * time.Second):
		t.Fatal("toggle failure request did not finish")
	}
	if label, kind := w.bridgeRowState(4); label != "App not found · Retry" || kind != "error" || w.notice != "" {
		t.Fatal("toggle failure was not retained on the WorkBuddy row", label, kind, w.notice)
	}
	if proc("IsWindowVisible", w.control(12)) != 0 {
		t.Fatal("connected toggle failure restored the removed header notice")
	}
	w.view = "idle"
	w.status["connected"] = false
	w.render()
	w.post("/api/start", map[string]any{})
	select {
	case e := <-w.events:
		w.accept(e)
	case <-time.After(5 * time.Second):
		t.Fatal("device-code failure request did not finish")
	}
	if !strings.Contains(w.notice, "Paste it instead") || proc("IsWindowVisible", w.control(12)) == 0 {
		t.Fatal("device-code failure did not show the backend's actionable message", w.notice)
	}
}

func TestWindowsProviderLaunchersFollowTheirBridgeToggles(t *testing.T) {
	w := isolatedPaintWindow(t, 96)
	for _, row := range dashboardBridges {
		w.status[row.supportField] = true
		w.status[row.field] = false
	}
	w.render()
	for _, row := range dashboardBridges {
		if proc("IsWindowEnabled", w.control(row.openID)) != 0 {
			t.Fatalf("%s launcher is clickable while its bridge is off", row.name)
		}
	}

	for _, activeRow := range dashboardBridges {
		w.status[activeRow.field] = true
		w.render()
		for _, row := range dashboardBridges {
			want := row.openID == activeRow.openID
			got := proc("IsWindowEnabled", w.control(row.openID)) != 0
			if got != want {
				t.Fatalf("active=%s launcher=%s enabled=%t want=%t", activeRow.name, row.name, got, want)
			}
		}
		w.status[activeRow.field] = false
	}
}

func TestWindowsTrayActionsUseExistingToggleAPI(t *testing.T) {
	w := isolatedPaintWindow(t, 144)
	root := t.TempDir()
	a, err := bridge.New(bridge.Options{Home: root, CodexHome: filepath.Join(root, ".codex")})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	defer a.Stop()
	calls := make(chan string, 3)
	w.client = &http.Client{Transport: previewTransport(func(r *http.Request) (*http.Response, error) {
		calls <- r.URL.Path
		field := strings.TrimPrefix(r.URL.Path, "/api/toggle-") + "Enabled"
		value := field == "grokEnabled" || field == "antigravityEnabled"
		data, _ := json.Marshal(map[string]any{field: value})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	proc("ShowWindow", w.Handle, 0)
	for _, row := range trayBridges {
		w.activateTrayItem(uintptr(row.id))
		select {
		case e := <-w.events:
			w.accept(e)
		case <-time.After(5 * time.Second):
			t.Fatal("tray toggle did not complete", row.title)
		}
		if path := <-calls; path != "/api/toggle-"+strings.ToLower(row.title) {
			t.Fatal("wrong route", path)
		}
		if proc("IsWindowVisible", w.Handle) != 0 {
			t.Fatal("tray action unexpectedly opened dashboard")
		}
		if w.status[row.field] != (row.field == "grokEnabled" || row.field == "antigravityEnabled") {
			t.Fatal("confirmed state not reflected", row.title)
		}
	}
	w.status["connected"] = false
	w.activateTrayItem(idClaude)
	select {
	case path := <-calls:
		t.Fatal("disconnected menu called gateway", path)
	default:
	}
}

// Opt-in interactive harness: real production Win32 controls with synthetic
// state and a fake transport. It never binds live ports or writes client config.
func TestWindowsInteractivePreview(t *testing.T) {
	if os.Getenv("KOBASHI_UI_PREVIEW") != "1" {
		t.Skip("opt-in native preview")
	}
	w := isolatedPaintWindow(t, 144)
	w.noTransitions = false
	root := t.TempDir()
	a, err := bridge.New(bridge.Options{Home: root, CodexHome: filepath.Join(root, ".codex"), Version: "3.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	defer a.Stop()
	w.client = &http.Client{}
	var mu sync.Mutex
	toggles := map[string]bool{"claudeEnabled": true, "codexEnabled": true, "grokEnabled": false, "antigravityEnabled": false, "workbuddyEnabled": false}
	w.client.Transport = previewTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]any{"ok": true}
		if strings.HasPrefix(r.URL.Path, "/api/toggle-") {
			field := strings.TrimPrefix(r.URL.Path, "/api/toggle-") + "Enabled"
			toggles[field] = !toggles[field]
			out = map[string]any{field: toggles[field]}
		} else if r.URL.Path == "/api/appearance" {
			_ = json.NewDecoder(r.Body).Decode(&out)
		}
		data, _ := json.Marshal(out)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	if err := w.addTray(); err != nil {
		t.Fatal(err)
	}
	proc("SetWindowTextW", w.Handle, uintptr(unsafe.Pointer(wide("Kobashi · isolated Windows preview"))))
	w.render()
	deadline := time.Now().Add(5 * time.Minute)
	fmt.Println("Isolated Windows preview ready; auto-closes in five minutes.")
	for time.Now().Before(deadline) && proc("IsWindow", w.Handle) != 0 {
		var msg message
		if proc("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
			if msg.Message == 0x12 {
				break
			}
			if msg.Message == 0x100 && msg.WParam == 0x77 {
				w.trayMenu() // F8 opens the actual tray popup in this test only.
				continue
			}
			if proc("IsDialogMessageW", w.Handle, uintptr(unsafe.Pointer(&msg))) == 0 {
				proc("TranslateMessage", uintptr(unsafe.Pointer(&msg)))
				proc("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
			}
		} else {
			time.Sleep(time.Millisecond)
		}
	}
}

func TestWindowsProviderActionsAndIndependentLaunchFeedback(t *testing.T) {
	w := isolatedPaintWindow(t, 96)
	root := t.TempDir()
	a, err := bridge.New(bridge.Options{Home: root, CodexHome: filepath.Join(root, ".codex")})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	defer a.Stop()
	w.polling.Store(true)
	w.client = &http.Client{Transport: previewTransport(func(r *http.Request) (*http.Response, error) {
		code, body := 200, "{}"
		switch r.URL.Path {
		case "/api/claude/open", "/api/disconnect":
			code, body = 400, `{"error":"desktop_not_found"}`
		case "/api/grok/open":
			code, body = 400, `{"error":"grok_build_unreviewed"}`
		case "/api/workbuddy/open":
			code, body = 400, `{"error":"workbuddy_install_pending"}`
		case "/api/cancel-codex":
			body = `{"providers":{"codex":{"phase":"paused"},"workbuddy":{"phase":"failed","reason":"catalog_unavailable"}}}`
		case "/api/toggle-workbuddy":
			body = `{"providers":{"codex":{"phase":"paused"},"workbuddy":{"phase":"active"}}}`
		case "/api/toggle-claude":
			body = `{"providers":{"claude":{"phase":"paused"}}}`
		default:
			return nil, fmt.Errorf("unexpected path %q", r.URL.Path)
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	press := func(id int, path string) {
		t.Helper()
		w.command(id)
		select {
		case e := <-w.events:
			if e.path != path {
				t.Fatalf("expected %s got %s", path, e.path)
			}
			w.accept(e)
		case <-time.After(3 * time.Second):
			t.Fatal("no reply for " + path)
		}
	}
	w.status["providers"] = map[string]any{
		"codex":     map[string]any{"phase": "preparing"},
		"workbuddy": map[string]any{"phase": "failed", "reason": "catalog_unavailable"},
	}
	w.render()
	if proc("IsWindowEnabled", w.control(idOpenCodex)) != 0 || proc("IsWindowEnabled", w.control(idCodex)) == 0 {
		t.Fatal("preparation should allow only cancellation")
	}
	press(idOpenClaude, "/api/claude/open")
	until := w.launches[idOpenClaude].until
	press(idCodex, "/api/cancel-codex")
	if label, _ := w.bridgeRowState(4); label != "Catalog failed · Retry" {
		t.Fatal("unrelated cancellation lost provider error", label)
	}
	press(idWorkBuddy, "/api/toggle-workbuddy")
	if !w.bridgeLauncherEnabled(idOpenWorkBuddy) || until.IsZero() || w.launches[idOpenClaude].until != until {
		t.Fatal("other controls changed Claude's deadline or retry failed")
	}
	if !w.launches.expire(until) {
		t.Fatal("Claude launch failure never expired")
	}
	w.render()
	if label, _ := w.bridgeRowState(0); label != "Active" {
		t.Fatal(label)
	}
	press(idOpenWorkBuddy, "/api/workbuddy/open")
	if label, _ := w.bridgeRowState(4); label != "Check install · Retry" || !strings.Contains(w.providerTips[4].hint, "update finish") || !w.bridgeLauncherEnabled(idOpenWorkBuddy) {
		t.Fatal("temporary installation change must preserve the active bridge and explain retry", label)
	}
	w.launches.expire(w.launches[idOpenWorkBuddy].until)
	w.render()
	if label, _ := w.bridgeRowState(4); label != "Active" || w.providerTips[4].hint != "" {
		t.Fatal("stale WorkBuddy launch feedback", label)
	}
	w.status["grokEnabled"] = true
	w.status["grokDesktopLaunchSupported"] = true
	w.render()
	press(idOpenGrok, "/api/grok/open")
	if label, _ := w.bridgeRowState(2); label != "Unsupported version" || !strings.Contains(w.providerTips[2].hint, "Grok Build") || !w.bridgeLauncherEnabled(idOpenGrok) {
		t.Fatal("unreviewed update must be distinct from a missing app", label)
	}
	w.post("/api/disconnect", map[string]any{})
	select {
	case e := <-w.events:
		w.accept(e)
	case <-time.After(3 * time.Second):
		t.Fatal("disconnect timeout")
	}
	if !w.disconnectFailed || w.view != "connected" || proc("IsWindowVisible", w.control(12)) == 0 || proc("IsWindowVisible", w.control(8)) != 0 {
		t.Fatal("could not see disconnect failure")
	}
	w.disconnectFailed = false
	w.setText(idToken, "old input")
	w.accept(event{path: "/api/disconnect", value: map[string]any{"next": "token", "providers": map[string]any{"claude": map[string]any{"phase": "pending_restore"}}}})
	if w.view != "token" || w.tokenValue() != "" || proc("IsWindowVisible", w.control(idRestoreFirst)) == 0 || proc("GetFocus") != w.control(idToken) {
		t.Fatal("no signed-out recovery or empty focused token field")
	}
	w.command(idConnect)
	if w.busy || proc("IsWindowEnabled", w.control(idConnect)) != 0 {
		t.Fatal("sign-in allowed before pending restore")
	}
	press(idRestoreFirst, "/api/toggle-claude")
	if proc("IsWindowVisible", w.control(idRestoreFirst)) != 0 {
		t.Fatal("completed restore still offered")
	}
}

func TestWindowsDeviceTerminalAndPendingPolls(t *testing.T) {
	w := isolatedPaintWindow(t, 96)
	w.polling.Store(true)
	w.status["connected"] = false
	now := time.Now()
	for _, reason := range []string{"expired_token", "access_denied", "no_copilot", "network", "local_expiry", "authorization_pending", "slow_down"} {
		w.device, w.code, w.verification, w.view = "fixture", "CODE", "synthetic", "device"
		w.interval = 5 * time.Second
		w.nextPoll, w.deviceExpiry = now, now.Add(time.Hour)
		w.render()
		if proc("IsWindowVisible", w.control(idBackToSignIn)) == 0 {
			t.Fatal("no visible keyboard-accessible exit")
		}
		if reason == "local_expiry" {
			w.deviceExpiry = now
			w.pollDevice(now)
		} else {
			e := event{path: "/api/poll", revision: w.stateRevision, value: map[string]any{"pending": reason == "authorization_pending" || reason == "slow_down", "reason": reason}}
			if reason == "network" {
				e.err = errors.New("synthetic")
			}
			w.accept(e)
		}
		if reason == "authorization_pending" || reason == "slow_down" {
			want := 5 * time.Second
			if reason == "slow_down" {
				want += 5 * time.Second
			}
			if w.device == "" || w.interval != want || !w.nextPoll.After(now) {
				t.Fatal("incorrect next poll", reason, w.interval)
			}
			w.command(idBackToSignIn)
			continue
		}
		if w.view != "idle" || w.notice == "" || w.device != "" || w.code != "" || w.verification != "" || proc("IsWindowVisible", w.control(idTokenView)) == 0 || proc("GetFocus") != w.control(idConnect) {
			t.Fatal("terminal login did not recover", reason, w.view, w.notice)
		}
		w.pollDevice(now.Add(time.Hour))
		if w.busy {
			t.Fatal("terminal login was replayed")
		}
	}
	w.device, w.view = "new fixture", "device"
	w.accept(event{path: "/api/poll", revision: w.stateRevision - 1, value: map[string]any{"reason": "access_denied"}})
	if w.device != "new fixture" {
		t.Fatal("old callback cleared the new login")
	}
}

func TestWorkBuddyCompatibilityUsesNativeTooltip(t *testing.T) {
	w := isolatedPaintWindow(t, 144)
	w.status["workbuddyEnabled"] = true
	w.status["workbuddyCompatibility"] = []any{
		map[string]any{"edition": "international", "version": "5.13.1", "reason": ""},
		map[string]any{"edition": "domestic", "version": "8.0.0", "reason": "custom_models_unavailable"},
	}
	w.render()
	const getToolCount = 0x400 + 13
	if w.providerTips[4].handle == 0 || proc("SendMessageW", w.providerTips[4].handle, getToolCount, 0, 0) != 3 {
		t.Fatal("tooltip missing from the row, switch or launcher")
	}
	var title [256]uint16
	proc("GetWindowTextW", w.control(idWorkBuddy), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if got := syscall.UTF16ToString(title[:]); !strings.Contains(got, "WorkBuddy 8.0.0 — Custom models unavailable") || strings.Contains(got, "5.13.1") || !w.bridgeLauncherEnabled(idOpenWorkBuddy) {
		t.Fatal("only the restricted edition should have a warning", got)
	}
	w.status["providers"] = map[string]any{"workbuddy": map[string]any{
		"phase": "failed", "reason": "model_format", "detail": "workbuddy_model_format",
	}}
	w.render()
	if label, _ := w.bridgeRowState(4); label != "Check models.json" || !strings.Contains(w.providerTips[4].hint, "left it unchanged") || w.bridgeLauncherEnabled(idOpenWorkBuddy) {
		t.Fatal("unrecognized settings must show the file-specific reason and disable launch", label)
	}
	w.view = "idle"
	w.render()
	if w.providerTips[4].handle != 0 {
		t.Fatal("stale compatibility tooltip after leaving connected view")
	}
}

func TestProviderFailureDetailUsesNativeTooltip(t *testing.T) {
	w := isolatedPaintWindow(t, 144)
	w.status["providers"] = map[string]any{"codex": map[string]any{
		"phase": "failed", "reason": "configuration_failed", "detail": "catalog_write",
	}}
	w.render()
	const getToolCount = 0x400 + 13
	if w.providerTips[1].handle == 0 || proc("SendMessageW", w.providerTips[1].handle, getToolCount, 0, 0) != 3 {
		t.Fatal("Codex failure detail tooltip is missing")
	}
	var title [512]uint16
	proc("GetWindowTextW", w.control(idCodex), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if !strings.Contains(syscall.UTF16ToString(title[:]), "The Codex model catalog could not be updated") {
		t.Fatal("Codex failure detail is missing from the accessible name")
	}
}
