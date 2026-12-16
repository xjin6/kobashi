package bridge

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const macGrokBuildBundle = "com.todesktop.230313mzl4w4u92"
const macGrokBuildCommit = "a8bfc87b85413db79ee7568771c0de26b85f5150"
const macGrokBuildSignature = `anchor apple generic and identifier "com.todesktop.230313mzl4w4u92" and certificate leaf[subject.OU] = "VDXQ22DGB9" and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate 1[field.1.2.840.113635.100.6.2.6] exists`
const macGrokBuildEnterpriseConfig = "/Library/Application Support/Cursor/private-inference.toml"

func (l *desktopLauncher) macGrokBuildApp(ctx context.Context) (*grokBuildInstall, error) {
	unreviewed := false
	for _, app := range []string{"/Applications/Grok Build.app", filepath.Join(l.Home, "Applications", "Grok Build.app")} {
		executable := filepath.Join(app, "Contents", "MacOS", "Cursor")
		if !l.Exists(executable) {
			continue
		}
		productPath := filepath.Join(app, "Contents", "Resources", "app", "product.json")
		install := snapshotGrokBuild(executable, productPath, filepath.Join(app, "Contents", "Info.plist"))
		if install == nil {
			continue
		}
		info, err := l.readPlist(ctx, app)
		if err != nil || info["CFBundleIdentifier"] != macGrokBuildBundle || info["CFBundleExecutable"] != "Cursor" {
			continue
		}
		if _, err := l.run(ctx, "/usr/bin/codesign", "--verify", "--strict", "-R="+macGrokBuildSignature, app); err != nil {
			continue
		}
		// The outer signature seals product.json and the private-inference
		// parser. The ordinary Cursor app shares both the publisher and ID.
		f, err := os.Open(productPath)
		if err != nil {
			continue
		}
		product, err := readObject(f, 1<<20)
		f.Close()
		if !install.unchanged() {
			return nil, errors.New("launch_failed")
		}
		if err != nil || product["nameDisplay"] != "Grok Build" || product["displayBrand"] != "grok-build" ||
			product["applicationName"] != "cursor" || product["darwinBundleIdentifier"] != macGrokBuildBundle {
			continue
		}
		// Only a signed, branded app can be identified as an unreviewed
		// update. Keep looking in case a second installation is compatible.
		if info["CFBundleShortVersionString"] != macGrokBuildVersion || product["version"] != macGrokBuildVersion || product["commit"] != macGrokBuildCommit {
			unreviewed = true
			continue
		}
		return install, nil
	}
	if unreviewed {
		return nil, errors.New("grok_build_unreviewed")
	}
	return nil, errors.New("desktop_not_found")
}

// The primary process of this signed version writes code.lock and listens on
// <userData>/<version[:4]>-main.sock. A PID or a shared bundle ID alone cannot
// distinguish a personal window. Check socket ownership, then ask AppKit to
// activate the exact executable belonging to that same PID.
const macGrokBuildActivate = `ObjC.import("AppKit");
function run(args) {
  const app = $.NSRunningApplication.runningApplicationWithProcessIdentifier(Number(args[0]));
  if (!app || app.isNil() || app.terminated || !app.finishedLaunching) return "pending";
  if (ObjC.unwrap(app.bundleIdentifier) !== args[1] ||
      ObjC.unwrap(app.executableURL.URLByResolvingSymlinksInPath.path) !== args[2]) return "foreign";
  return app.activateWithOptions(3) ? "activated" : "pending";
}`

