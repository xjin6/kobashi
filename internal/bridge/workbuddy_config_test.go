package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func workbuddyTestEntry(id, gateway, key string) object {
	return object{
		"id": id, "name": "Managed", "vendor": "Kobashi", "url": gateway, "apiKey": key,
		"api": "openai-responses", "supportsToolCall": true, workbuddyOwnerField: workbuddyOwnerValue, workbuddyUpstreamField: id,
	}
}

func readWorkBuddyTestValue(t *testing.T, path string) any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestWorkBuddyArrayConfigIsAdditiveAndSurgicallyRestored(t *testing.T) {
	a := testApp(t, nil)
	path := a.workbuddyConfigPath()
	personal := object{"id": "personal", "url": "https://personal.example/v1", "apiKey": object{"$wbEncrypted": 1, "envelope": "personal"}, "custom": 9007199254740993}
	if err := writeJSON(path, []any{personal}); err != nil {
		t.Fatal(err)
	}
	entry := workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "gateway-key")
	if err := a.updateWorkBuddyConfig(context.Background(), []object{entry}); err != nil {
		t.Fatal(err)
	}
	models, ok := readWorkBuddyTestValue(t, path).([]any)
	if !ok || len(models) != 2 || workbuddyModelID(models[0]) != "personal" || workbuddyModelID(models[1]) != "gpt-6.2-sol" || !workbuddyOwned(models[1]) {
		t.Fatalf("array shape or user order changed: %#v", models)
	}
	if number(obj(models[0])["custom"]) != 9007199254740993 {
		t.Fatal("large user integer was changed")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("models.json mode: %v, %v", info, err)
		}
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	models, ok = readWorkBuddyTestValue(t, path).([]any)
	if !ok || len(models) != 1 || workbuddyModelID(models[0]) != "personal" || workbuddyOwned(models[0]) {
		t.Fatalf("restore touched personal model or file shape: %#v", models)
	}
}

