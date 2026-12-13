package bridge

// The domestic WorkBuddy and international WorkBuddy AI clients are separate
// Electron products. Discover only their exact launch/runtime identities,
// prefer the topmost existing window across both editions, and otherwise keep
// the established international-first launch order. Never stop either client.
const windowsWorkBuddyOpen = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$local = [Environment]::GetFolderPath('LocalApplicationData')
$specs = @(
  [pscustomobject]@{
    Variant = 'international'
    Roots = @(
      (Join-Path $local 'Programs\WorkBuddy AI'),
      (Join-Path $local 'Programs\WorkBuddyAI'),
      (Join-Path $local 'WorkBuddy AI')
    )
    Launcher = 'WorkBuddyAI.exe'
    Runtime = 'WorkBuddyAI-app.exe'
    ProcessNames = @('WorkBuddyAI', 'WorkBuddyAI-app')
  },
  [pscustomobject]@{
    Variant = 'domestic'
    Roots = @(
      (Join-Path $local 'Programs\WorkBuddy'),
      (Join-Path $local 'WorkBuddy')
    )
    Launcher = 'WorkBuddy.exe'
    Runtime = 'WorkBuddy-app.exe'
    ProcessNames = @('WorkBuddy', 'WorkBuddy-app')
  }
)
foreach ($programs in @($env:ProgramFiles, ${env:ProgramFiles(x86)})) {
  if ($programs) {
    $specs[0].Roots += (Join-Path $programs 'WorkBuddy AI')
    $specs[1].Roots += (Join-Path $programs 'WorkBuddy')
  }
}
$uninstallPatterns = @(
  'Registry::HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'Registry::HKEY_LOCAL_MACHINE\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'Registry::HKEY_LOCAL_MACHINE\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*'
)
$registryRoots = @{ international = @(); domestic = @() }
foreach ($entry in @(Get-ItemProperty -Path $uninstallPatterns -ErrorAction SilentlyContinue)) {
  $root = [Environment]::ExpandEnvironmentVariables([string]$entry.InstallLocation).Trim().Trim('"')
  if (!$root -or $root.Contains([char]0) -or $root.Contains([char]13) -or $root.Contains([char]10)) { continue }
  if ($entry.DisplayName -eq 'WorkBuddy AI' -or $entry.DisplayName -eq 'WorkBuddyAI') {
    $registryRoots.international += $root
  } elseif ($entry.DisplayName -eq 'WorkBuddy') {
    $registryRoots.domestic += $root
  }
}
$specs[0].Roots += @($registryRoots.international | Sort-Object -Unique)
$specs[1].Roots += @($registryRoots.domestic | Sort-Object -Unique)
function PlainInstallItem([string]$path, [bool]$directory) {
  if (!$path -or $path -notmatch '^[A-Za-z]:[\\/]' -or $path.StartsWith('\\')) { return $false }
  $item = Get-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue
  if (!$item) { return $false }
  $cursor = $item
  while ($null -ne $cursor) {
    if ($cursor.Attributes -band [IO.FileAttributes]::ReparsePoint) { return $false }
    $cursor = $cursor.Parent
  }
  if ($directory) { return [bool]$item.PSIsContainer }
  return !$item.PSIsContainer
}
function ReviewedWorkBuddyApp($spec, [string]$root) {
  try { $root = [IO.Path]::GetFullPath($root) } catch { return $null }
  $record = Join-Path $root 'activation.record'
  if (!(PlainInstallItem $root $true) -or !(PlainInstallItem $record $false)) { return $null }
  $fields = @((Get-Content -LiteralPath $record -Raw -Encoding UTF8 -ErrorAction SilentlyContinue) -split '\s+' | Where-Object { $_ })
  if ($fields.Count -lt 4 -or $fields[0] -ne 'WB-ACTIVATION-1' -or $fields[2] -ne 'healthy' -or $fields[3] -ne '5.12.3') { return $null }
  $versions = Join-Path $root 'versions'
  $versionRoot = Join-Path $versions $fields[3]
  $launcher = Join-Path $root $spec.Launcher
  $runtime = Join-Path $versionRoot $spec.Runtime
  if (!(PlainInstallItem $versions $true) -or !(PlainInstallItem $versionRoot $true) -or
      !(PlainInstallItem $launcher $false) -or !(PlainInstallItem $runtime $false)) { return $null }
  return [pscustomobject]@{
    Variant = $spec.Variant
    LauncherPath = $launcher
    RuntimePaths = @($launcher, $runtime)
    ProcessNames = $spec.ProcessNames
  }
}
$apps = @()
foreach ($spec in $specs) {
  $seenRoots = @{}
  foreach ($root in $spec.Roots) {
    if ($seenRoots.ContainsKey($root)) { continue }
    $seenRoots[$root] = $true
    $app = ReviewedWorkBuddyApp $spec $root
    if ($null -ne $app -and !($apps.LauncherPath -contains $app.LauncherPath)) { $apps += $app }
  }
}
if (!$apps.Count) { 'desktop_not_found'; return }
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
  $window = $selected.Process.MainWindowHandle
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
  $selected = $apps[0]
  Start-Process -FilePath $selected.LauncherPath -WorkingDirectory (Split-Path -Parent $selected.LauncherPath)
}
$deadline = [DateTime]::UtcNow.AddSeconds(8)
do {
  $after = @(DesktopWindows $selected)
  if ($after.Count) {
    'opened'
    return
  }
  Start-Sleep -Milliseconds 200
} while ([DateTime]::UtcNow -lt $deadline)
'launch_pending'
`
