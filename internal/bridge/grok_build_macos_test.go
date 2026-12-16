package bridge

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func macGrokBuildFixture(t *testing.T) (*desktopLauncher, string) {
	t.Helper()
	home := t.TempDir()
	if runtime.GOOS == "darwin" {
		// Product IPC paths must fit sockaddr_un even with a long test name.
		short, err := os.MkdirTemp("/tmp", "kb-grok-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(short) })
		home = short
	}
	app := filepath.Join(home, "Applications", "Grok Build.app")
	executable := filepath.Join(app, "Contents", "MacOS", "Cursor")
	if err := writeAtomic(executable, []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(filepath.Join(app, "Contents", "Info.plist"), []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	product := object{"nameDisplay": "Grok Build", "displayBrand": "grok-build", "applicationName": "cursor", "darwinBundleIdentifier": macGrokBuildBundle, "version": macGrokBuildVersion, "commit": macGrokBuildCommit}
	if err := writeJSON(filepath.Join(app, "Contents", "Resources", "app", "product.json"), product); err != nil {
		t.Fatal(err)
	}
	l := &desktopLauncher{Platform: "darwin", Home: home, Exists: func(p string) bool { return strings.HasPrefix(p, home+string(filepath.Separator)) && desktopExists(p) }, Ready: func() bool { return true }, Wait: func(context.Context) error { return nil }, pending: map[string]*launchOperation{}}
	return l, app
}

func TestMacGrokBuildLauncherKeepsPersonalCursorSeparate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("verifies macOS IPC socket ownership")
	}
	if _, err := os.Lstat(macGrokBuildEnterpriseConfig); !errors.Is(err, os.ErrNotExist) {
		t.Skip("site-wide Grok Build policy takes precedence")
	}
	l, app := macGrokBuildFixture(t)
	root := filepath.Join(l.Home, ".kobashi", "grok-build-desktop")
	data := filepath.Join(root, "mac-user-data")
	config := filepath.Join(root, "private-inference.toml")
	l.PrepareGrokBuild = func(context.Context) (string, string, string, error) {
		return root, config, "test-key", writeAtomic(config, []byte("# fixture"))
	}
	t.Setenv("VSCODE_APPDATA", "/personal")
	t.Setenv("CURSOR_PRIVATE_INFERENCE_BASE_URL", "https://example.invalid/personal")
	t.Setenv("PERSONAL_SECRET", "private")
	starts, focus := 0, 0
	l.Start = func(_ context.Context, file string, args, env []string) error {
		starts++
		if file != filepath.Join(app, "Contents", "MacOS", "Cursor") || !contains(args, "--user-data-dir="+data) || !contains(args, "--extensions-dir="+filepath.Join(root, "mac-extensions")) {
			t.Fatal("did not launch verified executable in an isolated profile")
		}
		home := filepath.Join(root, "mac-home")
		for _, kv := range []string{"HOME=" + home, "CFFIXED_USER_HOME=" + home, "USERPROFILE=" + home, "VSCODE_CLI=1", "CURSOR_PRIVATE_INFERENCE_CONFIG=" + config, grokBuildGatewayKeyEnv + "=test-key"} {
			if !contains(env, kv) {
				t.Fatalf("missing environment entry %v", strings.Split(kv, "=")[0])
			}
		}
		for _, kv := range env {
			if strings.HasPrefix(kv, "VSCODE_APPDATA=") || strings.HasPrefix(kv, "CURSOR_PRIVATE_INFERENCE_BASE_URL=") || strings.HasPrefix(kv, "PERSONAL_SECRET=") {
				t.Fatal("personal environment inherited")
			}
		}
		listener, err := net.Listen("unix", filepath.Join(data, macGrokBuildVersion[:4]+"-main.sock"))
		if err != nil {
			return err
		}
		t.Cleanup(func() { listener.Close() })
		return writeAtomic(filepath.Join(data, "code.lock"), []byte("238"))
	}
	l.Run = func(_ context.Context, file string, args, env []string) (string, error) {
		switch file {
		case "/usr/bin/plutil":
			return string(jsonBytes(object{"CFBundleExecutable": "Cursor", "CFBundleShortVersionString": macGrokBuildVersion, "CFBundleIdentifier": macGrokBuildBundle})), nil
		case "/usr/bin/codesign":
			if !contains(args, "-R="+macGrokBuildSignature) || !contains(args, "--strict") {
				t.Fatal("signature requirement missing")
			}
			return "", nil
		case "/usr/sbin/lsof":
			if !contains(args, "238") {
				return "", errors.New("stale PID")
			}
			return "n" + filepath.Join(data, macGrokBuildVersion[:4]+"-main.sock"), nil
		case "/usr/bin/osascript":
			exe, err := filepath.EvalSymlinks(filepath.Join(app, "Contents", "MacOS", "Cursor"))
			if err != nil || args[len(args)-3] != "238" || args[len(args)-1] != exe {
				t.Fatal("activation was not restricted to the verified process")
			}
			focus++
			return "activated", nil
		}
		return "", errors.New("unexpected command")
	}
	if err := writeAtomic(filepath.Join(data, "code.lock"), []byte("123")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"opened", "already_running"} {
		got, err := l.open(t.Context(), "grok")
		if err != nil || got["state"] != want || got["profile"] != "kobashi" {
			t.Fatal(got, err)
		}
	}
	if starts != 1 || focus != 2 {
		t.Fatal("failed to reuse own window", starts, focus)
	}
	// A same-path replacement while refreshing the catalog invalidates the
	// previous launch approval, even when the managed window is still open.
	prepare := l.PrepareGrokBuild
	l.PrepareGrokBuild = func(ctx context.Context) (string, string, string, error) {
		if err := writeAtomic(filepath.Join(app, "Contents", "MacOS", "Cursor"), []byte("updated")); err != nil {
			t.Fatal(err)
		}
		return prepare(ctx)
	}
	if _, err := l.open(t.Context(), "grok"); err == nil || err.Error() != "launch_failed" || starts != 1 || focus != 2 {
		t.Fatal("reused stale approval", err, starts, focus)
	}
}

func TestMacGrokBuildRejectsUnreviewedIdentities(t *testing.T) {
	const current, next = macGrokBuildVersion, "3.33.39"
	for _, tc := range []struct {
		name, brand, bundleVersion, productVersion, commit string
		signed                                             bool
		want                                               string
	}{
		{"signature", "Grok Build", current, current, macGrokBuildCommit, false, "desktop_not_found"},
		{"brand", "Cursor", current, current, macGrokBuildCommit, true, "desktop_not_found"},
		{"commit", "Grok Build", current, current, "other", true, "grok_build_unreviewed"},
		{"version", "Grok Build", next, current, macGrokBuildCommit, true, "grok_build_unreviewed"},
		{"product_version", "Grok Build", current, next, macGrokBuildCommit, true, "grok_build_unreviewed"},
		{"update", "Grok Build", next, next, "other", true, "grok_build_unreviewed"},
		{"unsigned_update", "Grok Build", next, next, "other", false, "desktop_not_found"},
		{"cursor_update", "Cursor", next, next, "other", true, "desktop_not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, app := macGrokBuildFixture(t)
			productPath := filepath.Join(app, "Contents", "Resources", "app", "product.json")
			product, err := readDesktopObject(productPath)
			if err != nil {
				t.Fatal(err)
			}
			product["nameDisplay"], product["commit"], product["version"] = tc.brand, tc.commit, tc.productVersion
			if err = writeJSON(productPath, product); err != nil {
				t.Fatal(err)
			}
			l.Run = func(_ context.Context, file string, _, _ []string) (string, error) {
				if file == "/usr/bin/codesign" {
					if !tc.signed {
						return "", errors.New("untrusted")
					}
					return "", nil
				}
				return string(jsonBytes(object{"CFBundleExecutable": "Cursor", "CFBundleShortVersionString": tc.bundleVersion, "CFBundleIdentifier": macGrokBuildBundle})), nil
			}
			l.PrepareGrokBuild = func(context.Context) (string, string, string, error) {
				t.Fatal("an unreviewed build must never prepare a profile")
				return "", "", "", nil
			}
			l.Platform = "darwin"
			if _, err = l.open(t.Context(), "grok"); err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

// Optional offline acceptance uses the signed 3.33.38 bundle's own TOML
// parser without activating VS Code, loading any account, or opening a GUI.
func TestInstalledMacGrokBuildPrivateConfig(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("KOBASHI_TEST_GROK_BUILD") != "1" {
		t.Skip("set KOBASHI_TEST_GROK_BUILD=1 for the installed signed macOS client")
	}
	a := desktopTestApp(t)
	prepareServiceApp(a, []object{serviceTestModel("grok-synthetic", "xAI", "/responses")})
	root, config, key, err := a.PrepareGrokBuildProfile(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	l := &desktopLauncher{Home: a.options.Home, Run: boundedLaunch, Exists: desktopExists}
	app, err := l.macGrokBuildApp(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const verify = `
const fs=require('node:fs'),vm=require('node:vm');
const source=fs.readFileSync(process.argv[1],'utf8');
const mark=';let n={};(()=>{"use strict";r.r(n),r.d(n,{activate:';
const i=source.lastIndexOf(mark);
if(i<0) throw Error('signed parser entry changed');
const sandbox={ require, URL, Buffer, TextDecoder, TextEncoder };
vm.runInNewContext(source.slice(0,i)+';globalThis.parse=r(19603).rX;})();',sandbox);
const cfg=sandbox.parse({configFilePath:process.argv[2],configFileContent:fs.readFileSync(process.argv[2],'utf8'),env:process.env});
if(cfg.models.length!==1||cfg.models[0].providerModelId!=='grok-synthetic'||
   cfg.models[0].endpoint.apiBackend!=='responses'||cfg.models[0].endpoint.apiKey!==process.env.KOBASHI_GROK_API_KEY||
   !cfg.models[0].endpoint.baseUrl.startsWith('http://127.0.0.1:')) throw Error('private route contract mismatch');
`
	cmd := exec.CommandContext(t.Context(), "node", "-e", verify, filepath.Join(filepath.Dir(app.executable), "..", "Resources", "app", "extensions", "cursor-agent-host", "dist", "main.js"), config)
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), grokBuildGatewayKeyEnv + "=" + key}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("signed Grok Build parser: %v: %s", err, string(out[len(out)-min(len(out), 900):]))
	}
}

func TestMacGrokBuildRefusesRedirectedIPCEvidence(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS Grok Build IPC contract")
	}
	dir := t.TempDir()
	if err := writeAtomic(filepath.Join(dir, "code.lock"), []byte("123")); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, macGrokBuildVersion[:4]+"-main.sock")
	if err := os.Symlink(filepath.Join(t.TempDir(), "personal.sock"), socket); err != nil {
		t.Fatal(err)
	}
	l := &desktopLauncher{Run: func(context.Context, string, []string, []string) (string, error) {
		t.Fatal("looked up or activated an owner for a redirected socket")
		return "", nil
	}}
	if ok, err := l.activateMacGrokBuild(t.Context(), dir, &grokBuildInstall{executable: "fixture"}); ok || err == nil || err.Error() != "profile_conflict" {
		t.Fatal("accepted a redirected managed socket", ok, err)
	}
}