func TestWorkBuddyObjectConfigPreservesPolicyAndEncryptedManagedKey(t *testing.T) {
	a := testApp(t, nil)
	path, gateway := a.workbuddyConfigPath(), a.workbuddyGatewayURL()
	encrypted := object{"$wbEncrypted": 1, "scheme": "asym-v1", "envelope": "opaque"}
	doc := object{
		"models": []any{
			object{"id": "personal", "url": "https://personal.example"},
			object{"id": "gpt-6.2-sol", "url": gateway, "apiKey": encrypted, workbuddyOwnerField: workbuddyOwnerValue},
		},
		"availableModels":  []any{"official-one", "personal"},
		"enterprisePolicy": object{"remoteModelsDisabled": false, "revision": 9007199254740993},
	}
	if err := writeJSON(path, doc); err != nil {
		t.Fatal(err)
	}
	beforeAvailable := jsonBytes(doc["availableModels"])
	entry := workbuddyTestEntry("gpt-6.2-sol", gateway, "plaintext-must-not-replace-envelope")
	if err := a.updateWorkBuddyConfig(context.Background(), []object{entry}); err != nil {
		t.Fatal(err)
	}
	value := obj(readWorkBuddyTestValue(t, path))
	if got := stringsOf(value["availableModels"]); !reflect.DeepEqual(got, []string{"official-one", "personal", "gpt-6.2-sol"}) {
		t.Fatalf("existing allow-list did not append only the managed ID: %#v", value["availableModels"])
	}
	if number(nested(value, "enterprisePolicy", "revision")) != 9007199254740993 {
		t.Fatal("unknown top-level policy changed")
	}
	managed := obj(arr(value["models"])[1])
	if !bytes.Equal(jsonBytes(managed["apiKey"]), jsonBytes(encrypted)) {
		t.Fatalf("WorkBuddy encrypted key was replaced: %#v", managed["apiKey"])
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	value = obj(readWorkBuddyTestValue(t, path))
	if len(arr(value["models"])) != 1 || workbuddyModelID(arr(value["models"])[0]) != "personal" || !bytes.Equal(jsonBytes(value["availableModels"]), beforeAvailable) {
		t.Fatalf("restore changed personal config: %#v", value)
	}
}

func TestWorkBuddyV1RawIDsMigrateToStableFriendlyRoutes(t *testing.T) {
	a := testApp(t, nil)
	path, gateway := a.workbuddyConfigPath(), a.workbuddyGatewayURL()
	encrypted := object{"$wbEncrypted": 1, "envelope": "opaque-managed-key"}
	legacy := workbuddyTestEntry("gpt-6.2-sol", gateway, "old-plaintext")
	delete(legacy, workbuddyUpstreamField)
	legacy["name"], legacy["apiKey"] = "GPT-6.2 Sol · Kobashi", encrypted
	doc := object{
		"models":          []any{object{"id": "personal", "url": "https://personal.example"}, legacy},
		"availableModels": []any{"official", "gpt-6.2-sol"},
		"keep":            "value",
	}
	if err := writeJSON(path, doc); err != nil {
		t.Fatal(err)
	}
	v1 := workbuddyConfigJournal{Version: 1, Path: path, Gateway: gateway, Entries: map[string]string{"gpt-6.2-sol": workbuddyEntryDigest(legacy)}}
	if err := writeJSON(a.workbuddyJournalPath(), v1); err != nil {
		t.Fatal(err)
	}
	models := workbuddyModels([]object{workbuddyTestModel()})
	entries, err := workbuddyConfigEntries(models, gateway, "new-plaintext")
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err != nil {
		t.Fatal(err)
	}
	value := obj(readWorkBuddyTestValue(t, path))
	rows := arr(value["models"])
	if len(rows) != 2 || workbuddyModelID(rows[0]) != "personal" {
		t.Fatalf("personal model/order changed: %#v", rows)
	}
	managed := obj(rows[1])
	client := "GPT-6.2 Sol · Kobashi"
	if workbuddyModelID(managed) != client || managed["name"] != client || managed[workbuddyUpstreamField] != "gpt-6.2-sol" ||
		nested(managed, "relatedModels", "lite") != client || !bytes.Equal(jsonBytes(managed["apiKey"]), jsonBytes(encrypted)) {
		t.Fatalf("legacy model did not migrate safely: %#v", managed)
	}
	if !reflect.DeepEqual(stringsOf(value["availableModels"]), []string{"official", client}) || value["keep"] != "value" {
		t.Fatalf("allow-list/top-level fields changed: %#v", value)
	}
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal.Version != 2 || journal.Routes[client] != "gpt-6.2-sol" || journal.Entries[client] == "" {
		t.Fatalf("v2 route journal was not published: %#v, %v", journal, err)
	}

	// A future upstream display-name change cannot change the persisted client ID.
	renamed := workbuddyTestModel()
	renamed["name"] = "Renamed upstream display"
	routes, err := a.workbuddyCatalog([]object{renamed})
	if err != nil || len(routes) != 1 || routes[0].ClientID != client {
		t.Fatalf("persisted client route was not reused: %#v, %v", routes, err)
	}
	refresh, _ := workbuddyConfigEntries(routes, gateway, "new-plaintext")
	if err := a.updateWorkBuddyConfig(context.Background(), refresh); err != nil {
		t.Fatalf("v2 refresh was not idempotent: %v", err)
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	value = obj(readWorkBuddyTestValue(t, path))
	if len(arr(value["models"])) != 1 || workbuddyModelID(arr(value["models"])[0]) != "personal" || !reflect.DeepEqual(stringsOf(value["availableModels"]), []string{"official"}) {
		t.Fatalf("friendly route restore touched personal config: %#v", value)
	}
}

func TestWorkBuddyFriendlyIDCollisionUsesStableShortHash(t *testing.T) {
	a := testApp(t, nil)
	path := a.workbuddyConfigPath()
	client := "GPT-6.2 Sol · Kobashi"
	if err := writeJSON(path, []any{object{"id": client, "url": "https://user.example"}}); err != nil {
		t.Fatal(err)
	}
	entries, _ := workbuddyConfigEntries(workbuddyModels([]object{workbuddyTestModel()}), a.workbuddyGatewayURL(), "key")
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err != nil {
		t.Fatal(err)
	}
	rows := arr(readWorkBuddyTestValue(t, path))
	if len(rows) != 2 || workbuddyModelID(rows[0]) != client {
		t.Fatalf("user collision row changed: %#v", rows)
	}
	managed := obj(rows[1])
	if id := workbuddyModelID(managed); id == client || !strings.HasPrefix(id, client+" (") || managed["name"] != id || managed[workbuddyUpstreamField] != "gpt-6.2-sol" {
		t.Fatalf("managed collision was not deterministically disambiguated: %#v", managed)
	}
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal.Routes[workbuddyModelID(managed)] != "gpt-6.2-sol" {
		t.Fatalf("fallback route was not journaled: %#v, %v", journal, err)
	}
}

func TestWorkBuddyFriendlyAliasCanCoexistWithUserRawID(t *testing.T) {
	a := testApp(t, nil)
	path := a.workbuddyConfigPath()
	if err := writeJSON(path, []any{object{"id": "gpt-6.2-sol", "url": "https://user.example"}}); err != nil {
		t.Fatal(err)
	}
	entries, _ := workbuddyConfigEntries(workbuddyModels([]object{workbuddyTestModel()}), a.workbuddyGatewayURL(), "key")
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err != nil {
		t.Fatal(err)
	}
	rows := arr(readWorkBuddyTestValue(t, path))
	if len(rows) != 2 || workbuddyModelID(rows[0]) != "gpt-6.2-sol" || workbuddyModelID(rows[1]) != "GPT-6.2 Sol · Kobashi" {
		t.Fatalf("user raw model and Kobashi alias did not coexist: %#v", rows)
	}
}

func TestWorkBuddyMissingOrEmptyAllowListIsNeverCreatedOrExpanded(t *testing.T) {
	for _, test := range []struct {
		name string
		doc  object
	}{
		{"missing", object{"models": []any{}, "keep": true}},
		{"empty", object{"models": []any{}, "availableModels": []any{}, "keep": true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, nil)
			path := a.workbuddyConfigPath()
			if err := writeJSON(path, test.doc); err != nil {
				t.Fatal(err)
			}
			_, existed := test.doc["availableModels"]
			if err := a.updateWorkBuddyConfig(context.Background(), []object{workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "key")}); err != nil {
				t.Fatal(err)
			}
			got := obj(readWorkBuddyTestValue(t, path))
			value, exists := got["availableModels"]
			if exists != existed || (exists && len(arr(value)) != 0) || got["keep"] != true {
				t.Fatalf("allow-list semantics changed: %#v", got)
			}
		})
	}
}

