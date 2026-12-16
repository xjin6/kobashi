package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type launchRunner func(context.Context, string, []string, []string) (string, error)
type launchOperation struct {
	done   chan struct{}
	result object
	err    error
}
type grokInstance struct{ ASN, PID string }
type desktopLauncher struct {
	WorkBuddyCandidates              func(context.Context) ([]workbuddyInstall, error)
	WorkBuddyBundleCheck             func(app, executable, edition string) string
	Platform, Home, CodexHome        string
	AntigravityHome, AntigravityData string
	Run                              launchRunner
	Start                            func(context.Context, string, []string, []string) error
	Exists                           func(string) bool
	Wait                             func(context.Context) error
	mu                               sync.Mutex
	pending                          map[string]*launchOperation
	confirmed                        *grokInstance
	Prepare                          func(context.Context) (string, string, error)
	PrepareGrokBuild                 func(context.Context) (string, string, string, error)
	Ready                            func() bool
	NativeAccount                    func() (bool, error)
}

var appLaunchers sync.Map

func desktopExists(path string) bool { _, err := os.Stat(path); return err == nil }
func boundedLaunch(ctx context.Context, file string, args, env []string) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	command := exec.CommandContext(bounded, file, args...)
	hideCommand(command)
	if env != nil {
		command.Env = env
	}
	out := &limitedLaunchBuffer{limit: 1 << 20}
	command.Stdout = out
	command.Stderr = out
	err := command.Run()
	return strings.TrimSpace(out.String()), err
}

