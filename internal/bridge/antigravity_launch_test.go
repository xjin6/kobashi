package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAntigravityDesktopLauncherUsesManagedProfileBesidePersonalInstance(t *testing.T) {
	for _, platform := range []string{"windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			root := t.TempDir()
			managedHome := filepath.Join(root, "managed", "home")
			managedData := filepath.Join(root, "managed", "electron-data")
			winExe := filepath.Join(root, "AppData", "Local", "Programs", "antigravity", "Antigravity.exe")
			macApp := filepath.Join(root, "Applications", "Antigravity.app")
			macExe := filepath.Join(macApp, "Contents", "MacOS", "Antigravity")
			started, activated, starts := false, false, 0
			l := &desktopLauncher{Platform: platform, Home: root, AntigravityHome: managedHome, AntigravityData: managedData, Wait: func(context.Context) error { return nil },
				Exists: func(path string) bool {
					return path == winExe || path == filepath.Join(macApp, "Contents", "Info.plist") || path == macExe
				}}
			l.Start = func(_ context.Context, file string, args, env []string) error {
				starts++
				want := winExe
				if platform == "darwin" {
					want = macExe
				}
				if file != want || len(args) != 1 || args[0] != "--user-data-dir="+managedData {
					t.Fatal("managed launch target", file, args)
				}
				home, profile := false, false
				for _, value := range env {
					home = home || value == "HOME="+managedHome
					profile = profile || value == "KOBASHI_ANTIGRAVITY_PROFILE=1"
					if strings.HasPrefix(value, "AGY_LLM_GATEWAY_") || strings.HasPrefix(value, "GEMINI_API_KEY=") {
						t.Fatal("ambient gateway credentials leaked", value)
					}
				}
				if !home || !profile {
					t.Fatal("managed environment missing", env)
				}
				started = true
				return nil
			}
			l.Run = func(_ context.Context, file string, args, env []string) (string, error) {
				if strings.Contains(file, "plutil") {
					return `{"CFBundleExecutable":"Antigravity"}`, nil
				}
				if file == "/bin/ps" {
					text := macExe + "\n" // personal instance: no managed argument
					if started {
						text += macExe + " --user-data-dir=" + managedData + "\n"
					}
					return text, nil
				}
				if len(args) > 0 && args[len(args)-1] == windowsAntigravityProcesses {
					rows := []object{{"pid": 41, "executable": winExe, "commandLine": winExe}}
					if started {
						rows = append(rows, object{"pid": 42, "executable": winExe, "commandLine": `"` + winExe + `" "--user-data-dir=` + managedData + `"`})
					}
					return string(jsonBytes(rows)), nil
				}
				if len(args) > 0 && args[len(args)-1] == windowsCodexActivate {
					for _, value := range env {
						if strings.HasPrefix(value, "KOBASHI_CODEX_LAUNCH_TARGET=") && strings.Contains(value, `"pid":42`) {
							activated = true
						}
					}
					return "", nil
				}
				return "", errors.New("unexpected launch operation")
			}
			first, err := l.openAntigravity(context.Background())
			if err != nil || first["state"] != "opened" || first["profile"] != "kobashi" || starts != 2 {
				t.Fatal(platform, first, err, starts)
			}
			second, err := l.openAntigravity(context.Background())
			if err != nil || second["state"] != "already_running" || second["profile"] != "kobashi" {
				t.Fatal(platform, second, err)
			}
			if starts != 3 {
				t.Fatal("same-profile activation did not use Electron's second-instance path", starts)
			}
			if platform == "windows" && !activated {
				t.Fatal("managed Windows window was not activated")
			}
		})
	}
}

