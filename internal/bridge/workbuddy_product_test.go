package bridge

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the actual discovery routines with only a synthetic installation.
// macOS normally gets a converted plist from plutil. Supply that JSON directly.
func workbuddyProductFixture(t *testing.T, platform, edition string) (string, func() []workbuddyInstall) {
	t.Helper()
	home := t.TempDir()
	name, app, bundle := "WorkBuddy", "WorkBuddy.app", "com.tencent.workbuddy.mac"
	if edition == workbuddyInternational {
		name, app, bundle = "WorkBuddyAI", "WorkBuddy AI.app", "com.workbuddy.workbuddy-ai"
	}
	write := func(path, body string) {
		t.Helper()
		if err := writeAtomic(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	const version = "2035.4.1.12"
	if platform == "windows" {
		active := filepath.Join(home, "versions", version)
		write(filepath.Join(home, "activation.record"), "WB-ACTIVATION-1\n1\nhealthy\n"+version+"\n-\n0\n")
		write(filepath.Join(home, name+".exe"), "launcher")
		write(filepath.Join(active, name+"-app.exe"), "runtime")
		path := filepath.Join(active, "resources", "app.asar.unpacked", "cli", "product.json")
		return path, func() []workbuddyInstall {
			return windowsWorkBuddyInstalls(map[string][]string{edition: {home}})
		}
	}
	if runtime.GOOS == "windows" {
		t.Skip("macOS bundle validation requires executable permission bits")
	}
	contents := filepath.Join(home, "Applications", app, "Contents")
	executable := filepath.Join(contents, "MacOS", "Electron")
	write(executable, "runtime")
	if err := os.Chmod(executable, 0755); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(contents, "Info.plist")
	write(plist, `{"CFBundleIdentifier":"`+bundle+`","CFBundleExecutable":"Electron","CFBundleVersion":"`+version+`"}`)
	launcher := desktopLauncher{
		Home: home,
		Exists: func(path string) bool {
			return strings.HasPrefix(path, home+"/") && workbuddyPathExists(path)
		},
		Run: func(_ context.Context, file string, args, _ []string) (string, error) {
			if file != "/usr/bin/plutil" || args[len(args)-1] != plist {
				t.Fatalf("unexpected plist read %s %v", file, args)
			}
			data, err := os.ReadFile(plist)
			return string(data), err
		},
		WorkBuddyBundleCheck: macWorkBuddyBundleStatus,
	}
	path := filepath.Join(contents, "Resources", "app.asar.unpacked", "cli", "product.json")
	return path, func() []workbuddyInstall { return launcher.macWorkBuddyInstalls(t.Context()) }
}

func TestWorkBuddyUpgradeProductMetadata(t *testing.T) {
	for _, platform := range []string{"darwin", "windows"} {
		for _, edition := range []string{workbuddyDomestic, workbuddyInternational} {
			t.Run(platform+"/"+edition, func(t *testing.T) {
				path, discover := workbuddyProductFixture(t, platform, edition)
				folder, other := ".workbuddy", ".workbuddy-ai"
				if edition == workbuddyInternational {
					folder, other = other, folder
				}
				for _, tc := range []struct{ name, body, reason string }{
					{"absent", "", "not_configured"},
					{"unknown fields", `{"other":true}`, "not_configured"},
					{"enabled", "\ufeff" + `{"dataFolderName":"` + folder + `","productFeatures":{"CustomModelsJSON":true}}`, "not_configured"},
					{"disabled", `{"productFeatures":{"CustomModelsJSON":false}}`, "custom_models_unavailable"},
					{"wrong edition", `{"dataFolderName":"` + other + `","productFeatures":{"CustomModelsJSON":true}}`, "custom_models_unavailable"},
					{"malformed", `{"productFeatures":`, "not_verified"},
					{"invalid flag", `{"productFeatures":{"CustomModelsJSON":"false"}}`, "not_verified"},
					{"null", `null`, "not_verified"},
				} {
					if tc.body != "" {
						if err := writeAtomic(path, []byte(tc.body)); err != nil {
							t.Fatal(err)
						}
					}
					rows := discover()
					if len(rows) != 1 || rows[0].Edition != edition || rows[0].Version != "2035.4.1.12" ||
						rows[0].CanConfigure != (tc.reason == "not_configured") || rows[0].Reason != tc.reason {
						t.Fatalf("%s: unexpected discovery result %+v", tc.name, rows)
					}
				}
			})
		}
	}
}

func TestWorkBuddyUpgradeRejectsRedirectedProductMetadata(t *testing.T) {
	for _, redirect := range []string{"cli", "product.json"} {
		t.Run(redirect, func(t *testing.T) {
			path, discover := workbuddyProductFixture(t, "windows", workbuddyInternational)
			target := t.TempDir()
			file := filepath.Join(target, "product.json")
			if err := writeAtomic(file, []byte(`{"productFeatures":{"CustomModelsJSON":true}}`)); err != nil {
				t.Fatal(err)
			}
			if redirect == "cli" {
				path = filepath.Dir(path)
			} else {
				target = file
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Skipf("cannot create symlink: %v", err)
			}
			if rows := discover(); len(rows) != 1 || rows[0].CanConfigure || rows[0].Reason != "not_verified" {
				t.Fatalf("redirected metadata accepted: %+v", rows)
			}
		})
	}
}

func TestWorkBuddyUpgradeCapabilityRestrictionProtectsSharedProfile(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	_, domestic := workbuddyProductFixture(t, "windows", workbuddyDomestic)
	manifest, second := workbuddyProductFixture(t, "windows", workbuddyDomestic)
	_, international := workbuddyProductFixture(t, "windows", workbuddyInternational)
	apply := func(id string, both bool) error {
		entries := []object{workbuddyTestEntry(id, a.workbuddyGatewayURL(), "synthetic")}
		return a.updateWorkBuddyForInstalls(t.Context(), entries, func(context.Context) []workbuddyInstall {
			rows := append(domestic(), second()...)
			if both {
				rows = append(rows, international()...)
			}
			return rows
		})
	}
	if err := apply("original", false); err != nil {
		t.Fatal(err)
	}
	models := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	original, err := os.ReadFile(models)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(manifest, []byte(`{"productFeatures":{"CustomModelsJSON":false}}`)); err != nil {
		t.Fatal(err)
	}
	if err := apply("changed", false); !errors.Is(err, errWorkBuddyCustomModels) {
		t.Fatalf("one copy authorized a disabled shared profile: %v", err)
	}
	if err := apply("changed", true); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(models); err != nil || !bytes.Equal(original, got) {
		t.Fatalf("disabled edition's configuration changed: %v", err)
	}
	rows := a.workbuddyCompatibilitySnapshot()
	if len(rows) != 3 {
		t.Fatalf("unexpected installation count: %+v", rows)
	}
	for _, row := range rows {
		if row.Edition == workbuddyDomestic {
			if row.CanConfigure || row.CanLaunch || !row.CanRestore || row.Reason != "custom_models_unavailable" {
				t.Fatalf("disabled copy lost protection or recovery: %+v", row)
			}
		} else if !row.CanConfigure || !row.CanLaunch || !row.CanRestore {
			t.Fatalf("independent edition blocked: %+v", row)
		}
	}
}