func startDesktop(_ context.Context, file string, args, env []string) error {
	command := exec.Command(file, args...)
	command.Dir = filepath.Dir(file)
	if env != nil {
		command.Env = env
	}
	hideCommand(command)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

type limitedLaunchBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedLaunchBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.Len()
	if remaining > 0 {
		_, _ = b.Buffer.Write(p[:min(n, remaining)])
	}
	return n, nil
}
func waitLaunch(ctx context.Context) error {
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func (a *App) openDesktop(ctx context.Context, name string) (object, error) {
	if !contains([]string{"codex", "claude", "grok", "antigravity", "workbuddy"}, name) {
		return nil, errors.New("invalid_request")
	}
	state := a.snapshot()
	enabled := map[string]bool{
		"codex":       state.Codex,
		"claude":      state.Claude,
		"grok":        state.Grok,
		"antigravity": state.Antigravity,
		"workbuddy":   state.WorkBuddy,
	}
	if state.Token == "" || !enabled[name] || !a.active(name) {
		return nil, errors.New("bridge_not_ready")
	}
	value, _ := appLaunchers.LoadOrStore(a, &desktopLauncher{WorkBuddyCandidates: a.workbuddyLaunchCandidates, Platform: runtime.GOOS, Home: a.options.Home, CodexHome: a.options.CodexHome, AntigravityHome: a.antigravityProfileHome(), AntigravityData: a.antigravityElectronData(), Run: boundedLaunch, Start: startDesktop, Exists: desktopExists, Wait: waitLaunch, pending: map[string]*launchOperation{}, Prepare: a.PrepareGrokProfile, PrepareGrokBuild: a.PrepareGrokBuildProfile, NativeAccount: a.nativeAuthPreference, Ready: func() bool { s := a.snapshot(); return s.Token != "" && s.Grok }})
	launcher := value.(*desktopLauncher)
	if name == "grok" {
		bound, cancel, stale := a.bindSession(ctx, "grok")
		defer cancel()
		result, err := launcher.open(bound, name)
		if stale() {
			return nil, errors.New("bridge_not_ready")
		}
		return result, err
	}
	if name == "claude" {
		if err := a.refreshClaudeBeforeOpen(ctx); err != nil {
			a.report(err)
			return nil, errors.New("launch_failed")
		}
	}
	if name == "antigravity" {
		state := a.snapshot()
		if state.Token == "" || !state.Antigravity {
			return nil, errors.New("bridge_not_ready")
		}
		before, err := readOptional(a.antigravityConfigPath())
		if err != nil {
			return nil, errors.New("antigravity_config_unavailable")
		}
		if err := a.injectAntigravity(ctx); err != nil {
			a.report(err)
			return nil, errors.New("antigravity_config_unavailable")
		}
		after, err := readOptional(a.antigravityConfigPath())
		if err != nil {
			return nil, errors.New("antigravity_config_unavailable")
		}
		result, err := launcher.open(ctx, name)
		if err == nil {
			current, _, readErr := antigravityReadConfig(a.antigravityConfigPath())
			if readErr != nil {
				return nil, readErr
			}
			stamp := digest(object{"gateway": current["gateway"], "models": current["models"]})
			loaded := a.path("antigravity-loaded.json")
			prior, e := readOptional(loaded)
			if e != nil {
				return nil, e
			}
			required := result["state"] == "already_running" && (!bytes.Equal(before, after) || prior != nil && !bytes.Equal(bytes.TrimSpace(prior), jsonBytes(stamp)))
			if !required {
				if e = writeJSON(loaded, stamp); e != nil {
					return nil, e
				}
			}
			a.mu.Lock()
			if required {
				result["restartRequired"] = true
				a.markLocked(name, true, "needs_restart", "restart_required")
			} else {
				a.markLocked(name, true, "active", "")
			}
			a.mu.Unlock()
		}
		return result, err
	}
	if name == "workbuddy" {
		state := a.snapshot()
		if state.Token == "" || !state.WorkBuddy {
			return nil, errors.New("bridge_not_ready")
		}
		if err := a.injectWorkBuddy(ctx); err != nil {
			a.report(err)
			if issue := a.workBuddyIssue(err); issue != "" {
				a.markWorkBuddyUnavailable(issue)
				return nil, errors.New("workbuddy_" + issue)
			}
			if err.Error() == "no_workbuddy_models" {
				return nil, err
			}
			return nil, errors.New("workbuddy_config_unavailable")
		}
		return launcher.open(ctx, name)
	}
	return launcher.open(ctx, name)
}
func (l *desktopLauncher) open(ctx context.Context, name string) (object, error) {
	l.mu.Lock()
	if op := l.pending[name]; op != nil {
		l.mu.Unlock()
		select {
		case <-op.done:
			return op.result, op.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	op := &launchOperation{done: make(chan struct{})}
	l.pending[name] = op
	l.mu.Unlock()
	switch name {
	case "claude":
		op.result, op.err = l.openClaude(ctx)
	case "codex":
		op.result, op.err = l.openCodex(ctx)
	case "grok":
		op.result, op.err = l.openGrok(ctx)
	case "antigravity":
		op.result, op.err = l.openAntigravity(ctx)
	case "workbuddy":
		op.result, op.err = l.openWorkBuddy(ctx)
	}
	if op.err != nil {
		safe := []string{"unsupported_platform", "desktop_not_found", "launch_failed", "launch_pending", "proxy_settings_unavailable", "shared_backend_running", "bridge_not_ready", "grok_other_profile_running", "grok_build_unreviewed", "no_grok_models", "profile_conflict", "profile_unavailable", "catalog_unavailable", "no_workbuddy_models", "workbuddy_config_unavailable", "workbuddy_install_pending", "workbuddy_custom_models_unavailable"}
		if !contains(safe, op.err.Error()) {
			op.err = errors.New("launch_failed")
		}
	}
	l.mu.Lock()
	delete(l.pending, name)
	close(op.done)
	l.mu.Unlock()
	return op.result, op.err
}
func (l *desktopLauncher) run(ctx context.Context, file string, args ...string) (string, error) {
	return l.Run(ctx, file, args, nil)
}
func (l *desktopLauncher) readPlist(ctx context.Context, app string) (object, error) {
	text, err := l.run(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return nil, err
	}
	var v object
	if json.Unmarshal([]byte(text), &v) != nil {
		return nil, errors.New("desktop_not_found")
	}
	return v, nil
}

var launchASN = regexp.MustCompile(`(?i)ASN:0x[\da-f]+-0x[\da-f]+:`)

func (l *desktopLauncher) macInstances(ctx context.Context, bundle string) ([]string, error) {
	text, err := l.run(ctx, "/usr/bin/lsappinfo", "-nonames", "find", "-bundleid", bundle)
	if err != nil {
		return nil, err
	}
	return launchASN.FindAllString(text, -1), nil
}
func (l *desktopLauncher) openClaude(ctx context.Context) (object, error) {
	if l.Platform == "windows" {
		text, err := l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsClaudeOpen}, nil)
		if err != nil {
			return nil, err
		}
		if text == "opened" || text == "already_running" {
			return object{"state": text}, nil
		}
		return nil, errors.New(text)
	}
	if l.Platform != "darwin" {
		return nil, errors.New("unsupported_platform")
	}
	before, err := l.macInstances(ctx, "com.anthropic.claudefordesktop")
	if err != nil {
		return nil, err
	}
	text, err := l.run(ctx, "/usr/bin/open", "-b", "com.anthropic.claudefordesktop")
	if err != nil {
		if regexp.MustCompile(`(?i)Unable to find application|kLSApplicationNotFoundErr|-10814`).MatchString(text) {
			return nil, errors.New("desktop_not_found")
		}
		return nil, err
	}
	deadline := time.Now().Add(7 * time.Second)
	for {
		after, e := l.macInstances(ctx, "com.anthropic.claudefordesktop")
		if e != nil {
			return nil, e
		}
		if len(after) > 0 {
			state := "opened"
			for _, id := range after {
				if contains(before, id) {
					state = "already_running"
				}
			}
			return object{"state": state}, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("launch_pending")
		}
		if e = l.Wait(ctx); e != nil {
			return nil, e
		}
	}
}

// Launch uses the same ordered candidates as configuration. A version is a
// snapshot of the active installation, never a list of supported releases.
func (l *desktopLauncher) openWorkBuddy(ctx context.Context) (object, error) {
	if l.Platform != "darwin" && l.Platform != "windows" {
		return nil, errors.New("unsupported_platform")
	}
	if l.WorkBuddyCandidates == nil {
		return nil, errors.New("workbuddy_config_unavailable")
	}
	rows, err := l.WorkBuddyCandidates(ctx)
	if err != nil {
		return nil, err
	}
	var installed []workbuddyInstall
	for _, row := range rows {
		if row.CanLaunch && row.Version != "" && row.Root != "" {
			installed = append(installed, row)
		}
	}
	if len(installed) == 0 {
		issue := "desktop_not_found"
		for _, row := range rows {
			if row.Reason == "custom_models_unavailable" {
				return nil, errors.New("workbuddy_custom_models_unavailable")
			}
			if row.Reason == "not_verified" && row.Edition != workbuddyCustom {
				issue = "workbuddy_install_pending"
			}
		}
		return nil, errors.New(issue)
	}
	if l.Platform == "windows" {
		type launchTarget struct {
			Root    string `json:"root"`
			Version string `json:"version"`
		}
		targets := map[string][]launchTarget{}
		for _, app := range installed {
			targets[app.Edition] = append(targets[app.Edition], launchTarget{app.Root, app.Version})
		}
		env := replaceLaunchEnv(os.Environ(), map[string]string{"KOBASHI_WORKBUDDY_TARGETS": string(jsonBytes(targets))})
		text, err := l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsWorkBuddyOpen}, env)
		if err != nil {
			return nil, err
		}
		if text == "opened" || text == "already_running" {
			return object{"state": text}, nil
		}
		return nil, errors.New(text)
	}
	// Multiple installs can share a bundle ID. A running copy wins only
	// when its exact bundle path belongs to the verified, configured set.
	var selected *workbuddyInstall
	already := false
	for i := range installed {
		item := &installed[i]
		running, other, err := l.workbuddyMacRunning(ctx, *item)
		if err != nil {
			return nil, err
		}
		if running {
			selected, already = item, true
			break
		}
		if !other && selected == nil {
			selected = item
		}
	}
	if selected == nil {
		return nil, errors.New("workbuddy_install_pending")
	}
	// The updater can replace a bundle while Launch Services is queried.
	// Revalidate the installation and its configured profile before opening.
	current, err := l.WorkBuddyCandidates(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(current, *selected) {
		return nil, errors.New("workbuddy_install_pending")
	}
	if _, err = l.run(ctx, "/usr/bin/open", selected.Root); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		running, other, err := l.workbuddyMacRunning(ctx, *selected)
		if err != nil {
			return nil, err
		}
		if running {
			state := "opened"
			if already {
				state = "already_running"
			}
			return object{"state": state}, nil
		}
		if time.Now().After(deadline) {
			if other {
				return nil, errors.New("workbuddy_install_pending")
			}
			return nil, errors.New("launch_pending")
		}
		if err = l.Wait(ctx); err != nil {
			return nil, err
		}
	}
}