// Opt-in Windows dual-profile check. It launches only a temporary managed
// Electron profile and waits for the tester to quit that profile normally.
// The personal Antigravity process, config, keychain and conversations are not
// read or changed. UI automation may inspect/quit the returned isolated window.
func TestAntigravityManagedDesktopInteractive(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("KOBASHI_ANTIGRAVITY_DESKTOP_TEST") != "1" {
		t.Skip("opt-in Windows managed Desktop check")
	}
	binary := os.Getenv("KOBASHI_ANTIGRAVITY_DESKTOP_BIN")
	source := os.Getenv("KOBASHI_ANTIGRAVITY_GATEWAY_CONFIG")
	if binary == "" || source == "" {
		t.Fatal("explicit Desktop binary and synthetic/managed gateway config are required")
	}
	config, _, err := antigravityReadConfig(source)
	if err != nil || config["gateway"] == nil || config["models"] == nil {
		t.Fatal("gateway fixture is unavailable", err)
	}
	root, err := os.MkdirTemp("", "kobashi-antigravity-desktop-")
	if err != nil {
		t.Fatal(err)
	}
	managedHome, managedData := filepath.Join(root, "home"), filepath.Join(root, "electron-data")
	if err = writeJSON(filepath.Join(managedHome, ".gemini", "config", "config.json"), object{"gateway": config["gateway"], "models": config["models"]}); err != nil {
		t.Fatal(err)
	}
	l := &desktopLauncher{Platform: "windows", Home: os.Getenv("USERPROFILE"), AntigravityHome: managedHome, AntigravityData: managedData,
		Run: boundedLaunch, Start: startDesktop, Exists: func(path string) bool { return sameWindowsExecutable(path, binary) }, Wait: waitLaunch}
	result, err := l.openAntigravity(context.Background())
	if err != nil || result["profile"] != "kobashi" {
		t.Fatal(result, err)
	}
	t.Logf("Managed Antigravity Desktop profile ready: %s", root)
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		rows, e := l.windowsJSON(context.Background(), windowsAntigravityProcesses)
		if e != nil {
			t.Fatal(e)
		}
		running := false
		for _, row := range rows {
			running = running || managedAntigravityRow(row, binary, managedData)
		}
		if !running {
			if err := os.RemoveAll(root); err != nil {
				t.Logf("isolated profile cleanup: %v", err)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("managed Antigravity profile was not quit within five minutes")
}

// Opt-in end-to-end Desktop probe using the caller-named account session and a
// temporary managed profile. The personal Desktop profile remains untouched.
func TestAntigravityManagedDesktopRealCopilotInteractive(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("KOBASHI_ANTIGRAVITY_DESKTOP_REAL") != "1" {
		t.Skip("opt-in Windows managed Desktop real-Copilot check")
	}
	binary, sessionPath := os.Getenv("KOBASHI_ANTIGRAVITY_DESKTOP_BIN"), os.Getenv("KOBASHI_ANTIGRAVITY_REAL_SESSION")
	if binary == "" || sessionPath == "" {
		t.Fatal("explicit Desktop binary and session paths are required")
	}
	data, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	var saved session
	if json.Unmarshal(data, &saved) != nil || saved.Token == "" {
		t.Fatal("explicit session has no GitHub account")
	}
	home, err := os.MkdirTemp("", "kobashi-antigravity-real-desktop-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(home); cleanupErr != nil {
			t.Logf("isolated profile cleanup deferred by an external file lock: %v", cleanupErr)
		}
	}()
	a, err := New(Options{Home: home, CodexHome: filepath.Join(home, ".codex"), Client: newHTTPClient()})
	if err != nil {
		t.Fatal(err)
	}
	a.state = session{Token: saved.Token, Antigravity: true}
	a.accountGeneration++
	a.models.setAccount(saved.Token)
	server := httptest.NewServer(http.HandlerFunc(a.antigravityGateway))
	defer server.Close()
	defer a.Stop()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	a.options.Ports.Antigravity, _ = strconv.Atoi(port)
	if err = a.injectAntigravity(a.ctx); err != nil {
		t.Fatal(err)
	}
	launcher := &desktopLauncher{Platform: "windows", Home: os.Getenv("USERPROFILE"), AntigravityHome: a.antigravityProfileHome(), AntigravityData: a.antigravityElectronData(), Run: boundedLaunch, Start: startDesktop, Exists: desktopExists, Wait: waitLaunch}
	result, err := launcher.openAntigravity(context.Background())
	if err != nil || result["profile"] != "kobashi" {
		t.Fatal(result, err)
	}
	t.Logf("Real-Copilot managed Desktop ready (gateway port %d)", a.options.Ports.Antigravity)
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		rows, e := launcher.windowsJSON(context.Background(), windowsAntigravityProcesses)
		if e != nil {
			t.Fatal(e)
		}
		running := false
		for _, row := range rows {
			running = running || managedAntigravityRow(row, binary, launcher.AntigravityData)
		}
		if !running {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("managed real-Copilot Antigravity was not quit within five minutes")
}