func (l *desktopLauncher) activateMacGrokBuild(ctx context.Context, data string, app *grokBuildInstall) (bool, error) {
	lock := filepath.Join(data, "code.lock")
	if err := checkGrokFile(lock, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, errors.New("profile_conflict")
	}
	f, err := os.Open(lock)
	if err != nil {
		return false, err
	}
	bytes, err := io.ReadAll(io.LimitReader(f, 33))
	f.Close()
	if err != nil {
		return false, err
	}
	pid := strings.TrimSpace(string(bytes))
	n, err := strconv.Atoi(pid)
	if err != nil || n <= 0 || strconv.Itoa(n) != pid {
		return false, nil
	}
	socket := filepath.Join(data, macGrokBuildVersion[:4]+"-main.sock")
	info, err := os.Lstat(socket)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return false, errors.New("profile_conflict")
	}
	canonicalData, err := filepath.EvalSymlinks(data)
	if err != nil {
		return false, err
	}
	canonicalSocket := filepath.Join(canonicalData, filepath.Base(socket))
	names, err := l.run(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", pid, "-U", "-Fn")
	if err != nil {
		return false, nil
	}
	for _, line := range strings.Split(names, "\n") {
		if name, ok := strings.CutPrefix(line, "n"); ok && (name == socket || name == canonicalSocket) {
			resolved, e := filepath.EvalSymlinks(app.executable)
			if e != nil {
				return false, e
			}
			if !app.unchanged() {
				return false, errors.New("launch_failed")
			}
			result, e := l.run(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", macGrokBuildActivate, pid, macGrokBuildBundle, resolved)
			if e != nil {
				return false, e
			}
			if strings.TrimSpace(result) == "foreign" {
				return false, errors.New("profile_conflict")
			}
			return strings.TrimSpace(result) == "activated", nil
		}
	}
	return false, nil
}

func (l *desktopLauncher) openMacGrokBuild(ctx context.Context) (object, error) {
	ready := func() bool { return ctx.Err() == nil && l.Ready != nil && l.Ready() }
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	app, err := l.macGrokBuildApp(ctx)
	if err != nil {
		return nil, err
	}
	// The client's signed config resolver gives the machine-wide file
	// precedence over the environment. Leave IT's configuration alone.
	if _, err := os.Lstat(macGrokBuildEnterpriseConfig); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("profile_conflict")
	}
	parent := filepath.Join(l.Home, ".kobashi")
	expectedRoot := filepath.Join(parent, "grok-build-desktop")
	for _, path := range []string{parent, expectedRoot} {
		if err := checkGrokFile(path, true); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("profile_conflict")
		}
	}
	if l.PrepareGrokBuild == nil {
		return nil, errors.New("profile_unavailable")
	}
	root, config, key, err := l.PrepareGrokBuild(ctx)
	if err != nil {
		return nil, err
	}
	if !ready() || key == "" {
		return nil, errors.New("bridge_not_ready")
	}
	if root != expectedRoot || config != filepath.Join(root, "private-inference.toml") || checkGrokFile(config, false) != nil {
		return nil, errors.New("profile_conflict")
	}
	home, data, extensions := filepath.Join(root, "mac-home"), filepath.Join(root, "mac-user-data"), filepath.Join(root, "mac-extensions")
	tmp := filepath.Join(home, "tmp")
	for _, path := range []string{root, home, data, extensions, tmp} {
		if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if err := checkGrokFile(path, true); err != nil {
			return nil, errors.New("profile_conflict")
		}
	}
	if activated, e := l.activateMacGrokBuild(ctx, data, app); e != nil {
		return nil, e
	} else if activated {
		return object{"state": "already_running", "profile": "kobashi"}, nil
	}
	socket := filepath.Join(data, macGrokBuildVersion[:4]+"-main.sock")
	// Never dispatch CLI arguments over a redirected socket. A valid listener
	// may be bootstrapping (or be a different process); wait for proof instead.
	start := true
	if info, e := os.Lstat(socket); e == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("profile_conflict")
		}
		conn, e := net.DialTimeout("unix", socket, 250*time.Millisecond)
		if e == nil {
			conn.Close()
			start = false
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return nil, e
	}
	if start {
		// VSCODE_PORTABLE and VSCODE_APPDATA override even --user-data-dir.
		// Use a clean environment and suppress the app's login-shell import.
		env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "USERPROFILE=" + home, "CFFIXED_USER_HOME=" + home, "TMPDIR=" + tmp,
			"VSCODE_CLI=1", "KOBASHI_GROK_MANAGED_PROFILE=1", "CURSOR_PRIVATE_INFERENCE_CONFIG=" + config, grokBuildGatewayKeyEnv + "=" + key}
		for _, k := range []string{"LANG", "LC_ALL", "LC_CTYPE", "TZ"} {
			if value := os.Getenv(k); value != "" {
				env = append(env, k+"="+value)
			}
		}
		args := []string{"--user-data-dir=" + data, "--extensions-dir=" + extensions, "--new-window", "--use-inmemory-secretstorage", "--use-mock-keychain"}
		launch := l.Start
		if launch == nil {
			launch = startDesktop
		}
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		if !app.unchanged() {
			return nil, errors.New("launch_failed")
		}
		if err = launch(ctx, app.executable, args, env); err != nil {
			return nil, err
		}
	}
	deadline := time.Now().Add(8 * time.Second)
	for ready() {
		if ok, e := l.activateMacGrokBuild(ctx, data, app); e != nil {
			return nil, e
		} else if ok {
			state := "already_running"
			if start {
				state = "opened"
			}
			return object{"state": state, "profile": "kobashi"}, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("launch_pending")
		}
		if err := l.Wait(ctx); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("bridge_not_ready")
}