var workbuddyMacInstanceField = regexp.MustCompile(`(?m)^"(LSBundlePath|CFBundleExecutablePath|LSExecutablePath|CFBundleShortVersionString|CFBundleVersion)"=(.*)$`)

func (l *desktopLauncher) workbuddyMacRunning(ctx context.Context, app workbuddyInstall) (bool, bool, error) {
	instances, err := l.macInstances(ctx, app.Bundle)
	if err != nil {
		return false, false, err
	}
	for _, asn := range instances {
		info, e := l.run(ctx, "/usr/bin/lsappinfo", "info", "-only", "bundlepath", "-only", "executablepath", "-only", "CFBundleShortVersionString", "-only", "version", asn)
		if e != nil {
			return false, false, e
		}
		fields := map[string]string{}
		for _, pair := range workbuddyMacInstanceField.FindAllStringSubmatch(info, -1) {
			var value string
			if json.Unmarshal([]byte(pair[2]), &value) == nil {
				fields[pair[1]] = value
			}
		}
		executable := fields["CFBundleExecutablePath"]
		if executable == "" {
			executable = fields["LSExecutablePath"]
		}
		if fields["LSBundlePath"] != app.Root || executable != app.Root+"/Contents/MacOS/"+app.Executable {
			continue
		}
		// The public release string and the internal build can differ.
		// Compare like with like, including a build-only bundle.
		build := fields["CFBundleVersion"]
		if build != "" && app.Build != "" && build != app.Build {
			continue
		}
		version := fields["CFBundleShortVersionString"]
		if version == app.Version || version == "" && build != "" && build == app.Build {
			return true, false, nil
		}
	}
	return false, len(instances) > 0, nil
}

