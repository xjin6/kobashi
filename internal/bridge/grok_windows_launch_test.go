package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrokBuildPrivateConfigUsesCurrentCursorContractWithoutStoredSecret(t *testing.T) {
	responses := profileTestRow("grok-responses")
	chat := profileTestRow("grok-chat")
	chat["supported_endpoints"] = []any{"/chat/completions"}
	chat["reasoning_efforts"] = []any{}
	providers, err := grokDesktopProviders(object{"data": []any{responses, chat}})
	if err != nil {
		t.Fatal(err)
	}
	legacy := grokProfileConfig(providers, "http://127.0.0.1:18924/v1", "literal-secret", nil)
	config, err := grokBuildPrivateConfig(legacy)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`owner = "grok-build-v1"`,
		`env_key = "KOBASHI_GROK_API_KEY"`,
		`api_backend = "responses"`,
		`api_backend = "chat_completions"`,
		`context_window = 500000`,
		`vision = true`,
		`[[model."kobashi-responses__1".reasoning_efforts]]`,
		`supports_reasoning_effort = false`,
	} {
		if !strings.Contains(config, required) {
			t.Fatalf("missing %q:\n%s", required, config)
		}
	}
	for _, forbidden := range []string{"literal-secret", "api_key =", `api_backend = "chat"`, "app_parent_provider", "app_models"} {
		if strings.Contains(config, forbidden) {
			t.Fatalf("legacy/private value %q survived:\n%s", forbidden, config)
		}
	}
	if strings.Count(config, "env_key = ") != 2 || !grokBuildOwnedConfig(config) {
		t.Fatal("private model rows were duplicated or ownership was lost", config)
	}
}

func TestGrokBuildPrivateConfigOwnershipFailsClosed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "grok-build-desktop")
	providers, err := grokDesktopProviders(profileTestCatalog("grok-4.6"))
	if err != nil {
		t.Fatal(err)
	}
	source := grokProfileConfig(providers, "http://127.0.0.1:18924/v1", "must-not-be-persisted", nil)
	if path, err := ensureGrokBuildPrivateConfig(root, source); err != nil {
		t.Fatal(err)
	} else {
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "must-not-be-persisted") || !grokBuildOwnedConfig(string(data)) {
			t.Fatal("unsafe private config", err, string(data))
		}
		foreign := []byte("[models]\ndefault = \"personal\"\n")
		if err = writeAtomic(path, foreign); err != nil {
			t.Fatal(err)
		}
		if _, err = ensureGrokBuildPrivateConfig(root, source); err == nil || err.Error() != "profile_conflict" {
			t.Fatal("foreign private config was accepted", err)
		}
		after, _ := os.ReadFile(path)
		if string(after) != string(foreign) {
			t.Fatal("foreign private config was overwritten")
		}
	}
}

