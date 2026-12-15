package bridge

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func codexConfigFixture(t *testing.T, source string) (*App, string) {
	t.Helper()
	a := testApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("isolated") })
	a.options.NativeCatalog = func(context.Context, string) ([]object, error) { return nil, nil }
	a.options.Executable = "/synthetic/Kobashi"
	a.state = session{Token: "synthetic", Codex: true}
	a.watchOnce.Do(func() {})
	path := filepath.Join(a.options.CodexHome, "config.toml")
	if err := writeAtomic(path, []byte(source)); err != nil {
		t.Fatal(err)
	}
	return a, path
}

func codexConfigText(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestCodexTOMLSemanticOwnership(t *testing.T) {
	for _, cmd := range []string{"/opt/MyKobashi", `C:\Tools\MyKobashi.exe`, "/opt/Other", "/opt/Kobashi"} {
		t.Run(cmd, func(t *testing.T) {
			source := "\ufeff\"model_provider\" = 'other' # previous\r\n"
			keep := "'model_catalog_json' = '/mine'\r\nbase_url = \"http://127.0.0.1:45001/v1\"\r\nMODEL_PROVIDER = 'OTHER'\r\n" +
				"notes = \"\"\"\r\n[model_providers.kobashi]\r\nmodel_provider = 'test'\r\n\"\"\"\r\n" +
				"plugins.mine.enabled = true # keep\r\n[model_providers.other]\r\nname = 'My own'\r\n"
			mcp := "[mcp_servers.kobashi_image]\r\ncommand = '" + cmd + "'\r\nargs = ['--image-mcp']\r\nstartup_timeout_sec = 15\r\ntool_timeout_sec = 660.0\r\n"
			a, path := codexConfigFixture(t, source+keep+mcp)
			for i := 0; i < 2; i++ {
				if err := a.injectCodex(); err != nil {
					t.Fatal(err)
				}
				live := codexConfigText(t, path)
				var decoded object
				if err := toml.Unmarshal([]byte(strings.TrimPrefix(live, "\ufeff")), &decoded); err != nil || decoded["model_provider"] != "kobashi" || decoded["model_catalog_json"] != "/mine" || !strings.Contains(live, strings.Split(keep, "[model_providers.other]")[0]) {
					t.Fatalf("candidate %v: %q", err, live)
				}
				if err := a.injectCodex(); err != nil || codexConfigText(t, path) != live {
					t.Fatal("non-idempotent injection", err)
				}
				if err := a.restoreCodex(); err != nil {
					t.Fatal(err)
				}
				restored := codexConfigText(t, path)
				if !strings.HasPrefix(restored, source) || !strings.Contains(restored, keep) || strings.Contains(restored, mcp) != (cmd != "/opt/Kobashi") {
					t.Fatalf("restored: %q", restored)
				}
			}
		})
	}
}

func TestCodexTOMLReformattedOwner(t *testing.T) {
	base := "model_provider = 'other'\n"
	live := injectConfigOptions(base, 18921, "/catalog", true, "/synthetic/Kobashi", []string{"--image-mcp", "--bridge-pid", "12"})
	live = strings.Replace(live, imageMCPMarker+"\n", "", 1)
	for _, env := range []string{"[mcp_servers.kobashi_image.env]\nKOBASHI_IMAGE_OWNER = 'v1'\n", "env.KOBASHI_IMAGE_OWNER = 'v1'\n"} {
		formatted := strings.Replace(live, "env = { KOBASHI_IMAGE_OWNER = \"v1\" }\n", "", 1) + env
		restored := restoreConfig(formatted, base, "/catalog")
		if strings.Contains(restored, "kobashi_image") || strings.Contains(restored, "bridge-pid") || !strings.Contains(restored, base) {
			t.Errorf("restore %q", restored)
		}
	}
}

func TestCodexTOMLInvalidOrAmbiguousNoMutation(t *testing.T) {
	for _, text := range []string{
		"broken = [\n", "model_provider='x'\n\"model_provider\"='y'\n",
		"model_providers = { personal = { name = 'mine' } }\n",
		"[model_providers.kobashi]\nbase_url = 'http://127.0.0.1:45001/v1'\n",
		"model_providers.kobashi.name = 'personal'\n",
	} {
		a, path := codexConfigFixture(t, text)
		a.state.Codex = true
		err := a.injectCodex()
		a.state.Codex = false
		if err == nil || codexConfigText(t, path) != text {
			t.Errorf("accepted or mutated %q, err %v", text, err)
		}
	}
}

func TestCodexConfigExternalEditAndRecovery(t *testing.T) {
	base := "model_provider = 'other'\n# private text\n[plugins.mine]\nfield = 123\n"
	a, path := codexConfigFixture(t, base)
	if err := a.injectCodex(); err != nil {
		t.Fatal(err)
	}
	before := codexConfigText(t, path)
	journal := codexConfigText(t, a.codexJournalPath())
	if strings.Contains(journal, "private text") || strings.Contains(journal, "plugins.mine") {
		t.Fatal("unrelated configuration entered recovery journal")
	}
	changed := strings.Replace(before, "name = \"Kobashi\"", "name = 'external'", 1)
	changed = strings.Replace(changed, "field = 123", "field = 456", 1)
	if err := writeAtomic(path, []byte(changed)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := a.restoreCodex(); err == nil {
			t.Fatal("missing conflict")
		}
		if codexConfigText(t, a.codexJournalPath()) != journal {
			t.Fatal("lost recovery evidence")
		}
	}
	pending := codexConfigText(t, path)
	if !strings.Contains(pending, "name = 'external'") || !strings.Contains(pending, "model_provider = 'other'") || strings.Contains(pending, "kobashi_image") || strings.Contains(pending, "model_catalog_json") {
		t.Fatal(pending)
	}
	if err := writeAtomic(path, []byte(strings.Replace(pending, "name = 'external'", "name = \"Kobashi\"", 1))); err != nil {
		t.Fatal(err)
	}
	b, err := New(a.options)
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	if err = b.restoreCodex(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(b.codexJournalPath()); !os.IsNotExist(err) {
		t.Fatal("journal still active")
	}
	if live := codexConfigText(t, path); !strings.Contains(live, "field = 456") || strings.Contains(live, "[model_providers.kobashi]") {
		t.Fatal(live)
	}
}

func TestCodexConfigInterruptedApply(t *testing.T) {
	for _, source := range []string{"", "model_provider = 'custom'", "model = 'gpt'\nmodel_provider = 'custom'\n# user comment\n[plugins.mine]\nenabled = true\n", "user = 'unchanged'"} {
		a, path := codexConfigFixture(t, source)
		if err := a.injectCodex(); err != nil {
			t.Fatal(err)
		}
		journal := codexConfigText(t, a.codexJournalPath())
		for i := 0; i < 2; i++ {
			if err := a.restoreCodex(); err != nil {
				t.Fatal(err)
			}
			if got := codexConfigText(t, path); got != source {
				t.Fatalf("roundtrip %q => %q", source, got)
			}
			if i == 0 {
				// Crash after publishing the journal, before the first config write.
				if err := writeAtomic(a.codexJournalPath(), []byte(journal)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestCodexConfigUpgradeWithExistingBackup(t *testing.T) {
	base := "model_provider = 'openai'\n[plugins.mine]\nenabled = true\n"
	a, path := codexConfigFixture(t, "")
	old := injectConfig(base, a.options.Ports.Codex, a.path("codex-model-catalog.json"))
	if err := writeAtomic(path, []byte(old)); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(path+".bak", []byte(base)); err != nil {
		t.Fatal(err)
	}
	if err := a.injectCodex(); err != nil {
		t.Fatal(err)
	}
	if err := a.restoreCodex(); err != nil {
		t.Fatal(err)
	}
	if got := codexConfigText(t, path); !strings.Contains(got, "model_provider = 'openai'") || !strings.Contains(got, "[plugins.mine]") || strings.Contains(got, "kobashi") {
		t.Fatal(got)
	}
}