func TestWorkBuddyOwnershipJournalPreservesExternallyEditedOrRemovedEntries(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func([]any) []any
	}{
		{"renamed", func(models []any) []any { obj(models[0])["name"] = "User renamed this managed model"; return models }},
		{"capability-edited", func(models []any) []any { obj(models[0])["supportsImages"] = false; return models }},
		{"key-edited", func(models []any) []any { obj(models[0])["apiKey"] = "user-replaced-key"; return models }},
		{"removed", func([]any) []any { return []any{} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, nil)
			path := a.workbuddyConfigPath()
			if err := writeJSON(path, []any{}); err != nil {
				t.Fatal(err)
			}
			entry := workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "key")
			entry["supportsImages"] = true
			if err := a.updateWorkBuddyConfig(context.Background(), []object{entry}); err != nil {
				t.Fatal(err)
			}
			models := arr(readWorkBuddyTestValue(t, path))
			models = test.edit(models)
			if err := writeJSON(path, models); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(path)
			if err := a.restoreWorkBuddy(); err == nil {
				t.Fatal("external edit/removal was silently discarded")
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil || !bytes.Equal(after, before) {
				t.Fatalf("conflicted config was rewritten: %q, %v", after, readErr)
			}
			if _, err := os.Stat(a.workbuddyJournalPath()); err != nil {
				t.Fatalf("ownership evidence disappeared after conflict: %v", err)
			}
			// The test cleanup must not report the intentionally retained conflict.
			a.state.WorkBuddy = false
		})
	}
}

