package bridge

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageMCPConfigOwnership(t *testing.T) {
	base := "model_provider = \"openai\"\n\n[mcp_servers.other]\ncommand = \"other\"\n"
	command := `C:\Program Files\Kobashi\Kobashi.exe`
	args := []string{"--image-mcp", "quoted value"}
	live := injectConfigOptions(base, 18921, "/catalog", true, command, args)
	if !strings.Contains(live, `command = "C:\\Program Files\\Kobashi\\Kobashi.exe"`) || !strings.Contains(live, `KOBASHI_IMAGE_OWNER = "v1"`) || !managedConfig(live) {
		t.Fatal(live)
	}
	if again := injectConfigOptions(live, 18921, "/catalog", true, command, args); again != live {
		t.Fatal("reinjection not idempotent", again)
	}
	live += "\n[mcp_servers.new]\ncommand = \"new\"\n"
	restored := restoreConfig(live, base, "/catalog")
	if strings.Contains(restored, "kobashi_image") || !strings.Contains(restored, "mcp_servers.new") || !strings.Contains(restored, `model_provider = "openai"`) {
		t.Fatal(restored)
	}
	for _, table := range []string{`mcp_servers.kobashi_image`, `"mcp_servers"."kobashi_image"`, `'mcp_servers'.'kobashi_image'`} {
		user := "[" + table + "]\ncommand = \"user\"\n"
		out := injectConfigOptions(user, 18921, "", true, command, args)
		if strings.Contains(out, imageMCPMarker) || !strings.Contains(out, user) {
			t.Fatal("user MCP overwritten", out)
		}
	}
	legacy := `[mcp_servers.kobashi_image]
command = 'C:\Users\example\Kobashi.exe'
args = ["--image-mcp"]
startup_timeout_sec = 15.0
tool_timeout_sec = 660.0
`
	migrated := injectConfigOptions(legacy, 18921, "", true, command, []string{"--image-mcp", "--bridge-pid", "42"})
	if strings.Count(migrated, "[mcp_servers.kobashi_image]") != 1 || !strings.Contains(migrated, imageMCPMarker) || !strings.Contains(migrated, `"--bridge-pid"`) {
		t.Fatal("legacy managed image MCP was not upgraded", migrated)
	}
	if restored := restoreConfig(migrated, "", ""); strings.Contains(restored, "kobashi_image") {
		t.Fatal("upgraded image MCP was not restored", restored)
	}
	for _, changed := range []string{
		strings.Replace(legacy, `args = ["--image-mcp"]`, `args = ["--image-mcp", "user"]`, 1),
		strings.Replace(legacy, "tool_timeout_sec = 660.0", "tool_timeout_sec = 600.0", 1),
		strings.Replace(legacy, "Kobashi.exe", "Other.exe", 1),
	} {
		out := injectConfigOptions(changed, 18921, "", true, command, []string{"--image-mcp", "--bridge-pid", "42"})
		if strings.Contains(out, imageMCPMarker) || !strings.Contains(out, changed) {
			t.Fatal("similar user image MCP was claimed", out)
		}
	}
}
func TestNativeAuthPreferenceAndRecoveryBackup(t *testing.T) {
	a := testApp(t, nil)
	if native, err := a.nativeAuthPreference(); err != nil || !native {
		t.Fatal(native, err)
	}
	for _, invalid := range []string{`{}`, `{"enabled":"false"}`, `null`, `[]`} {
		if err := writeAtomic(a.path("codex-native-auth.json"), []byte(invalid)); err != nil {
			t.Fatal(err)
		}
		if _, err := a.nativeAuthPreference(); err == nil {
			t.Fatal("invalid preference accepted", invalid)
		}
	}
	if err := writeJSON(a.path("codex-native-auth.json"), object{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if native, err := a.nativeAuthPreference(); err != nil || native {
		t.Fatal(native, err)
	}
	path := filepath.Join(a.options.CodexHome, "auth.json")
	baseline := []byte(`{"OPENAI_API_KEY":"user-key","metadata":"keep"}`)
	if err := writeAtomic(path, baseline); err != nil {
		t.Fatal(err)
	}
	if err := a.injectLegacyAuth(); err != nil {
		t.Fatal(err)
	}
	if err := a.restoreLegacyAuth(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(baseline) {
		t.Fatal(string(data))
	}
}

func TestProxyEnvironmentReinjectionPreservesUserBypass(t *testing.T) {
	a := testApp(t, nil)
	original := "corp.internal,192.168.0.0/16"
	if err := a.writeEnvironment("NO_PROXY", &original); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := a.injectEnvironment(map[string]string{"NO_PROXY": "127.0.0.1,localhost"}); err != nil {
			t.Fatal(err)
		}
	}
	live, _ := a.readEnvironment("NO_PROXY")
	if live == nil || *live != original+",127.0.0.1,localhost" {
		t.Fatal(live)
	}
	if err := a.restoreEnvironment([]string{"NO_PROXY"}); err != nil {
		t.Fatal(err)
	}
	live, _ = a.readEnvironment("NO_PROXY")
	if live == nil || *live != original {
		t.Fatal(live)
	}
}

func TestOfflineFirstLaunchKeepsManagedRouteReadyForNextClient(t *testing.T) {
	a := testApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	a.options.NativeCatalog = func(context.Context, string) ([]object, error) { return nil, nil }
	a.options.Executable = "/synthetic/Kobashi"
	a.state = session{Token: "account", Codex: true}
	if err := a.injectCodex(); err != nil {
		t.Fatal("offline discovery prevented configuration", err)
	}
	live, err := os.ReadFile(filepath.Join(a.options.CodexHome, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(live), `model_provider = "kobashi"`) || !strings.Contains(string(live), "mcp_servers.kobashi_image") {
		t.Fatal(string(live))
	}
	if !strings.Contains(string(live), `"--bridge-pid"`) || !strings.Contains(string(live), `KOBASHI_IMAGE_OWNER = "v1"`) {
		t.Fatal("image helper is not bound to this bridge instance", string(live))
	}
	catalog, err := os.ReadFile(a.path("codex-model-catalog.json"))
	if err != nil || !strings.Contains(string(catalog), "kobashi-no-available-models") {
		t.Fatal("missing safe empty picker", err)
	}
}
