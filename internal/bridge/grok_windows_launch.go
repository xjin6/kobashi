package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const windowsGrokBuildIdentity = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$candidates = @((ConvertFrom-Json $env:KOBASHI_GROK_BUILD_CANDIDATES))
Remove-Item Env:KOBASHI_GROK_BUILD_CANDIDATES
$rows = @()
foreach ($candidate in $candidates) {
  if (!(Test-Path -LiteralPath $candidate -PathType Leaf)) { continue }
  $file = Get-Item -LiteralPath $candidate
  $version = $file.VersionInfo
  if ($version.ProductName -ne 'Grok Build' -or $version.FileDescription -ne 'Grok Build') { continue }
  $signature = Get-AuthenticodeSignature -LiteralPath $file.FullName
  if ($signature.Status -ne 'Valid' -or !$signature.SignerCertificate -or
      $signature.SignerCertificate.Subject -notmatch '(?:^|,\s*)O="Anysphere, Inc\."(?:,|$)') { continue }
  $productPath = Join-Path $file.DirectoryName 'resources\app\product.json'
  if (!(Test-Path -LiteralPath $productPath -PathType Leaf)) { continue }
  try { $product = Get-Content -LiteralPath $productPath -Raw | ConvertFrom-Json } catch { continue }
  if ($product.nameDisplay -ne 'Grok Build' -or $product.displayBrand -ne 'grok-build' -or
      $product.applicationName -ne 'cursor' -or $product.win32ExeBasename -ne 'Cursor') { continue }
  $rows += [pscustomobject]@{ executable = $file.FullName; product = $productPath }
}
ConvertTo-Json -InputObject @($rows) -Compress
`

const windowsGrokBuildProcesses = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$rows = @(Get-CimInstance Win32_Process -Filter "Name = 'Cursor.exe'" |
  Where-Object { $_.ExecutablePath -and $_.CommandLine -notmatch '(?:^|\s)--type(?:=|\s)' } |
  ForEach-Object { [pscustomobject]@{ pid = [int]$_.ProcessId; executable = $_.ExecutablePath; commandLine = $_.CommandLine } })
ConvertTo-Json -InputObject $rows -Compress
`

