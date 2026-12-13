package bridge

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWorkBuddyMacLauncherUsesVerifiedInternationalBundleIdentity(t *testing.T) {
	var opened bool
	launcher := &desktopLauncher{
		Platform: "darwin",
		Home:     "/isolated-home",
		Exists: func(path string) bool {
			return strings.HasPrefix(path, "/Applications/WorkBuddy AI.app/Contents/")
		},
		Wait: func(context.Context) error { return nil },
		Run: func(_ context.Context, file string, args, _ []string) (string, error) {
			switch file {
			case "/usr/bin/plutil":
				return `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron"}`, nil
			case "/usr/bin/lsappinfo":
				return "ASN:0x0-0x123:", nil
			case "/usr/bin/open":
				opened = true
				if len(args) != 2 || args[0] != "-b" || args[1] != "com.workbuddy.workbuddy-ai" {
					t.Fatalf("launcher used an unverified bundle: %#v", args)
				}
				return "", nil
			default:
				return "", errors.New("unexpected command")
			}
		},
	}
	result, err := launcher.openWorkBuddy(context.Background())
	if err != nil || result["state"] != "already_running" || !opened {
		t.Fatalf("macOS WorkBuddy launcher: %#v, %v, opened=%v", result, err, opened)
	}
}

func TestWorkBuddyMacLauncherSupportsVerifiedDomesticBundleIdentity(t *testing.T) {
	var opened bool
	launcher := &desktopLauncher{
		Platform: "darwin",
		Home:     "/isolated-home",
		Exists: func(path string) bool {
			return strings.HasPrefix(path, "/Applications/WorkBuddy.app/Contents/")
		},
		Wait: func(context.Context) error { return nil },
		Run: func(_ context.Context, file string, args, _ []string) (string, error) {
			switch file {
			case "/usr/bin/plutil":
				return `{"CFBundleIdentifier":"com.tencent.workbuddy.mac","CFBundleExecutable":"Electron"}`, nil
			case "/usr/bin/lsappinfo":
				return "", nil
			case "/usr/bin/open":
				opened = true
				if len(args) != 2 || args[0] != "-b" || args[1] != "com.tencent.workbuddy.mac" {
					t.Fatalf("launcher used an unverified domestic bundle: %#v", args)
				}
				return "", nil
			default:
				return "", errors.New("unexpected command")
			}
		},
	}
	launcher.Wait = func(context.Context) error {
		launcher.Run = func(_ context.Context, file string, args, _ []string) (string, error) {
			if file == "/usr/bin/lsappinfo" {
				return "ASN:0x0-0x456:", nil
			}
			return "", errors.New("unexpected command after open")
		}
		return nil
	}
	result, err := launcher.openWorkBuddy(context.Background())
	if err != nil || result["state"] != "opened" || !opened {
		t.Fatalf("macOS domestic WorkBuddy launcher: %#v, %v, opened=%v", result, err, opened)
	}
}

func TestWorkBuddyWindowsLauncherUsesBoundedKnownExecutableScript(t *testing.T) {
	launcher := &desktopLauncher{
		Platform: "windows",
		Run: func(_ context.Context, file string, args, _ []string) (string, error) {
			if file != "powershell.exe" || len(args) < 5 {
				t.Fatalf("unexpected Windows launcher: %s %#v", file, args)
			}
			script := args[len(args)-1]
			for _, required := range []string{"WorkBuddyAI.exe", "WorkBuddyAI-app.exe", "WorkBuddy.exe", "WorkBuddy-app.exe", "InstallLocation", "HKEY_CURRENT_USER", "HKEY_LOCAL_MACHINE", "activation.record", "WB-ACTIVATION-1", "healthy", "5.12.3", "PlainInstallItem", "ReparsePoint", "GetTopWindow", "SetForegroundWindow", "GetForegroundWindow", "launch_failed"} {
				if !strings.Contains(script, required) {
					t.Fatalf("Windows launcher missing %s", required)
				}
			}
			if strings.Contains(script, "Stop-Process") || strings.Contains(script, "taskkill") {
				t.Fatal("Windows launcher can stop the user's WorkBuddy")
			}
			return "opened", nil
		},
	}
	result, err := launcher.openWorkBuddy(context.Background())
	if err != nil || result["state"] != "opened" {
		t.Fatalf("Windows WorkBuddy launcher: %#v, %v", result, err)
	}
}
