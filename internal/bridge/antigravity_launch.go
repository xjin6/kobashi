package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const windowsAntigravityProcesses = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$rows = @(Get-CimInstance Win32_Process -Filter "Name = 'Antigravity.exe'" |
  Where-Object { $_.ExecutablePath -and $_.CommandLine -notmatch '(?:^|\s)--type(?:=|\s)' } |
  ForEach-Object { [pscustomobject]@{ pid = [int]$_.ProcessId; executable = $_.ExecutablePath; commandLine = $_.CommandLine } })
ConvertTo-Json -InputObject $rows -Compress
`

var antigravityLaunchEnvironment = []string{"AGY_LLM_GATEWAY_URL", "AGY_LLM_GATEWAY_API_KEY", "AGY_LLM_GATEWAY_WIRE_PROTOCOL", "AGY_LLM_GATEWAY_MODELS", "AGY_LLM_GATEWAY_HEADERS", "AGY_LLM_GATEWAY_CA_CERT", "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "ELECTRON_RUN_AS_NODE"}

func removeLaunchEnvironment(env []string, keys []string) []string {
	out := []string{}
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		remove := false
		for _, key := range keys {
			if strings.EqualFold(name, key) {
				remove = true
				break
			}
		}
		if !remove {
			out = append(out, entry)
		}
	}
	return out
}

func (l *desktopLauncher) antigravityEnvironment() ([]string, error) {
	if l.AntigravityHome == "" || l.AntigravityData == "" {
		return nil, errors.New("profile_unavailable")
	}
	for _, path := range []string{l.AntigravityHome, l.AntigravityData} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	env := removeLaunchEnvironment(os.Environ(), antigravityLaunchEnvironment)
	values := map[string]string{"HOME": l.AntigravityHome, "USERPROFILE": l.AntigravityHome, "KOBASHI_ANTIGRAVITY_PROFILE": "1"}
	if l.Platform == "windows" {
		values["APPDATA"] = filepath.Join(l.AntigravityHome, "AppData", "Roaming")
		values["LOCALAPPDATA"] = filepath.Join(l.AntigravityHome, "AppData", "Local")
		values["NoDefaultCurrentDirectoryInExePath"] = "1"
		for _, path := range []string{values["APPDATA"], values["LOCALAPPDATA"]} {
			if err := os.MkdirAll(path, 0700); err != nil {
				return nil, err
			}
		}
	}
	return replaceLaunchEnv(env, values), nil
}

func managedAntigravityRow(row object, executable, data string) bool {
	return sameWindowsExecutable(str(row["executable"]), executable) && strings.Contains(strings.ToLower(str(row["commandLine"])), strings.ToLower("--user-data-dir="+data))
}

func (l *desktopLauncher) macManagedAntigravity(ctx context.Context, executable string) (bool, error) {
	text, err := l.run(ctx, "/bin/ps", "-axo", "command=")
	if err != nil {
		return false, err
	}
	needle, profile := strings.ToLower(executable), strings.ToLower("--user-data-dir="+l.AntigravityData)
	for _, line := range strings.Split(text, "\n") {
		line = strings.ToLower(line)
		if strings.Contains(line, needle) && strings.Contains(line, profile) {
			return true, nil
		}
	}
	return false, nil
}

func (l *desktopLauncher) waitAntigravityBootstrap(ctx context.Context) error {
	for i := 0; i < 10; i++ {
		if err := l.Wait(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (l *desktopLauncher) openAntigravity(ctx context.Context) (object, error) {
	env, err := l.antigravityEnvironment()
	if err != nil {
		return nil, err
	}
	start := l.Start
	if start == nil {
		start = startDesktop
	}
	argument := "--user-data-dir=" + l.AntigravityData
	if l.Platform == "darwin" {
		for _, app := range []string{"/Applications/Antigravity.app", filepath.Join(l.Home, "Applications", "Antigravity.app")} {
			if !l.Exists(filepath.Join(app, "Contents", "Info.plist")) {
				continue
			}
			info, err := l.readPlist(ctx, app)
			if err != nil {
				return nil, err
			}
			executable := filepath.Join(app, "Contents", "MacOS", str(info["CFBundleExecutable"]))
			if str(info["CFBundleExecutable"]) == "" || !l.Exists(executable) {
				return nil, errors.New("desktop_not_found")
			}
			before, err := l.macManagedAntigravity(ctx, executable)
			if err != nil {
				return nil, err
			}
			if err = start(ctx, executable, []string{argument}, env); err != nil {
				return nil, err
			}
			deadline := time.Now().Add(7 * time.Second)
			for {
				ready, e := l.macManagedAntigravity(ctx, executable)
				if e != nil {
					return nil, e
				}
				if ready {
					state := "opened"
					if before {
						state = "already_running"
					} else {
						if err := l.waitAntigravityBootstrap(ctx); err != nil {
							return nil, err
						}
						if err := start(ctx, executable, []string{argument}, env); err != nil {
							return nil, err
						}
					}
					return object{"state": state, "profile": "kobashi"}, nil
				}
				if time.Now().After(deadline) {
					return nil, errors.New("launch_pending")
				}
				if e = l.Wait(ctx); e != nil {
					return nil, e
				}
			}
		}
		return nil, errors.New("desktop_not_found")
	}
	if l.Platform != "windows" {
		return nil, errors.New("unsupported_platform")
	}
	local := filepath.Join(l.Home, "AppData", "Local")
	if home, err := os.UserHomeDir(); err == nil && sameDesktopPath(home, l.Home) && os.Getenv("LOCALAPPDATA") != "" {
		local = os.Getenv("LOCALAPPDATA")
	}
	candidates := []string{filepath.Join(local, "Programs", "antigravity", "Antigravity.exe")}
	if folder := os.Getenv("ProgramFiles"); folder != "" {
		candidates = append(candidates, filepath.Join(folder, "Antigravity", "Antigravity.exe"))
	}
	executable := ""
	for _, candidate := range candidates {
		if l.Exists(candidate) {
			executable = candidate
			break
		}
	}
	if executable == "" {
		return nil, errors.New("desktop_not_found")
	}
	rows, err := l.windowsJSON(ctx, windowsAntigravityProcesses)
	if err != nil {
		return nil, err
	}
	var existing object
	for _, row := range rows {
		if managedAntigravityRow(row, executable, l.AntigravityData) {
			existing = row
			break
		}
	}
	if existing != nil {
		// A cold profile can finish its background bootstrap before its first
		// BrowserWindow becomes visible. A second same-profile launch is the
		// supported Electron path that calls showOrCreateWindow on that instance.
		if err = start(ctx, executable, []string{argument}, env); err != nil {
			return nil, err
		}
		if err = l.Wait(ctx); err != nil {
			return nil, err
		}
		target := object{"executable": executable, "pid": existing["pid"]}
		activate := replaceLaunchEnv(os.Environ(), map[string]string{"KOBASHI_CODEX_LAUNCH_TARGET": string(jsonBytes(target))})
		if _, err = l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsCodexActivate}, activate); err != nil {
			return nil, err
		}
		return object{"state": "already_running", "profile": "kobashi"}, nil
	}
	if err = start(ctx, executable, []string{argument}, env); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(7 * time.Second)
	for {
		rows, err = l.windowsJSON(ctx, windowsAntigravityProcesses)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if managedAntigravityRow(row, executable, l.AntigravityData) {
				if err = l.waitAntigravityBootstrap(ctx); err != nil {
					return nil, err
				}
				if err = start(ctx, executable, []string{argument}, env); err != nil {
					return nil, err
				}
				return object{"state": "opened", "profile": "kobashi"}, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, errors.New("launch_pending")
		}
		if err = l.Wait(ctx); err != nil {
			return nil, err
		}
	}
}
