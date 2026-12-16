package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWindowsCodexCatalogPrefersInstalledCLIOverUpdatedCache(t *testing.T) {
	local := t.TempDir()
	current := filepath.Join(local, "Programs", "OpenAI", "Codex", "bin", "codex.exe")
	root := filepath.Join(local, "OpenAI", "Codex", "bin")
	older := filepath.Join(root, "old", "codex.exe")
	newer := filepath.Join(root, "new", "codex.exe")
	for i, name := range []string{current, older, newer} {
		if err := writeAtomic(name, []byte("fixture")); err != nil {
			t.Fatal(err)
		}
		when := time.Unix(1600000000+int64(i), 0)
		if err := os.Chtimes(name, when, when); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "partial", "codex.exe"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := windowsCatalogCommands(local); !reflect.DeepEqual(got, []string{current, newer, older}) {
		t.Fatal("installed CLI should precede extracted cache versions", got)
	}
}

func TestCodexCatalogSkipsBrokenUpgradeCandidates(t *testing.T) {
	for _, broken := range []string{"unavailable", "{}", `{"models":[]}`, `{"models":[{"display_name":"no model id"}]}`} {
		var calls []string
		models, err := readCatalogCandidates(t.Context(), []string{"current", "old", "unused"}, func(ctx context.Context, name string) ([]byte, error) {
			calls = append(calls, name)
			if name == "current" {
				if broken == "unavailable" {
					return nil, errors.New("install in progress")
				}
				return []byte(broken), nil
			}
			return jsonBytes(object{"models": []object{fallbackModel("gpt-test", "test", 1)}}), nil
		})
		if err != nil || len(models) != 1 || models[0]["slug"] != "gpt-test" || strings.Join(calls, ",") != "current,old" {
			t.Fatalf("fallback after %s: %v, %v", broken, calls, err)
		}
	}
}

func TestCodexUpgradeProcessIdentification(t *testing.T) {
	exe := `C:\Program Files\OpenAI\Codex\bin\codex.exe`
	for _, prefix := range []string{exe, `"` + exe + `"`} {
		for _, args := range []string{"debug models --bundled", "exec run", "app-server generate-ts", "--version", "--type=renderer"} {
			if processClient(processInfo{Executable: exe, Started: "1", Command: prefix + " " + args}) {
				t.Fatal("helper misclassified as a new session", args)
			}
		}
	}
	// A partial Windows snapshot during an update must not manufacture
	// a stop and a second startup for a client seen on both sides of it.
	old := map[string]bool{"101:42": true}
	unreadable := processInfo{PID: 101, Name: "Codex.exe", Started: "42"}
	next, started, stopped := codexClientChanges([]processInfo{unreadable}, old)
	if started || stopped || !next["101:42"] {
		t.Fatal("intermittent metadata lost client", next)
	}
	newApp := processInfo{PID: 102, Name: "ChatGPT.exe", Started: "44", Command: "ChatGPT.exe"}
	next, started, stopped = codexClientChanges([]processInfo{unreadable, newApp}, next)
	if !started || stopped || !next["102:44"] {
		t.Fatal("missed replacement app", next)
	}
	if _, started, stopped = codexClientChanges(nil, next); started || !stopped {
		t.Fatal("missed real exit")
	}
}

func TestCodexStoreUpdateBetweenDiscoveryAndActivation(t *testing.T) {
	const id = "OpenAI.Codex_example!App"
	const old = `C:\WindowsApps\OpenAI.Codex_1.2.3.0_x64\app\Codex.exe`
	const updated = `C:\WindowsApps\OpenAI.Codex_1.2.4.0_x64\app\ChatGPT.exe`
	for _, currentID := range []string{id, "OpenAI.Codex_other!App"} {
		activations, lookups := 0, 0
		l := desktopLauncher{Platform: "windows", Home: t.TempDir(), Exists: func(path string) bool { return path == old || path == updated }, Wait: func(context.Context) error { return context.Canceled }}
		l.Run = func(ctx context.Context, command string, args, env []string) (string, error) {
			switch args[len(args)-1] {
			case windowsCodexDiscovery:
				lookups++
				appID, path := id, old
				if activations > 0 {
					appID, path = currentID, updated
				}
				return string(jsonBytes([]object{{"appId": appID, "executable": path}})), nil
			case windowsCodexActivate:
				activations++
				return "", nil
			case windowsCodexProcesses:
				if activations == 0 {
					return "[]", nil
				}
				return string(jsonBytes([]object{{"pid": 21, "executable": updated}})), nil
			default:
				return "", errors.New("unexpected command")
			}
		}
		result, err := l.openWindowsCodex(t.Context())
		if lookups != 2 || activations != 1 {
			t.Fatal("unexpected discovery or relaunch", lookups, activations)
		}
		if currentID == id && (err != nil || result["state"] != "opened") {
			t.Fatal(result, err)
		}
		if currentID != id && !errors.Is(err, context.Canceled) {
			t.Fatal("accepted another Store identity", result, err)
		}
	}
}
