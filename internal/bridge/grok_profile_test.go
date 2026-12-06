package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func profileTestRow(id string) object {
	return object{"id": id, "display_name": strings.ToUpper(id), "owned_by": "xai", "context_window": 500000, "supported_endpoints": []any{"/responses"}, "reasoning_efforts": []any{"low", "high"}, "supports_vision": true}
}
func profileTestCatalog(ids ...string) object {
	rows := []any{}
	for _, id := range ids {
		rows = append(rows, profileTestRow(id))
	}
	return object{"data": rows}
}
func readProfileConfig(t *testing.T, root string) string {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(root, "agent-home", "config.toml"))
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func TestGrokProfileRefreshPreservesCurrentChatsNotesAndStableModelIDs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "grok-desktop")
	url := "http://127.0.0.1:18924/v1"
	if _, _, e := ensureGrokProfile(root, profileTestCatalog("grok-4.6", "grok-4.7"), url, "old-key"); e != nil {
		t.Fatal(e)
	}
	memo := filepath.Join(root, "journal.txt")
	if e := os.WriteFile(memo, []byte("private notes"), 0600); e != nil {
		t.Fatal(e)
	}
	settingsFile := filepath.Join(root, "settings.json")
	settings, _ := readDesktopObject(settingsFile)
	settings["theme"] = "dark"
	settings["userOptions"] = object{"zoom": 1.25}
	if e := writeJSON(settingsFile, settings); e != nil {
		t.Fatal(e)
	}
	settingsBefore, _ := os.ReadFile(settingsFile)
	foreign := "\n[plugins.personal]\nmodel = \"my-model\"\nbase_url = \"http://localhost:9\"\nprompt = \"\"\"\n[model.kobashi-responses]\napi_key = \"literal inside prompt\"\n\"\"\"\n"
	keep := "# handwritten capability override\naudio = \"custom\"\n"
	configFile := filepath.Join(root, "agent-home", "config.toml")
	source := strings.Replace(readProfileConfig(t, root), "[model.kobashi-responses]\n", "[model.kobashi-responses]\n"+keep, 1) + foreign
	tables, e := grokProfileTables(source)
	if e != nil {
		t.Fatal(e)
	}
	field := tables[""].fields["allowed_models"]
	list, e := grokAllowedModels(strings.SplitN(source[field.start:field.end], "=", 2)[1])
	if e != nil {
		t.Fatal(e)
	}
	lines := []string{"allowed_models = [", "# managed IDs only"}
	for _, id := range list {
		lines = append(lines, "'"+id+"',")
	}
	source = source[:field.start] + strings.Join(append(lines, "]"), "\n") + "\n" + source[field.end:]
	if e = writeAtomic(configFile, []byte(source)); e != nil {
		t.Fatal(e)
	}
	changed := profileTestRow("grok-4.6")
	changed["context_window"] = 600000
	changed["supports_vision"] = false
	changed["reasoning_efforts"] = []any{"low", "medium", "high"}
	fresh := object{"data": []any{profileTestRow("grok-new"), profileTestRow("grok-4.7"), changed}}
	newURL := "http://127.0.0.1:20024/v1"
	if _, _, e = ensureGrokProfile(root, fresh, newURL, "new-key"); e != nil {
		t.Fatal(e)
	}
	after := readProfileConfig(t, root)
	if !strings.Contains(after, foreign) || !strings.Contains(after, keep) || strings.Contains(after, "old-key") || strings.Contains(after, "18924") {
		t.Fatal("lost preserved content or stale upstream", after)
	}
	tables, e = grokProfileTables(after)
	if e != nil {
		t.Fatal(e)
	}
	for id, model := range map[string]string{"kobashi-responses": "grok-4.6", "kobashi-responses__1": "grok-4.6", "kobashi-responses__2": "grok-4.7"} {
		if tables[id].text("model") != model || tables[id].text("api_key") != "new-key" || tables[id].text("base_url") != newURL {
			t.Fatal(id, tables[id])
		}
	}
	var models []object
	if json.Unmarshal([]byte(tables["kobashi-responses"].text("app_models")), &models) != nil {
		t.Fatal("invalid app models")
	}
	if models[0]["id"] != "grok-4.6" || models[1]["id"] != "grok-4.7" || models[2]["id"] != "grok-new" || models[0]["supportsVision"] != false {
		t.Fatal(models)
	}
	notes, _ := os.ReadFile(memo)
	settingsAfter, _ := os.ReadFile(settingsFile)
	if string(notes) != "private notes" || string(settingsBefore) != string(settingsAfter) {
		t.Fatal("changed notes or user settings")
	}
	info, _ := os.Stat(configFile)
	if _, _, e = ensureGrokProfile(root, fresh, newURL, "new-key"); e != nil {
		t.Fatal(e)
	}
	again, _ := os.Stat(configFile)
	if readProfileConfig(t, root) != after || !os.SameFile(info, again) {
		t.Fatal("repeat refresh not idempotent")
	}
}
func TestGrokProfileMigratesNodeDashboardBaseWithoutChangingUserState(t *testing.T) {
	root := filepath.Join(t.TempDir(), "grok-desktop")
	nativeURL := "http://127.0.0.1:18924/v1"
	catalog := profileTestCatalog("grok-4.6", "grok-4.7")
	if _, _, e := ensureGrokProfile(root, catalog, nodeDashboardGrokBase, "old-key"); e != nil {
		t.Fatal(e)
	}
	configFile := filepath.Join(root, "agent-home", "config.toml")
	settingsFile := filepath.Join(root, "settings.json")
	settings, _ := readDesktopObject(settingsFile)
	settings["modelId"] = "grok-4.7"
	settings["userOptions"] = object{"zoom": 1.25}
	if e := writeJSON(settingsFile, settings); e != nil {
		t.Fatal(e)
	}
	settingsBefore, _ := os.ReadFile(settingsFile)
	journal := filepath.Join(root, "journal.txt")
	if e := os.WriteFile(journal, []byte("private notes"), 0600); e != nil {
		t.Fatal(e)
	}
	source := readProfileConfig(t, root) + "\n[plugins.personal]\nenabled = true\n"
	if e := writeAtomic(configFile, []byte(source)); e != nil {
		t.Fatal(e)
	}
	if _, _, e := ensureGrokProfile(root, catalog, nativeURL, "new-key"); e != nil {
		t.Fatal(e)
	}
	after := readProfileConfig(t, root)
	if strings.Contains(after, nodeDashboardGrokBase) || strings.Contains(after, "old-key") ||
		!strings.Contains(after, "[plugins.personal]\nenabled = true") {
		t.Fatal("legacy route or key remained, or unrelated table was lost", after)
	}
	tables, e := grokProfileTables(after)
	if e != nil {
		t.Fatal(e)
	}
	for id, model := range map[string]string{
		"kobashi-responses":    "grok-4.6",
		"kobashi-responses__1": "grok-4.6",
		"kobashi-responses__2": "grok-4.7",
	} {
		if tables[id].text("model") != model || tables[id].text("base_url") != nativeURL ||
			tables[id].text("api_key") != "new-key" {
			t.Fatal("managed section was not migrated", id, tables[id])
		}
	}
	settingsAfter, _ := os.ReadFile(settingsFile)
	notes, _ := os.ReadFile(journal)
	if string(settingsAfter) != string(settingsBefore) || string(notes) != "private notes" {
		t.Fatal("migration changed settings or journal")
	}
	info, _ := os.Stat(configFile)
	if _, _, e = ensureGrokProfile(root, catalog, nativeURL, "new-key"); e != nil {
		t.Fatal(e)
	}
	again, _ := os.Stat(configFile)
	if readProfileConfig(t, root) != after || !os.SameFile(info, again) {
		t.Fatal("repeat migration is not idempotent")
	}
}
func TestGrokProfileRetirementAndEffortRegroupingPreserveChildIdentity(t *testing.T) {
	for _, mode := range []string{"retire", "regroup"} {
		t.Run(mode, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "grok-desktop")
			url := "http://127.0.0.1:18924/v1"
			if _, _, e := ensureGrokProfile(root, profileTestCatalog("grok-4.6", "grok-4.7"), url, "key"); e != nil {
				t.Fatal(e)
			}
			fresh := profileTestCatalog("grok-next", "grok-4.7")
			if mode == "regroup" {
				fixed := profileTestRow("grok-4.6")
				fixed["reasoning_efforts"] = []any{}
				fresh = object{"data": []any{profileTestRow("grok-4.7"), fixed}}
			}
			if _, _, e := ensureGrokProfile(root, fresh, url, "key"); e != nil {
				t.Fatal(e)
			}
			source := readProfileConfig(t, root)
			tables, e := grokProfileTables(source)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "retire" {
				if strings.Contains(source, "grok-4.6") || tables["kobashi-responses__1"] != nil {
					t.Fatal("retired ID reassigned")
				}
				if tables["kobashi-responses__2"].text("model") != "grok-4.7" {
					t.Fatal("surviving ID changed")
				}
				settings, _ := readDesktopObject(filepath.Join(root, "settings.json"))
				if settings["modelId"] != "grok-4.7" {
					t.Fatal(settings)
				}
			} else {
				if tables["kobashi-responses__1"].text("model") != "grok-4.6" || tables["kobashi-responses__1"].text("app_parent_provider") != "kobashi-responses-fixed" {
					t.Fatal("selected chat ID changed")
				}
				for _, slot := range []string{"default", "session_summary", "web_search", "image_description", "prompt_suggestion"} {
					if tables[""].text(slot) != "kobashi-responses-fixed" {
						t.Fatal(slot, tables[""].text(slot))
					}
				}
			}
		})
	}
}
func TestGrokProfileConflictsNeverOverwriteUserFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "grok-desktop")
	url := "http://127.0.0.1:18924/v1"
	catalog := profileTestCatalog("grok-4.6")
	if _, _, e := ensureGrokProfile(root, object{"data": []any{}}, url, "key"); e == nil {
		t.Fatal("empty catalog accepted")
	}
	if _, e := os.Stat(root); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("created empty profile")
	}
	if _, _, e := ensureGrokProfile(root, catalog, url, "key"); e != nil {
		t.Fatal(e)
	}
	configFile := filepath.Join(root, "agent-home", "config.toml")
	original := readProfileConfig(t, root)
	for _, change := range []string{strings.Replace(original, "default = \"kobashi-responses\"", "default = \"personal\"", 1), strings.Replace(original, "allowed_models = [", "allowed_models = [\"*\",", 1), original + "\n[model.\"my other relay\"]\nbase_url = \"http://localhost:9\"\n"} {
		if e := writeAtomic(configFile, []byte(change)); e != nil {
			t.Fatal(e)
		}
		if _, _, e := ensureGrokProfile(root, catalog, url, "new"); e == nil {
			t.Fatal("foreign profile accepted")
		}
		if readProfileConfig(t, root) != change {
			t.Fatal("foreign profile overwritten")
		}
	}
	if e := writeAtomic(configFile, []byte(original)); e != nil {
		t.Fatal(e)
	}
	if runtime.GOOS != "windows" {
		outside := filepath.Join(t.TempDir(), "user-config")
		if e := os.Rename(configFile, outside); e != nil {
			t.Fatal(e)
		}
		if e := os.Symlink(outside, configFile); e != nil {
			t.Fatal(e)
		}
		if _, _, e := ensureGrokProfile(root, catalog, url, "new"); e == nil {
			t.Fatal("symlink accepted")
		}
		b, _ := os.ReadFile(outside)
		if string(b) != original {
			t.Fatal("outside target changed")
		}
	}
}
func TestGrokProfileRejectsLookalikeHistoricalDashboardBases(t *testing.T) {
	catalog := profileTestCatalog("grok-4.6")
	for _, lookalike := range []string{
		"http://localhost:18922/grok/v1",
		"http://127.0.0.1:18922/other/v1",
		"http://127.0.0.1:18925/grok/v1",
		"https://127.0.0.1:18922/grok/v1",
	} {
		t.Run(strings.ReplaceAll(lookalike, "/", "_"), func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "grok-desktop")
			if _, _, e := ensureGrokProfile(root, catalog, lookalike, "old-key"); e != nil {
				t.Fatal(e)
			}
			before := readProfileConfig(t, root)
			if _, _, e := ensureGrokProfile(root, catalog, "http://127.0.0.1:18924/v1", "new-key"); e == nil {
				t.Fatal("lookalike historical route was accepted")
			}
			if readProfileConfig(t, root) != before {
				t.Fatal("conflicting profile was modified")
			}
		})
	}
}
func TestGrokConcurrentFirstProfileAndProviderCatalog(t *testing.T) {
	root := filepath.Join(t.TempDir(), "grok-desktop")
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := ensureGrokProfile(root, profileTestCatalog("grok-4.6", "grok-4.7"), "http://127.0.0.1:18924/v1", "key")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(root))
	if len(entries) != 1 {
		t.Fatal("left staging directory")
	}
	tables, e := grokProfileTables(readProfileConfig(t, root))
	if e != nil {
		t.Fatal(e)
	}
	if tables["kobashi-responses__2"].text("model") != "grok-4.7" {
		t.Fatal("incomplete profile")
	}
	values, e := grokAllowedModels("[\n# list\n'one', \"two\",\n]")
	if e != nil || !reflect.DeepEqual(values, []string{"one", "two"}) {
		t.Fatal(values, e)
	}
}
