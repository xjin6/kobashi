package bridge

// The domestic WorkBuddy and international WorkBuddy AI clients are separate
// Electron products. Discover only their exact launch/runtime identities,
// prefer the topmost existing window across both editions, and otherwise keep
// the established international-first launch order. Never stop either client.
var windowsWorkBuddyInspect = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$targets = ConvertFrom-Json $env:KOBASHI_WORKBUDDY_TARGETS
Remove-Item Env:KOBASHI_WORKBUDDY_TARGETS
$specs = @(
  [pscustomobject]@{
    Variant = 'international'
    Targets = @($targets.international)
    Launcher = 'WorkBuddyAI.exe'
    Runtime = 'WorkBuddyAI-app.exe'
    ProcessNames = @('WorkBuddyAI', 'WorkBuddyAI-app')
  },
  [pscustomobject]@{
    Variant = 'domestic'
    Targets = @($targets.domestic)
    Launcher = 'WorkBuddy.exe'
    Runtime = 'WorkBuddy-app.exe'
    ProcessNames = @('WorkBuddy', 'WorkBuddy-app')
  }
)
function PlainInstallItem([string]$path, [bool]$directory) {
  if (!$path -or $path -notmatch '^[A-Za-z]:[\\/]' -or $path.StartsWith('\\')) { return $false }
  $item = Get-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue
  if (!$item) { return $false }
  if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { return $false }
  if ($directory) { return [bool]$item.PSIsContainer }
  return !$item.PSIsContainer
}
function ActiveWorkBuddyApp($spec, $target) {
  if (!$target.root -or $target.root -notmatch '^[A-Za-z]:[\\/]' -or
      !$target.version -or $target.version.Length -gt 128 -or
      $target.version -cnotmatch '` + workbuddyVersionText.String() + `') { return $null }
  try { $root = [IO.Path]::GetFullPath($target.root) } catch { return $null }
  $record = Join-Path $root 'activation.record'
  if (!(PlainInstallItem $root $true) -or !(PlainInstallItem $record $false)) { return $null }
  $fields = @((Get-Content -LiteralPath $record -Raw -Encoding UTF8 -ErrorAction SilentlyContinue) -split '\s+' | Where-Object { $_ })
  if ($fields.Count -lt 4 -or $fields[0] -cne 'WB-ACTIVATION-1' -or $fields[2] -cne 'healthy' -or
      ![string]::Equals($fields[3], $target.version, [StringComparison]::Ordinal)) { return $null }
  $versions = Join-Path $root 'versions'
  $versionRoot = Join-Path $versions $target.version
  $launcher = Join-Path $root $spec.Launcher
  $runtime = Join-Path $versionRoot $spec.Runtime
  if (!(PlainInstallItem $versions $true) -or !(PlainInstallItem $versionRoot $true) -or
      !(PlainInstallItem $launcher $false) -or !(PlainInstallItem $runtime $false)) { return $null }
  return [pscustomobject]@{
    Spec = $spec
    Target = $target
    VersionsPath = $versions
    LauncherPath = $launcher
    RuntimePaths = @($launcher, $runtime)
    ProcessNames = $spec.ProcessNames
  }
}
function OtherWorkBuddyRuntime($app, [string]$path) {
  if (!$path -or $app.RuntimePaths -contains $path -or [IO.Path]::GetFileName($path) -ine $app.Spec.Runtime) { return $false }
  $versionDir = [IO.Path]::GetDirectoryName($path)
  return [IO.Path]::GetDirectoryName($versionDir) -ieq $app.VersionsPath
}
$apps = @()
foreach ($spec in $specs) {
  $seenRoots = @{}
  foreach ($target in $spec.Targets) {
    if (!$target.root -or $seenRoots.ContainsKey($target.root)) { continue }
    $seenRoots[$target.root] = $true
    $app = ActiveWorkBuddyApp $spec $target
    if ($null -ne $app -and !($apps.LauncherPath -contains $app.LauncherPath)) { $apps += $app }
  }
}
`

var windowsWorkBuddyOpen = windowsWorkBuddyInspect + `
if (!$apps.Count) { 'workbuddy_install_pending'; return }
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class KobashiWorkBuddyActivation {
  [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr handle);
  [DllImport("user32.dll")] public static extern bool ShowWindowAsync(IntPtr handle, int command);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr handle);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern IntPtr GetTopWindow(IntPtr handle);
  [DllImport("user32.dll")] public static extern IntPtr GetWindow(IntPtr handle, uint command);
}
'@
function DesktopWindows($app) {
  Get-Process -Name $app.ProcessNames -ErrorAction SilentlyContinue |
    Where-Object { $_.Path -and $app.RuntimePaths -contains $_.Path -and $_.MainWindowHandle -ne [IntPtr]::Zero }
}
function WindowRank([IntPtr]$handle) {
  $current = [KobashiWorkBuddyActivation]::GetTopWindow([IntPtr]::Zero)
  for ($rank = 0; $current -ne [IntPtr]::Zero -and $rank -lt 10000; $rank++) {
    if ($current -eq $handle) { return $rank }
    $current = [KobashiWorkBuddyActivation]::GetWindow($current, 2)
  }
  return 10000
}
$running = @()
foreach ($app in $apps) {
  foreach ($process in @(DesktopWindows $app)) {
    $running += [pscustomobject]@{ App = $app; Process = $process; Rank = (WindowRank $process.MainWindowHandle) }
  }
}
if ($running.Count) {
  $selected = @($running | Sort-Object Rank)[0]
  if ($null -eq (ActiveWorkBuddyApp $selected.App.Spec $selected.App.Target)) { 'workbuddy_install_pending'; return }
  $current = Get-Process -Id $selected.Process.Id -ErrorAction SilentlyContinue
  if (!$current -or $selected.App.RuntimePaths -notcontains $current.Path -or
      $current.MainWindowHandle -eq [IntPtr]::Zero -or $current.MainWindowHandle -ne $selected.Process.MainWindowHandle) {
    'workbuddy_install_pending'; return
  }
  $window = $current.MainWindowHandle
  if ([KobashiWorkBuddyActivation]::IsIconic($window)) {
    [void][KobashiWorkBuddyActivation]::ShowWindowAsync($window, 9)
  }
  $requested = [KobashiWorkBuddyActivation]::SetForegroundWindow($window)
  for ($attempt = 0; $attempt -lt 10; $attempt++) {
    if ([KobashiWorkBuddyActivation]::GetForegroundWindow() -eq $window) { 'already_running'; return }
    Start-Sleep -Milliseconds 50
  }
  if (!$requested) { 'launch_failed'; return }
  'launch_failed'
  return
} else {
  $candidate = $apps[0]
  # Starting the launcher can forward to a stale single-instance window.
  foreach ($process in @(Get-Process -Name $candidate.ProcessNames -ErrorAction SilentlyContinue)) {
    if ($process.MainWindowHandle -ne [IntPtr]::Zero -and (OtherWorkBuddyRuntime $candidate $process.Path)) {
      'workbuddy_install_pending'; return
    }
  }
  # Compiling the native activation helper can give the updater time to
  # switch the active version. Check the record again before starting it.
  $selected = ActiveWorkBuddyApp $candidate.Spec $candidate.Target
  if ($null -eq $selected) { 'workbuddy_install_pending'; return }
  Start-Process -FilePath $selected.LauncherPath -WorkingDirectory (Split-Path -Parent $selected.LauncherPath)
}
$deadline = [DateTime]::UtcNow.AddSeconds(8)
do {
  $after = @(DesktopWindows $selected)
  if ($after.Count) {
    if ($null -eq (ActiveWorkBuddyApp $selected.Spec $selected.Target)) { 'workbuddy_install_pending'; return }
    'opened'
    return
  }
  Start-Sleep -Milliseconds 200
} while ([DateTime]::UtcNow -lt $deadline)
if ($null -eq (ActiveWorkBuddyApp $selected.Spec $selected.Target)) { 'workbuddy_install_pending'; return }
'launch_pending'
`
