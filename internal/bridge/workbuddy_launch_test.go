package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkBuddyUpgradeMixedVersionsShareConfiguredProfile(t *testing.T) {
	home := t.TempDir()
	journal := &workbuddyConfigJournal{Version: 3, Targets: map[string]workbuddyTargetJournal{
		workbuddyInternational: {Path: filepath.Join(home, ".workbuddy-ai", "models.json")},
		workbuddyDomestic:      {Path: filepath.Join(home, ".workbuddy", "models.json")},
	}}
	windowsRoots := map[string][]string{}
	for _, spec := range []struct{ edition, name, version string }{
		{workbuddyInternational, "WorkBuddyAI", "5.12.3"},
		{workbuddyInternational, "WorkBuddyAI", "5.13.1"},
		{workbuddyDomestic, "WorkBuddy", "97.4.0"},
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
		return `{"CFBundleIdentifier":"com.tencent.workbuddy.mac","CFBundleExecutable":"Electron","CFBundleShortVersionString":"97.4.0"}`, nil
	}}
	for platform, installs := range map[string][]workbuddyInstall{
		"mac": mac.macWorkBuddyInstalls(t.Context()), "windows": windowsWorkBuddyInstalls(windowsRoots),
	} {
		rows := workbuddyProfileCapabilities(installs, journal, home, "")
		if len(rows) != 3 || rows[0].Version != "5.12.3" || rows[1].Version != "5.13.1" || rows[2].Version != "97.4.0" {
			t.Fatalf("%s lost an installed version: %+v", platform, rows)
		}
		for _, row := range rows {
			if !row.CanLaunch || !row.CanConfigure || !row.CanRestore || row.Reason != "" {
				t.Errorf("%s blocked a healthy configured installation: %+v", platform, row)
			}
		}
	}
	// An inactive installation with only a launcher and an obsolete record
	// does not consume the shared profile.
	root := windowsRoots[workbuddyInternational][1]
	if err := os.Remove(filepath.Join(root, "versions", "5.13.1", "WorkBuddyAI-app.exe")); err != nil {
		t.Fatal(err)
	}
	rows := workbuddyProfileCapabilities(windowsWorkBuddyInstalls(windowsRoots), journal, home, "")
	if !rows[0].CanConfigure || !rows[0].CanLaunch || rows[1].CanConfigure || rows[1].CanLaunch {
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

func workbuddyRunningInfo(root, executable, version string) string {
	return `"LSBundlePath"="` + root + `"
"CFBundleExecutablePath"="` + root + `/Contents/MacOS/` + executable + `"
"CFBundleShortVersionString"="` + version + `"`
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
				return `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron","CFBundleShortVersionString":"17.2.0 (Build 234)","CFBundleVersion":"234"}`, nil
			case "/usr/bin/lsappinfo":
				if args[0] == "info" {
					return workbuddyRunningInfo("/Applications/WorkBuddy AI.app", "Electron", "17.2.0 (Build 234)"), nil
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
				return `{"CFBundleIdentifier":"com.tencent.workbuddy.mac","CFBundleExecutable":"Electron","CFBundleVersion":"18402"}`, nil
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
					return `"LSBundlePath"="/Applications/WorkBuddy.app"
"CFBundleExecutablePath"="/Applications/WorkBuddy.app/Contents/MacOS/Electron"
"CFBundleShortVersionString"=[ NULL ]
"CFBundleVersion"="18402"`, nil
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

func TestWorkBuddyUpgradeMacLaunchSnapshot(t *testing.T) {
	const root = "/Applications/WorkBuddy AI.app"
	const initial = `{"CFBundleIdentifier":"com.workbuddy.workbuddy-ai","CFBundleExecutable":"Electron","CFBundleShortVersionString":"9.0.1","CFBundleVersion":"9080"}`
	for _, tc := range []struct{ name, replacement, running string }{
		{"version changed", strings.Replace(initial, "9.0.1", "10.0.0", 1), ""},
		{"build changed", strings.Replace(initial, "9080", "9081", 1), ""},
		{"bundle changed", strings.Replace(initial, "com.workbuddy.workbuddy-ai", "com.tencent.workbuddy.mac", 1), ""},
		{"executable changed", strings.Replace(initial, "Electron", "Other", 1), ""},
		{"metadata missing", "{}", ""},
		{"old process", initial, workbuddyRunningInfo(root, "Electron", "8.0.1")},
		{"old build", initial, workbuddyRunningInfo(root, "Electron", "9.0.1") + "\n" + `"CFBundleVersion"="9079"`},
		{"other copy", initial, workbuddyRunningInfo("/isolated/Applications/WorkBuddy AI.app", "Electron", "9.0.1")},
		{"wrong process", initial, workbuddyRunningInfo(root, "Other", "9.0.1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := initial
			l := &desktopLauncher{Platform: "darwin", Home: "/isolated", pending: map[string]*launchOperation{},
				Exists: func(path string) bool { return strings.HasPrefix(path, root+"/Contents/") },
				Run: func(_ context.Context, file string, args, _ []string) (string, error) {
					switch file {
					case "/usr/bin/plutil":
						return current, nil
					case "/usr/bin/lsappinfo":
						current = tc.replacement
						if args[0] == "info" {
							return tc.running, nil
						}
						if tc.running != "" {
							return "ASN:0x0-0x123:", nil
						}
						return "", nil
					}
					t.Fatalf("unverified installation was opened with %q", file)
					return "", nil
				},
			}
			l.WorkBuddyCandidates = configuredMacWorkBuddy(l, workbuddyInternational)
			if _, err := l.open(t.Context(), "workbuddy"); err == nil || err.Error() != "workbuddy_install_pending" {
				t.Fatalf("unexpected state after in-flight update: %v", err)
			}
		})
	}
}

func TestWorkBuddyUpgradeLaunchRequiresConfiguredTarget(t *testing.T) {
	for _, platform := range []string{"darwin", "windows"} {
		for reason, want := range map[string]string{
			"custom_models_unavailable": "workbuddy_custom_models_unavailable",
			"not_verified":              "workbuddy_install_pending",
			"not_configured":            "desktop_not_found",
			"explicit_profile":          "desktop_not_found",
		} {
			l := &desktopLauncher{
				Platform: platform, pending: map[string]*launchOperation{},
				WorkBuddyCandidates: func(context.Context) ([]workbuddyInstall, error) {
					return []workbuddyInstall{{Edition: workbuddyDomestic, Reason: reason, Version: "9.9.9", Root: "ignored", CanRestore: true}}, nil
				},
				Run: func(context.Context, string, []string, []string) (string, error) {
					t.Fatal("non-launchable target reached the operating system")
					return "", nil
				},
			}
			if _, err := l.open(t.Context(), "workbuddy"); err == nil || err.Error() != want {
				t.Errorf("%s %s: got %v, want %s", platform, reason, err, want)
			}
		}
	}
}

func TestWorkBuddyWindowsLauncherUsesBoundedKnownExecutableScript(t *testing.T) {
	launcher := &desktopLauncher{
		Platform: "windows",
		WorkBuddyCandidates: func(context.Context) ([]workbuddyInstall, error) {
			return []workbuddyInstall{
				{Edition: workbuddyDomestic, Root: "D:/Configured", Version: "20.4.0", CanLaunch: true},
				{Edition: workbuddyInternational, Root: "D:/Unconfigured", Version: "5.12.3"},
			}, nil
		},
		Run: func(_ context.Context, file string, args, env []string) (string, error) {
			if !contains(env, `KOBASHI_WORKBUDDY_TARGETS={"domestic":[{"root":"D:/Configured","version":"20.4.0"}]}`) {
				t.Fatal("unconfigured edition was included or the alternate drive disappeared")
			}
			if file != "powershell.exe" || len(args) < 5 {
				t.Fatalf("unexpected Windows launcher: %s %#v", file, args)
			}
			script := args[len(args)-1]
			for _, required := range []string{"WorkBuddyAI.exe", "WorkBuddyAI-app.exe", "WorkBuddy.exe", "WorkBuddy-app.exe", "KOBASHI_WORKBUDDY_TARGETS", "activation.record", "WB-ACTIVATION-1", "healthy", workbuddyVersionText.String(), "PlainInstallItem", "ReparsePoint", "GetTopWindow", "SetForegroundWindow", "GetForegroundWindow", "launch_failed"} {
				if !strings.Contains(script, required) {
					t.Fatalf("Windows launcher missing %s", required)
				}
			}
			if strings.Contains(script, "Stop-Process") || strings.Contains(script, "taskkill") {
				t.Fatal("Windows launcher can stop the user's WorkBuddy")
			}
			for _, check := range []string{"-cne 'healthy'", "-cne 'WB-ACTIVATION-1'", "ActiveWorkBuddyApp $selected.App.Spec $selected.App.Target", "ActiveWorkBuddyApp $candidate.Spec $candidate.Target", "workbuddy_install_pending"} {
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
					return workbuddyRunningInfo("/Applications/WorkBuddy.app", "Electron", "5.12.3"), nil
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
	if len(first) != 2 || first[0].Reason != "" || !first[0].CanConfigure || !first[0].CanLaunch || !first[0].CanRestore || !first[1].CanConfigure || first[1].CanLaunch {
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
