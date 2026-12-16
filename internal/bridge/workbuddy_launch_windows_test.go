package bridge

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the production JSON handoff and PowerShell verifier on Windows.
// The script ends before window enumeration, native activation or launch.
func TestWorkBuddyUpgradeWindowsLaunchSnapshot(t *testing.T) {
	home := t.TempDir()
	var rows []workbuddyInstall
	for _, fixture := range []struct{ dir, edition, name, snapshot, record, runtime string }{
		{"AI", workbuddyInternational, "WorkBuddyAI", "17.0.1-rc.2+123", "healthy 17.0.1-rc.2+123", "WorkBuddyAI-app.exe"},
		{"domestic", workbuddyDomestic, "WorkBuddy", "4.8.1", "healthy 4.8.1", "WorkBuddy-app.exe"},
		{"switched", workbuddyDomestic, "WorkBuddy", "4.8.1", "healthy 90.0.0", "WorkBuddy-app.exe"},
		{"staged", workbuddyDomestic, "WorkBuddy", "4.8.1", "staged 4.8.1", "WorkBuddy-app.exe"},
		{"wrong runtime", workbuddyInternational, "WorkBuddyAI", "7.1", "healthy 7.1", "WorkBuddy-app.exe"},
	} {
		root := filepath.Join(home, "WorkBuddy "+fixture.dir)
		for path, body := range map[string]string{
			filepath.Join(root, fixture.name+".exe"):                           "launcher",
			filepath.Join(root, "activation.record"):                           "WB-ACTIVATION-1 1 " + fixture.record,
			filepath.Join(root, "versions", fixture.snapshot, fixture.runtime): "runtime",
			filepath.Join(root, "versions", "90.0.0", fixture.name+"-app.exe"): "other runtime",
		} {
			if err := writeAtomic(path, []byte(body)); err != nil {
				t.Fatal(err)
			}
		}
		rows = append(rows, workbuddyInstall{Edition: fixture.edition, Root: root, Version: fixture.snapshot, CanLaunch: true})
	}
	launcher := &desktopLauncher{
		Platform:            "windows",
		WorkBuddyCandidates: func(context.Context) ([]workbuddyInstall, error) { return rows, nil },
		Run: func(ctx context.Context, file string, args, env []string) (string, error) {
			const check = `
if ($apps.Count -ne 2 -or $apps[0].Spec.Variant -cne 'international' -or $apps[1].Spec.Variant -cne 'domestic') { throw 'wrong targets' }
if ($apps[0].Target.version -cne '17.0.1-rc.2+123' -or $apps[1].Target.version -cne '4.8.1') { throw 'wrong snapshots' }
$candidate = $apps[0]
$other = Join-Path $candidate.VersionsPath '90.0.0\WorkBuddyAI-app.exe'
if (!(OtherWorkBuddyRuntime $candidate $other)) { throw 'missed a stale window' }
if ((OtherWorkBuddyRuntime $candidate $candidate.RuntimePaths[1]) -or (OtherWorkBuddyRuntime $apps[1] $other)) { throw 'wrong runtime comparison' }
$record = Join-Path $candidate.Target.root 'activation.record'
[IO.File]::WriteAllText($record, 'WB-ACTIVATION-1 1 healthy 90.0.0')
if ($null -ne (ActiveWorkBuddyApp $candidate.Spec $candidate.Target)) { throw 'activated a different version' }
if ($null -eq (ActiveWorkBuddyApp $apps[1].Spec $apps[1].Target)) { throw 'other edition disabled' }
'workbuddy_install_pending'
`
			if !strings.HasPrefix(args[len(args)-1], windowsWorkBuddyInspect) || strings.Contains(windowsWorkBuddyInspect, "Start-Process") {
				t.Fatal("PowerShell verifier must be isolated from the launcher")
			}
			args[len(args)-1] = windowsWorkBuddyInspect + check
			text, err := boundedLaunch(ctx, file, args, env)
			if err != nil {
				t.Fatalf("PowerShell install validation: %v, %s", err, text)
			}
			return text, nil
		},
	}
	if _, err := launcher.openWorkBuddy(t.Context()); err == nil || err.Error() != "workbuddy_install_pending" {
		t.Fatalf("unexpected launch state after update: %v", err)
	}
}