const windowsGrokBuildActivate = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$target = ConvertFrom-Json $env:KOBASHI_GROK_BUILD_TARGET
Remove-Item Env:KOBASHI_GROK_BUILD_TARGET
$row = Get-CimInstance Win32_Process -Filter ("ProcessId = " + [int]$target.pid)
$commandLine = if ($row) { $row.CommandLine.Replace('"', '') } else { '' }
$profileArgument = ("--user-data-dir=" + $target.userData).Replace('"', '')
if (!$row -or ![string]::Equals($row.ExecutablePath, $target.executable, [StringComparison]::OrdinalIgnoreCase) -or
    !$commandLine.ToLowerInvariant().Contains($profileArgument.ToLowerInvariant())) {
  'launch_pending'
  return
}
$process = Get-Process -Id ([int]$target.pid) -ErrorAction SilentlyContinue
if (!$process -or ![string]::Equals($process.Path, $target.executable, [StringComparison]::OrdinalIgnoreCase) -or
    $process.MainWindowHandle -eq [IntPtr]::Zero) {
  'launch_pending'
  return
}
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class KobashiGrokBuildActivation {
  [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr handle);
  [DllImport("user32.dll")] public static extern bool ShowWindowAsync(IntPtr handle, int command);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr handle);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
}
'@
$window = $process.MainWindowHandle
if ([KobashiGrokBuildActivation]::IsIconic($window)) {
  [void][KobashiGrokBuildActivation]::ShowWindowAsync($window, 9)
}
$requested = [KobashiGrokBuildActivation]::SetForegroundWindow($window)
for ($attempt = 0; $attempt -lt 10; $attempt++) {
  if ([KobashiGrokBuildActivation]::GetForegroundWindow() -eq $window) { 'activated'; return }
  Start-Sleep -Milliseconds 50
}
if (!$requested) { 'activation_failed'; return }
'activation_failed'
`

var grokBuildLaunchEnvironment = []string{
	"CURSOR_PRIVATE_INFERENCE_CONFIG",
	"CURSOR_PRIVATE_INFERENCE_BASE_URL",
	"CURSOR_PRIVATE_INFERENCE_MODEL",
	"CURSOR_PRIVATE_INFERENCE_API_KEY",
	"CURSOR_PRIVATE_INFERENCE_API_KEY_HELPER",
	"CURSOR_PRIVATE_INFERENCE_TOKEN_LIMIT",
	"CURSOR_PRIVATE_INFERENCE_API_SHAPE",
	"KOBASHI_GROK_API_KEY",
	"KOBASHI_GROK_MANAGED_PROFILE",
	"GROK_HOME",
	"ELECTRON_RUN_AS_NODE",
}

func (l *desktopLauncher) windowsGrokBuildCandidatePaths() []string {
	local := filepath.Join(l.Home, "AppData", "Local")
	if home, err := os.UserHomeDir(); err == nil && sameDesktopPath(home, l.Home) && os.Getenv("LOCALAPPDATA") != "" {
		local = os.Getenv("LOCALAPPDATA")
	}
	roots := []string{
		filepath.Join(local, "Programs", "cursor"),
		filepath.Join(local, "Programs", "Grok Build"),
		filepath.Join(local, "Programs", "GrokBuild"),
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if base := os.Getenv(key); base != "" {
			roots = append(roots,
				filepath.Join(base, "cursor"),
				filepath.Join(base, "Grok Build"),
				filepath.Join(base, "GrokBuild"),
			)
		}
	}
	paths := []string{}
	for _, root := range roots {
		path := filepath.Join(root, "Cursor.exe")
		if l.Exists(path) {
			paths = append(paths, path)
		}
	}
	return paths
}

func (l *desktopLauncher) windowsGrokBuildExecutable(ctx context.Context) (*grokBuildInstall, error) {
	candidates := l.windowsGrokBuildCandidatePaths()
	if len(candidates) == 0 {
		return nil, errors.New("desktop_not_found")
	}
	installs := make(map[string]*grokBuildInstall, len(candidates))
	for _, path := range candidates {
		installs[path] = snapshotGrokBuild(path, filepath.Join(filepath.Dir(path), "resources", "app", "product.json"))
	}
	payload, _ := json.Marshal(candidates)
	env := replaceLaunchEnv(os.Environ(), map[string]string{"KOBASHI_GROK_BUILD_CANDIDATES": string(payload)})
	text, err := l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsGrokBuildIdentity}, env)
	if err != nil {
		return nil, err
	}
	var rows []object
	if json.Unmarshal([]byte(strings.TrimPrefix(text, "\ufeff")), &rows) != nil {
		return nil, errors.New("launch_failed")
	}
	for _, row := range rows {
		path := str(row["executable"])
		for _, candidate := range candidates {
			if sameWindowsExecutable(path, candidate) {
				if !installs[candidate].unchanged() {
					return nil, errors.New("launch_failed")
				}
				return installs[candidate], nil
			}
		}
	}
	return nil, errors.New("desktop_not_found")
}

func windowsCommandLineHasGrokProfile(commandLine, userData string) bool {
	normalize := func(value string) string {
		return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(value, `\\?\`), "/", `\`))
	}
	line, data := normalize(commandLine), normalize(userData)
	needles := []string{"--user-data-dir=" + data, `--user-data-dir="` + data + `"`}
	for _, needle := range needles {
		for offset := 0; ; {
			index := strings.Index(line[offset:], needle)
			if index < 0 {
				break
			}
			index += offset
			end := index + len(needle)
			beforeOK := index == 0 || line[index-1] == '"' || line[index-1] == ' ' || line[index-1] == '\t'
			afterOK := end == len(line) || line[end] == '"' || line[end] == ' ' || line[end] == '\t'
			if beforeOK && afterOK {
				return true
			}
			offset = index + 1
		}
	}
	return false
}

func managedGrokBuildRow(row object, executable, userData string) bool {
	return number(row["pid"]) > 0 && sameWindowsExecutable(str(row["executable"]), executable) &&
		windowsCommandLineHasGrokProfile(str(row["commandLine"]), userData)
}

func (l *desktopLauncher) windowsGrokBuildRows(ctx context.Context) ([]object, error) {
	return l.windowsJSON(ctx, windowsGrokBuildProcesses)
}

func (l *desktopLauncher) activateWindowsGrokBuild(ctx context.Context, row object, executable, userData string) (bool, error) {
	target := object{"pid": row["pid"], "executable": executable, "userData": userData}
	env := replaceLaunchEnv(os.Environ(), map[string]string{"KOBASHI_GROK_BUILD_TARGET": string(jsonBytes(target))})
	text, err := l.Run(ctx, "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", windowsGrokBuildActivate}, env)
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(text) {
	case "activated":
		return true, nil
	case "launch_pending":
		return false, nil
	default:
		return false, errors.New("launch_failed")
	}
}

func grokBuildManagedPaths(root, config string) (home, userData, extensions string, err error) {
	root, err = filepath.Abs(root)
	if err != nil || !filepath.IsAbs(config) {
		return "", "", "", errors.New("profile_conflict")
	}
	relative, relErr := filepath.Rel(root, config)
	if relErr != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", "", errors.New("profile_conflict")
	}
	if checkGrokFile(config, false) != nil {
		return "", "", "", errors.New("profile_conflict")
	}
	home = filepath.Join(root, "windows-home")
	userData = filepath.Join(root, "windows-user-data")
	extensions = filepath.Join(root, "windows-extensions")
	for _, path := range []string{home, userData, extensions, filepath.Join(home, "AppData", "Roaming"), filepath.Join(home, "AppData", "Local")} {
		if err = os.MkdirAll(path, 0700); err != nil {
			return "", "", "", err
		}
	}
	return home, userData, extensions, nil
}

func (l *desktopLauncher) openWindowsGrokBuild(ctx context.Context) (object, error) {
	ready := func() bool { return ctx.Err() == nil && l.Ready != nil && l.Ready() }
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	app, err := l.windowsGrokBuildExecutable(ctx)
	if err != nil {
		return nil, err
	}
	executable := app.executable
	if l.PrepareGrokBuild == nil {
		return nil, errors.New("profile_unavailable")
	}
	root, config, key, err := l.PrepareGrokBuild(ctx)
	if err != nil {
		return nil, err
	}
	if key == "" || !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	home, userData, extensions, err := grokBuildManagedPaths(root, config)
	if err != nil {
		return nil, err
	}
	env := removeLaunchEnvironment(os.Environ(), grokBuildLaunchEnvironment)
	env = replaceLaunchEnv(env, map[string]string{
		"HOME":                               home,
		"USERPROFILE":                        home,
		"APPDATA":                            filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":                       filepath.Join(home, "AppData", "Local"),
		"CURSOR_PRIVATE_INFERENCE_CONFIG":    config,
		grokBuildGatewayKeyEnv:               key,
		"KOBASHI_GROK_MANAGED_PROFILE":       "1",
		"NoDefaultCurrentDirectoryInExePath": "1",
	})
	args := []string{"--user-data-dir=" + userData, "--extensions-dir=" + extensions, "--new-window"}
	rows, err := l.windowsGrokBuildRows(ctx)
	if err != nil {
		return nil, err
	}
	state := "opened"
	for _, row := range rows {
		if managedGrokBuildRow(row, executable, userData) {
			state = "already_running"
			break
		}
	}
	if state == "opened" {
		start := l.Start
		if start == nil {
			start = startDesktop
		}
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		if !app.unchanged() {
			return nil, errors.New("launch_failed")
		}
		if err = start(ctx, executable, args, env); err != nil {
			return nil, err
		}
		rows = nil
	}
	// A managed process can be between windows during an update. Wait for
	// it as we do on first launch, without starting a second instance.
	deadline := time.Now().Add(8 * time.Second)
	for {
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		if rows == nil {
			rows, err = l.windowsGrokBuildRows(ctx)
			if err != nil {
				return nil, err
			}
		}
		for _, row := range rows {
			if managedGrokBuildRow(row, executable, userData) {
				if !app.unchanged() {
					return nil, errors.New("launch_failed")
				}
				activated, activateErr := l.activateWindowsGrokBuild(ctx, row, executable, userData)
				if activateErr != nil {
					return nil, activateErr
				}
				if !activated {
					continue
				}
				return object{"state": state, "profile": "kobashi"}, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, errors.New("launch_pending")
		}
		if err = l.Wait(ctx); err != nil {
			return nil, err
		}
		rows = nil
	}
}