func parseDesktopProxy(text string) (map[string]string, error) {
	values := map[string]string{}
	line := regexp.MustCompile(`^\s*([A-Za-z]+)\s*:\s*(.*?)\s*$`)
	for _, row := range strings.Split(text, "\n") {
		if m := line.FindStringSubmatch(row); m != nil {
			values[m[1]] = m[2]
		}
	}
	result := map[string]string{}
	for _, item := range [][3]string{{"HTTP", "HTTP_PROXY", "http"}, {"HTTPS", "HTTPS_PROXY", "http"}, {"SOCKS", "ALL_PROXY", "socks5h"}} {
		if values[item[0]+"Enable"] != "1" {
			continue
		}
		host, port := values[item[0]+"Proxy"], values[item[0]+"Port"]
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 || !regexp.MustCompile(`^[A-Za-z0-9.:[\]_-]+$`).MatchString(host) {
			return nil, errors.New("proxy_settings_unavailable")
		}
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			host = "[" + host + "]"
		}
		result[item[1]] = fmt.Sprintf("%s://%s:%d", item[2], host, n)
	}
	if len(result) == 0 && (values["ProxyAutoConfigEnable"] == "1" || values["ProxyAutoDiscoveryEnable"] == "1") {
		return nil, errors.New("proxy_settings_unavailable")
	}
	return result, nil
}
func desktopCodexArguments(app, home, codex string, proxies map[string]string, nativeAccount bool) []string {
	values := [][2]string{{"CODEX_HOME", codex}, {"CODEX_ELECTRON_USER_DATA_PATH", filepath.Join(home, "Library", "Application Support", "Codex")}, {"CODEX_CLI_PATH", ""}, {"CODEX_APP_SERVER_WS_URL", ""}, {"CODEX_APP_SERVER_USE_LOCAL_DAEMON", "0"}, {"CODEX_APP_SERVER_FORCE_CLI", ""}, {"NO_PROXY", "127.0.0.1,localhost"}, {"no_proxy", "127.0.0.1,localhost"}}
	if nativeAccount {
		values = append(values, [2]string{"OPENAI_API_KEY", ""}, [2]string{"OPENAI_BASE_URL", ""})
	}
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		values = append(values, [2]string{name, proxies[name]}, [2]string{strings.ToLower(name), proxies[name]})
	}
	args := []string{}
	for _, v := range values {
		args = append(args, "--env", v[0]+"="+v[1])
	}
	return append(args, app)
}
func (l *desktopLauncher) codexPIDs(ctx context.Context, executable string) ([]string, error) {
	output, err := l.run(ctx, "/bin/ps", "-axo", "pid=,comm=")
	if err != nil {
		return nil, err
	}
	pids := []string{}
	for _, line := range strings.Split(output, "\n") {
		parts := strings.Fields(line)
		if len(parts) >= 2 && strings.Join(parts[1:], " ") == executable {
			pids = append(pids, parts[0])
		}
	}
	return pids, nil
}
func (l *desktopLauncher) openCodex(ctx context.Context) (object, error) {
	if l.Platform == "windows" {
		return l.openWindowsCodex(ctx)
	}
	if l.Platform != "darwin" {
		return nil, errors.New("unsupported_platform")
	}
	app, executable := "", ""
	for _, candidate := range []string{"/Applications/ChatGPT.app", "/Applications/Codex.app", filepath.Join(l.Home, "Applications", "ChatGPT.app"), filepath.Join(l.Home, "Applications", "Codex.app")} {
		if !l.Exists(filepath.Join(candidate, "Contents", "Info.plist")) {
			continue
		}
		info, e := l.readPlist(ctx, candidate)
		name := str(info["CFBundleExecutable"])
		if e != nil || info["CFBundleIdentifier"] != "com.openai.codex" || name == "" || filepath.Base(name) != name {
			continue
		}
		exe := filepath.Join(candidate, "Contents", "MacOS", name)
		if l.Exists(exe) {
			app, executable = candidate, exe
			break
		}
	}
	if app == "" {
		return nil, errors.New("desktop_not_found")
	}
	before, err := l.codexPIDs(ctx, executable)
	if err != nil {
		return nil, err
	}
	if len(before) == 0 && l.Exists(filepath.Join(l.CodexHome, "app-server-control", "app-server-control.sock")) {
		return nil, errors.New("shared_backend_running")
	}
	output, err := l.run(ctx, "/usr/sbin/scutil", "--proxy")
	if err != nil {
		return nil, errors.New("proxy_settings_unavailable")
	}
	proxies, err := parseDesktopProxy(output)
	if err != nil {
		return nil, err
	}
	nativeAccount := true
	if l.NativeAccount != nil {
		nativeAccount, err = l.NativeAccount()
		if err != nil {
			return nil, err
		}
	}
	if _, err = l.Run(ctx, "/usr/bin/open", desktopCodexArguments(app, l.Home, l.CodexHome, proxies, nativeAccount), nil); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		after, e := l.codexPIDs(ctx, executable)
		if e != nil {
			return nil, e
		}
		if len(after) > 0 {
			state := "opened"
			for _, id := range after {
				if contains(before, id) {
					state = "already_running"
				}
			}
			return object{"state": state}, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("launch_pending")
		}
		if e = l.Wait(ctx); e != nil {
			return nil, e
		}
	}
}
func replaceLaunchEnv(base []string, values map[string]string) []string {
	out := []string{}
	for _, entry := range base {
		key := strings.SplitN(entry, "=", 2)[0]
		replace := false
		for name := range values {
			if strings.EqualFold(name, key) {
				replace = true
				break
			}
		}
		if !replace {
			out = append(out, entry)
		}
	}
	for key, value := range values {
		out = append(out, key+"="+value)
	}
	return out
}
func (l *desktopLauncher) windowsJSON(ctx context.Context, script string) ([]object, error) {
	text, err := l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script}, nil)
	if err != nil {
		return nil, err
	}
	var rows []object
	if json.Unmarshal([]byte(strings.TrimPrefix(text, "\ufeff")), &rows) != nil || rows == nil {
		return nil, errors.New("launch_failed")
	}
	return rows, nil
}
func sameWindowsExecutable(a, b string) bool {
	normalize := func(s string) string {
		return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(s, `\\?\`), "/", `\`))
	}
	return normalize(a) == normalize(b)
}
func (l *desktopLauncher) windowsStoreCodex(ctx context.Context) ([]object, error) {
	store, err := l.windowsJSON(ctx, windowsCodexDiscovery)
	if err != nil {
		return nil, err
	}
	desktops := []object{}
	for _, app := range store {
		file, id := str(app["executable"]), str(app["appId"])
		base := file[strings.LastIndexAny(file, "/\\")+1:]
		if regexp.MustCompile(`^OpenAI\.Codex_[A-Za-z0-9]+![A-Za-z0-9._-]+$`).MatchString(id) && regexp.MustCompile(`(?i)^(ChatGPT|Codex)\.exe$`).MatchString(base) && len(file) > 2 && file[1] == ':' && l.Exists(file) {
			desktops = append(desktops, app)
		}
	}
	return desktops, nil
}

func (l *desktopLauncher) openWindowsCodex(ctx context.Context) (object, error) {
	desktops, err := l.windowsStoreCodex(ctx)
	if err != nil {
		return nil, err
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		local = filepath.Join(l.Home, "AppData", "Local")
	}
	roots := []string{filepath.Join(local, "Programs", "OpenAI", "Codex"), filepath.Join(local, "Programs", "Codex")}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(env); root != "" {
			roots = append(roots, filepath.Join(root, "OpenAI", "Codex"))
		}
	}
	for _, root := range roots {
		for _, name := range []string{"Codex.exe", "ChatGPT.exe", "app/Codex.exe", "app/ChatGPT.exe"} {
			file := filepath.Join(root, filepath.FromSlash(name))
			if l.Exists(file) {
				desktops = append(desktops, object{"executable": file})
			}
		}
	}
	if len(desktops) == 0 {
		return nil, errors.New("desktop_not_found")
	}
	processes, err := l.windowsJSON(ctx, windowsCodexProcesses)
	if err != nil {
		return nil, err
	}
	matching := func(rows []object, desktop object) []object {
		out := []object{}
		for _, row := range rows {
			if number(row["pid"]) > 0 && sameWindowsExecutable(str(row["executable"]), str(desktop["executable"])) {
				out = append(out, row)
			}
		}
		return out
	}
	desktop := desktops[0]
	for _, app := range desktops {
		if len(matching(processes, app)) > 0 {
			desktop = app
			break
		}
	}
	before := matching(processes, desktop)
	target := copyObject(desktop)
	target["pid"] = nil
	if len(before) > 0 {
		target["pid"] = before[0]["pid"]
	}
	values := map[string]string{"KOBASHI_CODEX_LAUNCH_TARGET": string(jsonBytes(target))}
	if str(desktop["appId"]) == "" {
		for key, value := range map[string]string{"CODEX_HOME": l.CodexHome, "CODEX_CLI_PATH": "", "CODEX_APP_SERVER_WS_URL": "", "CODEX_APP_SERVER_USE_LOCAL_DAEMON": "0", "CODEX_APP_SERVER_FORCE_CLI": "", "NO_PROXY": "127.0.0.1,localhost"} {
			values[key] = value
		}
		nativeAccount := true
		if l.NativeAccount != nil {
			nativeAccount, err = l.NativeAccount()
			if err != nil {
				return nil, err
			}
		}
		if nativeAccount {
			values["OPENAI_API_KEY"] = ""
			values["OPENAI_BASE_URL"] = ""
		}
	}
	if _, err = l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsCodexActivate}, replaceLaunchEnv(os.Environ(), values)); err != nil {
		return nil, err
	}
	// The Store can finish an update during activation. Its package family
	// remains stable while the versioned executable path changes.
	storeID := str(desktop["appId"])
	rechecked := false
	deadline := time.Now().Add(8 * time.Second)
	for {
		rows, e := l.windowsJSON(ctx, windowsCodexProcesses)
		if e != nil {
			return nil, e
		}
		after := matching(rows, desktop)
		if len(after) == 0 && storeID != "" && !rechecked && len(rows) > 0 {
			rechecked = true
			if installed, e := l.windowsStoreCodex(ctx); e == nil {
				for _, updated := range installed {
					if updated["appId"] == storeID && len(matching(rows, updated)) > 0 {
						desktop = updated
						before = matching(processes, desktop)
						after = matching(rows, desktop)
						break
					}
				}
			}
		}
		if len(after) > 0 {
			state := "opened"
			for _, row := range after {
				for _, old := range before {
					if row["pid"] == old["pid"] {
						state = "already_running"
					}
				}
			}
			return object{"state": state}, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("launch_pending")
		}
		if e = l.Wait(ctx); e != nil {
			return nil, e
		}
	}
}

func sameDesktopPath(a, b string) bool {
	if a == b {
		return true
	}
	left, e1 := filepath.EvalSymlinks(a)
	right, e2 := filepath.EvalSymlinks(b)
	return e1 == nil && e2 == nil && left == right
}
func (l *desktopLauncher) grokInstance(ctx context.Context, app string) (*grokInstance, error) {
	asn, err := l.run(ctx, "/usr/bin/lsappinfo", "-nonames", "find", "-bundleid", "com.grokapp.desktop")
	if err != nil {
		return nil, err
	}
	asn = strings.TrimSpace(asn)
	if asn == "" {
		return nil, nil
	}
	if !regexp.MustCompile(`(?i)^ASN:0x[\da-f]+-0x[\da-f]+:$`).MatchString(asn) {
		return nil, errors.New("grok_other_profile_running")
	}
	info, err := l.run(ctx, "/usr/bin/lsappinfo", "info", "-only", "pid", "-only", "bundlepath", asn)
	if err != nil {
		return nil, err
	}
	pid := regexp.MustCompile(`(?m)^"pid"=(\d+)$`).FindStringSubmatch(info)
	path := regexp.MustCompile(`(?m)^"LSBundlePath"=(.*)$`).FindStringSubmatch(info)
	var bundle string
	if len(path) < 2 || json.Unmarshal([]byte(path[1]), &bundle) != nil || len(pid) < 2 || !sameDesktopPath(bundle, app) {
		return nil, errors.New("grok_other_profile_running")
	}
	return &grokInstance{ASN: asn, PID: pid[1]}, nil
}
func (l *desktopLauncher) grokOwnsLog(ctx context.Context, instance *grokInstance, root string) bool {
	logs := filepath.Join(root, "logs")
	if !l.Exists(logs) {
		return false
	}
	output, err := l.run(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", instance.PID, "-F", "pfan", "+d", logs)
	if err != nil && output == "" {
		return false
	}
	matching, writable := false, false
	for _, field := range strings.Split(output, "\n") {
		if len(field) == 0 {
			continue
		}
		switch field[0] {
		case 'p':
			matching = field == "p"+instance.PID
		case 'f':
			writable = false
		case 'a':
			writable = field == "aw" || field == "au"
		case 'n':
			name := field[1:]
			if matching && writable && regexp.MustCompile(`^app\.log\.\d{4}-\d{2}-\d{2}$`).MatchString(filepath.Base(name)) && sameDesktopPath(filepath.Dir(name), logs) {
				return true
			}
		}
	}
	return false
}

const activateGrokScript = `ObjC.import("AppKit");
function run(args) {
  const app = $.NSRunningApplication.runningApplicationWithProcessIdentifier(Number(args[0]));
  if (ObjC.unwrap(app.bundleIdentifier) !== args[1] || app.terminated) return "missing";
  return app.activateWithOptions(3) ? "activated" : "refused";
}`

func (l *desktopLauncher) openGrok(ctx context.Context) (object, error) {
	if l.Platform == "windows" {
		return l.openWindowsGrokBuild(ctx)
	}
	if l.Platform != "darwin" {
		return nil, errors.New("unsupported_platform")
	}
	ready := func() bool { return ctx.Err() == nil && l.Ready != nil && l.Ready() }
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	root := filepath.Join(l.Home, ".kobashi", "grok-desktop")
	app := ""
	for _, candidate := range []string{"/Applications/Grok.app", filepath.Join(l.Home, "Applications", "Grok.app")} {
		if !l.Exists(filepath.Join(candidate, "Contents", "Info.plist")) || !l.Exists(filepath.Join(candidate, "Contents", "MacOS", "grok-app")) {
			continue
		}
		info, e := l.readPlist(ctx, candidate)
		if e == nil && info["CFBundleIdentifier"] == "com.grokapp.desktop" && info["CFBundleExecutable"] == "grok-app" {
			app = candidate
			break
		}
	}
	if app == "" {
		return l.openMacGrokBuild(ctx)
	}
	focus := func(instance *grokInstance, state string) (object, error) {
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		result, e := l.run(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", activateGrokScript, instance.PID, "com.grokapp.desktop")
		if e != nil || strings.TrimSpace(result) != "activated" {
			return nil, errors.New("launch_failed")
		}
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		return object{"state": state}, nil
	}
	before, err := l.grokInstance(ctx, app)
	if err != nil {
		return nil, err
	}
	if before != nil {
		if l.confirmed == nil || *l.confirmed != *before || !l.grokOwnsLog(ctx, before, root) {
			return nil, errors.New("grok_other_profile_running")
		}
		// An open window can outlive a catalog change. Refresh only after
		// confirming that this instance owns the managed profile.
		if _, _, err := l.Prepare(ctx); err != nil {
			return nil, err
		}
		return focus(before, "already_running")
	}
	l.confirmed = nil
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	prepared, agentHome, err := l.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	if prepared != root || agentHome != filepath.Join(root, "agent-home") {
		return nil, errors.New("profile_conflict")
	}
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	if instance, e := l.grokInstance(ctx, app); e != nil {
		return nil, e
	} else if instance != nil {
		return nil, errors.New("grok_other_profile_running")
	}
	if _, err = l.run(ctx, "/usr/bin/open", "-g", "--env", "GROK_APP_HOME="+root, "--env", "GROK_HOME="+agentHome, app); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		instance, e := l.grokInstance(ctx, app)
		if e != nil {
			return nil, e
		}
		if instance != nil && l.grokOwnsLog(ctx, instance, root) {
			l.confirmed = instance
			return focus(instance, "opened")
		}
		if time.Now().After(deadline) {
			if instance != nil {
				return nil, errors.New("grok_other_profile_running")
			}
			return nil, errors.New("launch_pending")
		}
		if e = l.Wait(ctx); e != nil {
			return nil, e
		}
	}
}
