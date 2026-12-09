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
$apps = @()
foreach ($spec in $specs) {
  foreach ($root in $spec.Roots) {
    $launcher = Join-Path $root $spec.Launcher
    if (!(Test-Path -LiteralPath $launcher -PathType Leaf)) { continue }
    $runtimePaths = @($launcher)
    foreach ($container in @((Join-Path $root 'versions'), $root)) {
      Get-ChildItem -LiteralPath $container -Directory -ErrorAction SilentlyContinue |
        Where-Object { $container -ne $root -or $_.Name -Match '^app-' } | ForEach-Object {
          $runtime = Join-Path $_.FullName $spec.Runtime
          if (Test-Path -LiteralPath $runtime -PathType Leaf) { $runtimePaths += $runtime }
        }
    }
    if (!($apps.LauncherPath -contains $launcher)) {
      $apps += [pscustomobject]@{
        Variant = $spec.Variant
        LauncherPath = $launcher
        RuntimePaths = @($runtimePaths | Select-Object -Unique)
        ProcessNames = $spec.ProcessNames
      }
    }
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
