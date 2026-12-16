package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkBuddySharedProfileCannotBeAuthorizedByOldCopy(t *testing.T) {
	home := t.TempDir()
	journal := &workbuddyConfigJournal{Version: 3, Targets: map[string]workbuddyTargetJournal{
		workbuddyInternational: {Path: filepath.Join(home, ".workbuddy-ai", "models.json")},
		workbuddyDomestic:      {Path: filepath.Join(home, ".workbuddy", "models.json")},
	}}
	windowsRoots := map[string][]string{}
	for _, spec := range []struct{ edition, name, version string }{
		{workbuddyInternational, "WorkBuddyAI", "5.12.3"},
		{workbuddyInternational, "WorkBuddyAI", "5.13.1"},
		{workbuddyDomestic, "WorkBuddy", "5.12.3"},
	} {
		root := t.TempDir()
		windowsRoots[spec.edition] = append(windowsRoots[spec.edition], root)
		for path, body := range map[string]string{
			filepath.Join(root, spec.name+".exe"):                               "launcher",
			filepath.Join(root, "activation.record"):                            "WB-ACTIVATION-1\n1\nhealthy\n" + spec.version + "\n-\n0\n",
			filepath.Join(root, "versions", spec.version, spec.name+"-app.exe"): "runtime",
		} {
			if err := writeAtomic(path, []byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	mac := desktopLauncher{Home: "/isolated", Exists: func(path string) bool {
		return strings.HasPrefix(path, "/Applications/") || strings.HasPrefix(path, "/isolated/Applications/WorkBuddy AI.app/")
	}, Run: func(_ context.Context, file string, args, _ []string) (string, error) {
		path := filepath.ToSlash(args[len(args)-1])
		if strings.HasPrefix(path, "/isolated/") {
			return `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron","CFBundleShortVersionString":"5.13.1"}`, nil
		}
		if strings.Contains(path, "WorkBuddy AI.app") {
			return `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron","CFBundleShortVersionString":"5.12.3"}`, nil
		}
		return `{"CFBundleIdentifier":"com.tencent.workbuddy.mac","CFBundleExecutable":"Electron","CFBundleShortVersionString":"5.12.3"}`, nil
	}}
	for platform, installs := range map[string][]workbuddyInstall{
		"mac": mac.macWorkBuddyInstalls(t.Context()), "windows": windowsWorkBuddyInstalls(windowsRoots),
	} {
		rows := workbuddyProfileCapabilities(installs, journal, home, "")
		if len(rows) != 3 || rows[0].CanLaunch || rows[0].CanConfigure || !rows[0].CanRestore ||
			rows[1].CanLaunch || rows[1].CanConfigure || rows[1].Reason != "unsupported_version" ||
			!rows[2].CanLaunch || !rows[2].CanConfigure {
			t.Errorf("%s shared profile permitted an unverified upgrade or blocked the independent edition: %+v", platform, rows)
		}
	}
	// An inactive installation with only a launcher and an obsolete record
	// does not consume the shared profile.
	root := windowsRoots[workbuddyInternational][1]
	if err := os.Remove(filepath.Join(root, "versions", "5.13.1", "WorkBuddyAI-app.exe")); err != nil {
		t.Fatal(err)
	}
	rows := workbuddyProfileCapabilities(windowsWorkBuddyInstalls(windowsRoots), journal, home, "")
	if !rows[0].CanConfigure || !rows[0].CanLaunch {
		t.Fatal("an obsolete activation record disabled the verified installation")
	}
}

func configuredMacWorkBuddy(l *desktopLauncher, edition string) func(context.Context) ([]workbuddyInstall, error) {
	return func(ctx context.Context) ([]workbuddyInstall, error) {
		dir := ".workbuddy-ai"
		if edition == workbuddyDomestic {
			dir = ".workbuddy"
		}
		journal := &workbuddyConfigJournal{Version: 3, Targets: map[string]workbuddyTargetJournal{edition: {Path: filepath.Join(l.Home, dir, "models.json")}}}
		return workbuddyProfileCapabilities(l.macWorkBuddyInstalls(ctx), journal, l.Home, ""), nil
	}
}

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
				return `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron","CFBundleShortVersionString":"5.12.3"}`, nil
			case "/usr/bin/lsappinfo":
				if args[0] == "info" {
					return `"LSBundlePath"="/Applications/WorkBuddy AI.app"`, nil
				}
				return "ASN:0x0-0x123:", nil
			case "/usr/bin/open":
				opened = true
				if len(args) != 1 || args[0] != "/Applications/WorkBuddy AI.app" {
					t.Fatalf("launcher used an unverified bundle: %#v", args)
				}
				return "", nil
			default:
				return "", errors.New("unexpected command")
			}
		},
	}
	launcher.WorkBuddyCandidates = configuredMacWorkBuddy(launcher, workbuddyInternational)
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
				return `{"CFBundleIdentifier":"com.tencent.workbuddy.mac","CFBundleExecutable":"Electron","CFBundleShortVersionString":"5.12.3"}`, nil
			case "/usr/bin/lsappinfo":
				return "", nil
			case "/usr/bin/open":
				opened = true
				if len(args) != 1 || args[0] != "/Applications/WorkBuddy.app" {
					t.Fatalf("launcher used an unverified domestic bundle: %#v", args)
				}
				return "", nil
			default:
				return "", errors.New("unexpected command")
			}
		},
	}
	launcher.WorkBuddyCandidates = configuredMacWorkBuddy(launcher, workbuddyDomestic)
	launcher.Wait = func(context.Context) error {
		launcher.Run = func(_ context.Context, file string, args, _ []string) (string, error) {
			if file == "/usr/bin/lsappinfo" {
				if args[0] == "info" {
					return `"LSBundlePath"="/Applications/WorkBuddy.app"`, nil
				}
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
		WorkBuddyCandidates: func(context.Context) ([]workbuddyInstall, error) {
			return []workbuddyInstall{
				{Edition: workbuddyDomestic, Root: "D:/Reviewed", Version: workbuddyReviewedVersion, CanLaunch: true},
				{Edition: workbuddyInternational, Root: "D:/Unconfigured", Version: workbuddyReviewedVersion},
			}, nil
		},
		Run: func(_ context.Context, file string, args, env []string) (string, error) {
			if !contains(env, `KOBASHI_WORKBUDDY_TARGETS={"domestic":["D:/Reviewed"]}`) {
				t.Fatal("unconfigured edition was included or the alternate drive disappeared")
			}
			if file != "powershell.exe" || len(args) < 5 {
				t.Fatalf("unexpected Windows launcher: %s %#v", file, args)
			}
			script := args[len(args)-1]
			for _, required := range []string{"WorkBuddyAI.exe", "WorkBuddyAI-app.exe", "WorkBuddy.exe", "WorkBuddy-app.exe", "KOBASHI_WORKBUDDY_TARGETS", "activation.record", "WB-ACTIVATION-1", "healthy", "5.12.3", "PlainInstallItem", "ReparsePoint", "GetTopWindow", "SetForegroundWindow", "GetForegroundWindow", "launch_failed"} {
				if !strings.Contains(script, required) {
					t.Fatalf("Windows launcher missing %s", required)
				}
			}
			if strings.Contains(script, "Stop-Process") || strings.Contains(script, "taskkill") {
				t.Fatal("Windows launcher can stop the user's WorkBuddy")
			}
			for _, check := range []string{"-cne 'healthy'", "-cne 'WB-ACTIVATION-1'", "ReviewedWorkBuddyApp $selected.App.Spec $selected.App.Root", "ReviewedWorkBuddyApp $candidate.Spec $candidate.Root"} {
				if !strings.Contains(script, check) {
					t.Errorf("Windows launcher did not revalidate the active version: %s", check)
				}
			}
			return "opened", nil
		},
	}
	result, err := launcher.openWorkBuddy(context.Background())
	if err != nil || result["state"] != "opened" {
		t.Fatalf("Windows WorkBuddy launcher: %#v, %v", result, err)
	}
}

func TestWorkBuddyMixedInstallAndRunningUnverifiedCopy(t *testing.T) {
	for _, version := range []string{"5.13.1", "5.12.3", ""} {
		l := &desktopLauncher{Platform: "darwin", Home: "/isolated", Exists: func(path string) bool { return strings.HasPrefix(path, "/Applications/") }, Wait: func(context.Context) error { return nil }}
		opened := false
		l.Run = func(ctx context.Context, file string, args, env []string) (string, error) {
			switch file {
			case "/usr/bin/plutil":
				if strings.Contains(args[len(args)-1], "WorkBuddy AI") {
					return `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron","CFBundleShortVersionString":"` + version + `"}`, nil
				}
				return `{"CFBundleIdentifier":"com.tencent.workbuddy.mac","CFBundleExecutable":"Electron","CFBundleShortVersionString":"5.12.3"}`, nil
			case "/usr/bin/lsappinfo":
				if args[0] == "info" {
					return `"LSBundlePath"="/Applications/WorkBuddy.app"`, nil
				}
				if args[len(args)-1] != "com.tencent.workbuddy.mac" {
					t.Fatal("running unconfigured edition queried")
				}
				return "ASN:0x0-0x123:", nil
			case "/usr/bin/open":
				if len(args) != 1 || args[0] != "/Applications/WorkBuddy.app" {
					t.Fatal(args)
				}
				opened = true
				return "", nil
			}
			return "", errors.New("unexpected command")
		}
		l.WorkBuddyCandidates = configuredMacWorkBuddy(l, workbuddyDomestic)
		if _, err := l.openWorkBuddy(t.Context()); err != nil || !opened {
			t.Fatal(err, opened)
		}
	}
}

func TestWorkBuddyCompatibilitySnapshotDoesNotPublishPaths(t *testing.T) {
	a := testApp(t, nil)
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	t.Setenv("CODEBUDDY_CONFIG_DIR", "")
	home := a.options.Home
	installs := []workbuddyInstall{workbuddyIdentity(workbuddyDomestic, "D:/private-root", "5.13.1", true), workbuddyIdentity(workbuddyInternational, "D:/private-other", "5.12.3", true)}
	journal := &workbuddyConfigJournal{Version: 3, Targets: map[string]workbuddyTargetJournal{workbuddyDomestic: {Path: filepath.Join(home, ".workbuddy", "models.json")}}}
	a.setWorkBuddyCompatibility(installs, journal)
	first := a.workbuddyCompatibilitySnapshot()
	if len(first) != 2 || first[0].Reason != "unsupported_version" || first[0].CanConfigure || first[0].CanLaunch || !first[0].CanRestore || !first[1].CanConfigure || first[1].CanLaunch {
		t.Fatal(first)
	}
	first[0].Version = "edited"
	status := controlCall(a, "/api/status", nil)
	if text := status.Body.String(); strings.Contains(text, "private-root") || strings.Contains(text, "private-other") || !strings.Contains(text, "5.13.1") {
		t.Fatal("status exposed internal data or reread installation state")
	}
	explicit := filepath.Join(home, "custom")
	custom := &workbuddyConfigJournal{Version: 3, Targets: map[string]workbuddyTargetJournal{workbuddyCustom: {Path: filepath.Join(explicit, "models.json")}}}
	rows := workbuddyProfileCapabilities(installs, custom, home, explicit)
	if len(rows) != 3 || rows[0].CanLaunch || rows[1].CanLaunch || rows[2].CanLaunch || !rows[2].CanConfigure || !rows[2].CanRestore {
		t.Fatalf("explicit dir expanded launch eligibility %+v", rows)
	}
}
