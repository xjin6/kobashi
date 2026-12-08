package bridge

// WorkBuddy AI is a standalone Electron desktop on Windows. The script only
// discovers exact known executable names, focuses an existing top-level window
// or starts the selected executable; it never stops another instance.
const windowsWorkBuddyOpen = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$local = [Environment]::GetFolderPath('LocalApplicationData')
$roots = @(
  (Join-Path $local 'Programs\WorkBuddy AI'),
  (Join-Path $local 'Programs\WorkBuddyAI'),
  (Join-Path $local 'WorkBuddy AI')
)
foreach ($programs in @($env:ProgramFiles, ${env:ProgramFiles(x86)})) {
  if ($programs) {
    $roots += (Join-Path $programs 'WorkBuddy AI')
  }
}
$names = @('WorkBuddyAI.exe')
$paths = @()
foreach ($root in $roots) {
  foreach ($name in $names) {
    $candidate = Join-Path $root $name
    if (Test-Path -LiteralPath $candidate -PathType Leaf) { $paths += $candidate }
  }
  Get-ChildItem -LiteralPath $root -Directory -ErrorAction SilentlyContinue |
    Where-Object Name -Match '^app-' | ForEach-Object {
      foreach ($name in $names) {
        $candidate = Join-Path $_.FullName $name
        if (Test-Path -LiteralPath $candidate -PathType Leaf) { $paths += $candidate }
      }
    }
}
$paths = @($paths | Select-Object -Unique)
if (!$paths.Count) { 'desktop_not_found'; return }
function DesktopWindows($candidates) {
  Get-Process -Name WorkBuddyAI,WorkBuddy,'WorkBuddy-app' -ErrorAction SilentlyContinue |
    Where-Object { $_.Path -and $candidates -contains $_.Path -and $_.MainWindowHandle -ne [IntPtr]::Zero }
}
$before = @(DesktopWindows $paths)
$exe = if ($before.Count) { $before[0].Path } else { $paths[0] }
if ($before.Count) {
  Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class KobashiWorkBuddyActivation {
  [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr handle);
  [DllImport("user32.dll")] public static extern bool ShowWindowAsync(IntPtr handle, int command);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr handle);
}
'@
  $window = $before[0].MainWindowHandle
  if ([KobashiWorkBuddyActivation]::IsIconic($window)) {
    [void][KobashiWorkBuddyActivation]::ShowWindowAsync($window, 9)
  }
  [void][KobashiWorkBuddyActivation]::SetForegroundWindow($window)
} else {
  Start-Process -FilePath $exe -WorkingDirectory (Split-Path -Parent $exe)
}
$deadline = [DateTime]::UtcNow.AddSeconds(8)
do {
  $after = @(DesktopWindows @($exe))
  if ($after.Count) {
    if (@($after | Where-Object { $before.Id -contains $_.Id }).Count) { 'already_running' } else { 'opened' }
    return
  }
  Start-Sleep -Milliseconds 200
} while ([DateTime]::UtcNow -lt $deadline)
'launch_pending'
`