func TestPrepareGrokBuildProfilePersistsNoLiteralGatewayKey(t *testing.T) {
	a := testApp(t, nil)
	prepareServiceApp(a, []object{serviceTestModel("grok-4.7", "xAI", "/responses")})
	root, config, key, err := a.PrepareGrokBuildProfile(context.Background())
	if err != nil || key == "" || root != a.path("grok-build-desktop") {
		t.Fatal(root, config, err)
	}
	err = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(data), key) || filepath.Base(path) == "config.toml" {
			t.Fatalf("Windows Grok Build profile persisted a literal key or legacy config: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowsGrokBuildLauncherUsesVerifiedIsolatedProfileBesidePersonalWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("CURSOR_PRIVATE_INFERENCE_API_KEY", "ambient-secret")
	t.Setenv("KOBASHI_GROK_API_KEY", "ambient-gateway-key")
	executable := filepath.Join(home, "AppData", "Local", "Programs", "cursor", "Cursor.exe")
	if err := os.MkdirAll(filepath.Dir(executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".kobashi", "grok-desktop")
	config := filepath.Join(root, "agent-home", "grok-build-private-inference.toml")
	if err := os.MkdirAll(filepath.Dir(config), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("[kobashi]\nowner=\"grok-build-v1\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	userData := filepath.Join(root, "windows-user-data")
	started, starts, activations, prepares := false, 0, 0, 0
	l := &desktopLauncher{
		Platform: "windows",
		Home:     home,
		Exists:   desktopExists,
		Ready:    func() bool { return true },
		Wait:     func(context.Context) error { return nil },
		PrepareGrokBuild: func(context.Context) (string, string, string, error) {
			prepares++
			return root, config, "managed-gateway-key", nil
		},
	}
	l.Start = func(_ context.Context, file string, args, env []string) error {
		starts++
		if file != executable || !contains(args, "--user-data-dir="+userData) ||
			!contains(args, "--extensions-dir="+filepath.Join(root, "windows-extensions")) || !contains(args, "--new-window") {
			t.Fatal("unexpected managed launch", file, args)
		}
		values := map[string]string{}
		for _, entry := range env {
			key, value, _ := strings.Cut(entry, "=")
			values[strings.ToUpper(key)] = value
		}
		if values["CURSOR_PRIVATE_INFERENCE_CONFIG"] != config || values[grokBuildGatewayKeyEnv] != "managed-gateway-key" ||
			values["KOBASHI_GROK_MANAGED_PROFILE"] != "1" || values["USERPROFILE"] != filepath.Join(root, "windows-home") {
			t.Fatal("managed environment incomplete", values)
		}
		if values["CURSOR_PRIVATE_INFERENCE_API_KEY"] != "" || values["GROK_HOME"] != "" {
			t.Fatal("ambient private-inference or legacy Grok profile leaked", values)
		}
		started = true
		return nil
	}
	l.Run = func(_ context.Context, file string, args, env []string) (string, error) {
		if file != "powershell.exe" || len(args) == 0 {
			return "", errors.New("unexpected launch operation")
		}
		switch args[len(args)-1] {
		case windowsGrokBuildIdentity:
			found := false
			for _, entry := range env {
				if payload, ok := strings.CutPrefix(entry, "KOBASHI_GROK_BUILD_CANDIDATES="); ok {
					var candidates []string
					found = json.Unmarshal([]byte(payload), &candidates) == nil && contains(candidates, executable)
				}
			}
			if !found {
				t.Fatal("identity candidates were not passed out-of-band")
			}
			return string(jsonBytes([]object{{"executable": executable}})), nil
		case windowsGrokBuildProcesses:
			rows := []object{{"pid": 11, "executable": executable, "commandLine": `"` + executable + `"`}}
			if started {
				rows = append(rows, object{"pid": 42, "executable": executable, "commandLine": `"` + executable + `" "--user-data-dir=` + userData + `"`})
			}
			return string(jsonBytes(rows)), nil
		case windowsGrokBuildActivate:
			activations++
			for _, entry := range env {
				if strings.HasPrefix(entry, "KOBASHI_GROK_BUILD_TARGET=") && strings.Contains(entry, `"pid":42`) {
					return "activated", nil
				}
			}
			return "", errors.New("managed activation target missing")
		}
		return "", errors.New("unexpected script")
	}
	result, err := l.openWindowsGrokBuild(context.Background())
	if err != nil || result["state"] != "opened" || result["profile"] != "kobashi" || starts != 1 || activations != 1 || prepares != 1 {
		t.Fatal(result, err, starts, prepares)
	}
	result, err = l.openWindowsGrokBuild(context.Background())
	if err != nil || result["state"] != "already_running" || starts != 1 || activations != 2 || prepares != 2 {
		t.Fatal(result, err, starts, activations, prepares)
	}
}

func TestWindowsGrokBuildLauncherRejectsOrdinaryCursorAndProfileLookalikes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	executable := filepath.Join(home, "AppData", "Local", "Programs", "cursor", "Cursor.exe")
	if err := os.MkdirAll(filepath.Dir(executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("ordinary-cursor"), 0600); err != nil {
		t.Fatal(err)
	}
	prepared := false
	l := &desktopLauncher{Platform: "windows", Home: home, Exists: desktopExists, Ready: func() bool { return true },
		PrepareGrokBuild: func(context.Context) (string, string, string, error) {
			prepared = true
			return "", "", "", nil
		},
		Run: func(context.Context, string, []string, []string) (string, error) { return "[]", nil }}
	if _, err := l.openWindowsGrokBuild(context.Background()); err == nil || err.Error() != "desktop_not_found" || prepared {
		t.Fatal("ordinary Cursor was accepted", err, prepared)
	}
	profile := `C:\Users\example\.kobashi\grok-build-desktop\windows-user-data`
	for command, want := range map[string]bool{
		`Cursor.exe "--user-data-dir=` + profile + `"`:        true,
		`Cursor.exe --user-data-dir="` + profile + `"`:        true,
		`Cursor.exe --user-data-dir=` + profile + `-personal`: false,
		`Cursor.exe --user-data-dir=C:\Users\example\Cursor`:  false,
	} {
		if got := windowsCommandLineHasGrokProfile(command, profile); got != want {
			t.Fatal(command, got, want)
		}
	}
	for _, marker := range []string{"ProductName -ne 'Grok Build'", "Get-AuthenticodeSignature", "$signature.Status -ne 'Valid'", `O="Anysphere, Inc\."`, "$product.nameDisplay -ne 'Grok Build'", "$product.displayBrand -ne 'grok-build'"} {
		if !strings.Contains(windowsGrokBuildIdentity, marker) {
			t.Fatal("identity script lost required evidence", marker)
		}
	}
	for _, marker := range []string{"GetForegroundWindow", "activation_failed"} {
		if !strings.Contains(windowsGrokBuildActivate, marker) {
			t.Fatal("activation script lost visible-foreground verification", marker)
		}
	}
}

func TestWindowsGrokBuildExistingManagedProcessActivationFailureDoesNotRelaunch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	executable := filepath.Join(home, "AppData", "Local", "Programs", "cursor", "Cursor.exe")
	if err := os.MkdirAll(filepath.Dir(executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, ".kobashi", "grok-build-desktop")
	config := filepath.Join(root, "private-inference.toml")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("[kobashi]\nowner=\"grok-build-v1\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	userData := filepath.Join(root, "windows-user-data")
	starts := 0
	l := &desktopLauncher{
		Platform: "windows", Home: home, Exists: desktopExists, Ready: func() bool { return true },
		Wait:  func(context.Context) error { return nil },
		Start: func(context.Context, string, []string, []string) error { starts++; return nil },
		PrepareGrokBuild: func(context.Context) (string, string, string, error) {
			return root, config, "key", nil
		},
	}
	l.Run = func(_ context.Context, _ string, args, _ []string) (string, error) {
		switch args[len(args)-1] {
		case windowsGrokBuildIdentity:
			return string(jsonBytes([]object{{"executable": executable}})), nil
		case windowsGrokBuildProcesses:
			return string(jsonBytes([]object{{"pid": 42, "executable": executable, "commandLine": `"` + executable + `" "--user-data-dir=` + userData + `"`}})), nil
		case windowsGrokBuildActivate:
			return "activation_failed", nil
		}
		return "", errors.New("unexpected script")
	}
	if _, err := l.openWindowsGrokBuild(context.Background()); err == nil || err.Error() != "launch_failed" || starts != 0 {
		t.Fatal("failed activation relaunched or reported success", err, starts)
	}
}