func TestWorkBuddyConfigFailuresPreserveOriginalBytes(t *testing.T) {
	for _, test := range []struct {
		name   string
		source []byte
		entry  object
	}{
		{"malformed", []byte(`{"models":[`), workbuddyTestEntry("gpt-6.2-sol", "http://127.0.0.1:18926/v1", "key")},
		{"wrong-model-shape", []byte(`{"models":{"id":"mine"}}`), workbuddyTestEntry("gpt-6.2-sol", "http://127.0.0.1:18926/v1", "key")},
		{"edited-managed-url", []byte(`[{"id":"gpt-6.2-sol","url":"https://edited.example","KOBASHI_WORKBUDDY_OWNER":"v1"}]`), workbuddyTestEntry("gpt-6.2-sol", "http://127.0.0.1:18926/v1", "key")},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, nil)
			a.options.Ports.WorkBuddy = 18926
			path := a.workbuddyConfigPath()
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, test.source, 0600); err != nil {
				t.Fatal(err)
			}
			if err := a.updateWorkBuddyConfig(context.Background(), []object{test.entry}); err == nil {
				t.Fatal("conflicting/damaged config was overwritten")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, test.source) {
				t.Fatalf("original bytes changed: %q, %v", after, err)
			}
		})
	}
}

func TestWorkBuddyCompatibleSidecarLockWaitsAndRecoversStaleDirectory(t *testing.T) {
	a := testApp(t, nil)
	path := a.workbuddyConfigPath()
	if err := writeJSON(path, []any{}); err != nil {
		t.Fatal(err)
	}
	lock := workbuddyLockPath(path)
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	entry := workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "key")
	if err := a.updateWorkBuddyConfig(ctx, []object{entry}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("active WorkBuddy lock was ignored: %v", err)
	}
	if models := arr(readWorkBuddyTestValue(t, path)); len(models) != 0 {
		t.Fatalf("file changed while WorkBuddy held its lock: %#v", models)
	}
	old := time.Now().Add(-11 * time.Second)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if err := a.updateWorkBuddyConfig(context.Background(), []object{entry}); err != nil {
		t.Fatalf("stale proper-lockfile directory was not recovered: %v", err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sidecar lock leaked: %v", err)
	}
}

func TestWorkBuddyConfigAndOwnershipJournalPublishAsOneLogicalCommit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix mode bits provide the deterministic second-publication failure")
	}
	a := testApp(t, nil)
	path := a.workbuddyConfigPath()
	if err := writeJSON(path, []any{object{"id": "personal", "url": "https://personal.example"}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	journalDir := filepath.Dir(a.workbuddyJournalPath())
	if err := os.MkdirAll(journalDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(journalDir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(journalDir, 0700)
	entry := workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "gateway-key")
	if err := a.updateWorkBuddyConfig(context.Background(), []object{entry}); err == nil {
		t.Fatal("journal publication failure was reported as success")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("models.json was not rolled back after journal failure: %q, %v", after, err)
	}
	if _, err := os.Stat(a.workbuddyJournalPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial ownership journal remained: %v", err)
	}
}

func TestLegacySessionDoesNotOptIntoWorkBuddyAndToggleFailureRollsBack(t *testing.T) {
	a := testApp(t, nil)
	if err := writeJSON(a.path("session.json"), object{"github_token": "account", "codexEnabled": true, "claudeEnabled": true, "grokEnabled": true}); err != nil {
		t.Fatal(err)
	}
	saved, err := a.readStartupSession()
	if err != nil || saved.WorkBuddy {
		t.Fatalf("legacy session silently enabled WorkBuddy: %+v, %v", saved, err)
	}
	a.state = session{Token: "account"}
	a.rawModels = []object{workbuddyTestModel()}
	a.rawAt = time.Now()
	path := a.workbuddyConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	broken := []byte(`{"models":[`)
	if err := os.WriteFile(path, broken, 0600); err != nil {
		t.Fatal(err)
	}
	w := controlCall(a, "/api/toggle-workbuddy", object{})
	if w.Code != 400 || a.snapshot().WorkBuddy {
		t.Fatalf("failed toggle left WorkBuddy enabled: HTTP %d %s", w.Code, w.Body.String())
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, broken) {
		t.Fatalf("toggle failure rewrote config: %q, %v", after, err)
	}
}
