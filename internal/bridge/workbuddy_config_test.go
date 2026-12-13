package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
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
	target := journal.Targets[workbuddyInternational]
	if err != nil || journal.Version != 3 || journal.Routes[client] != "gpt-6.2-sol" || target.Entries[client] == "" {
		t.Fatalf("v3 route journal was not published: %#v, %v", journal, err)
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
		t.Fatalf("v3 refresh was not idempotent: %v", err)
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	value = obj(readWorkBuddyTestValue(t, path))
	if len(arr(value["models"])) != 1 || workbuddyModelID(arr(value["models"])[0]) != "personal" || !reflect.DeepEqual(stringsOf(value["availableModels"]), []string{"official"}) {
		t.Fatalf("friendly route restore touched personal config: %#v", value)
	}
}

func TestWorkBuddyBothEditionsReceiveOneStableNativeResponsesOverlay(t *testing.T) {
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	if err := writeJSON(international, []any{object{"id": "international-personal", "url": "https://international.example"}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(domestic, object{
		"models":          []any{object{"id": "domestic-personal", "url": "https://domestic.example"}},
		"availableModels": []any{"official-domestic", "domestic-personal"},
		"domesticPolicy":  object{"keep": true},
	}); err != nil {
		t.Fatal(err)
	}
	entries, err := workbuddyConfigEntries(workbuddyModels([]object{workbuddyTestModel()}), a.workbuddyGatewayURL(), "shared-local-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err != nil {
		t.Fatal(err)
	}

	intlModels := arr(readWorkBuddyTestValue(t, international))
	cnDoc := obj(readWorkBuddyTestValue(t, domestic))
	cnModels := arr(cnDoc["models"])
	if len(intlModels) != 2 || len(cnModels) != 2 || workbuddyModelID(intlModels[0]) != "international-personal" || workbuddyModelID(cnModels[0]) != "domestic-personal" {
		t.Fatalf("personal rows changed: international=%#v domestic=%#v", intlModels, cnModels)
	}
	intlManaged, cnManaged := obj(intlModels[1]), obj(cnModels[1])
	if workbuddyModelID(intlManaged) != workbuddyModelID(cnManaged) || intlManaged["api"] != "openai-responses" || cnManaged["api"] != "openai-responses" ||
		intlManaged[workbuddyUpstreamField] != "gpt-6.2-sol" || cnManaged[workbuddyUpstreamField] != "gpt-6.2-sol" {
		t.Fatalf("editions did not receive the same native Responses route: international=%#v domestic=%#v", intlManaged, cnManaged)
	}
	if !reflect.DeepEqual(stringsOf(cnDoc["availableModels"]), []string{"official-domestic", "domestic-personal", workbuddyModelID(cnManaged)}) || nested(cnDoc, "domesticPolicy", "keep") != true {
		t.Fatalf("domestic policy was not preserved: %#v", cnDoc)
	}
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal.Version != 3 || len(journal.Targets) != 2 || journal.Targets[workbuddyInternational].Path != international || journal.Targets[workbuddyDomestic].Path != domestic {
		t.Fatalf("multi-profile journal was not published: %#v, %v", journal, err)
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	intlModels = arr(readWorkBuddyTestValue(t, international))
	cnDoc = obj(readWorkBuddyTestValue(t, domestic))
	if len(intlModels) != 1 || workbuddyModelID(intlModels[0]) != "international-personal" || len(arr(cnDoc["models"])) != 1 || workbuddyModelID(arr(cnDoc["models"])[0]) != "domestic-personal" ||
		!reflect.DeepEqual(stringsOf(cnDoc["availableModels"]), []string{"official-domestic", "domestic-personal"}) {
		t.Fatalf("multi-profile restore was not surgical: international=%#v domestic=%#v", intlModels, cnDoc)
	}
}

func TestWorkBuddyCollisionInOneEditionUsesSameAliasInBoth(t *testing.T) {
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	client := "GPT-6.2 Sol · Kobashi"
	if err := writeJSON(international, []any{}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(domestic, []any{object{"id": client, "url": "https://domestic-user.example"}}); err != nil {
		t.Fatal(err)
	}
	entries, _ := workbuddyConfigEntries(workbuddyModels([]object{workbuddyTestModel()}), a.workbuddyGatewayURL(), "key")
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err != nil {
		t.Fatal(err)
	}
	intlManaged := obj(arr(readWorkBuddyTestValue(t, international))[0])
	cnManaged := obj(arr(readWorkBuddyTestValue(t, domestic))[1])
	if workbuddyModelID(intlManaged) == client || workbuddyModelID(intlManaged) != workbuddyModelID(cnManaged) || !strings.HasPrefix(workbuddyModelID(cnManaged), client+" (") {
		t.Fatalf("cross-profile alias was not stable: international=%#v domestic=%#v", intlManaged, cnManaged)
	}
}

func TestWorkBuddyNewEditionCannotRenamePersistedAliasOnCollision(t *testing.T) {
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	if err := writeJSON(international, []any{}); err != nil {
		t.Fatal(err)
	}
	entries, _ := workbuddyConfigEntries(workbuddyModels([]object{workbuddyTestModel()}), a.workbuddyGatewayURL(), "key")
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err != nil {
		t.Fatal(err)
	}
	client := workbuddyModelID(entries[0])
	if err := writeJSON(domestic, []any{object{"id": client, "url": "https://domestic-user.example"}}); err != nil {
		t.Fatal(err)
	}
	intlBefore, _ := os.ReadFile(international)
	cnBefore, _ := os.ReadFile(domestic)
	journalBefore, _ := os.ReadFile(a.workbuddyJournalPath())
	routes, err := a.workbuddyCatalog([]object{workbuddyTestModel()})
	if err != nil {
		t.Fatal(err)
	}
	refresh, _ := workbuddyConfigEntries(routes, a.workbuddyGatewayURL(), "key")
	if err := a.updateWorkBuddyConfig(context.Background(), refresh); err == nil {
		t.Fatal("new-edition collision silently renamed a persisted WorkBuddy alias")
	}
	for path, expected := range map[string][]byte{international: intlBefore, domestic: cnBefore, a.workbuddyJournalPath(): journalBefore} {
		actual, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(actual, expected) {
			t.Fatalf("collision changed %s: %q, %v", path, actual, readErr)
		}
	}
}

func TestWorkBuddyV2JournalMigratesWhileAddingDomesticProfile(t *testing.T) {
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	entry := workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "key")
	if err := writeJSON(international, []any{entry}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(domestic, []any{}); err != nil {
		t.Fatal(err)
	}
	v2 := workbuddyConfigJournal{
		Version: 2, Path: international, Gateway: a.workbuddyGatewayURL(), KeyHash: digest("key"),
		Entries: map[string]string{"gpt-6.2-sol": workbuddyEntryDigest(entry)}, Routes: map[string]string{"gpt-6.2-sol": "gpt-6.2-sol"},
	}
	if err := writeJSON(a.workbuddyJournalPath(), v2); err != nil {
		t.Fatal(err)
	}
	if err := a.updateWorkBuddyConfig(context.Background(), []object{entry}); err != nil {
		t.Fatal(err)
	}
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal.Version != 3 || len(journal.Targets) != 2 || len(arr(readWorkBuddyTestValue(t, domestic))) != 1 {
		t.Fatalf("v2 journal/domestic profile did not migrate together: %#v, %v", journal, err)
	}
}

func TestWorkBuddyV3JournalRejectsDuplicateTargetPaths(t *testing.T) {
	a := testApp(t, nil)
	path := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	duplicate := path
	if runtime.GOOS == "windows" {
		duplicate = strings.ToUpper(path)
	}
	journal := workbuddyConfigJournal{
		Version: 3,
		Gateway: a.workbuddyGatewayURL(),
		Routes:  map[string]string{"managed": "upstream"},
		Targets: map[string]workbuddyTargetJournal{
			workbuddyInternational: {Path: path, Entries: map[string]string{"managed": "digest"}},
			workbuddyDomestic:      {Path: duplicate, Entries: map[string]string{"managed": "digest"}},
		},
	}
	if err := writeJSON(a.workbuddyJournalPath(), journal); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkBuddyJournal(a.workbuddyJournalPath()); err == nil {
		t.Fatal("duplicate WorkBuddy journal paths were accepted")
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

func TestWorkBuddyStaleNonemptyLockHonorsCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	lock := workbuddyLockPath(path)
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(lock, "client-data")
	if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := withWorkBuddyLock(ctx, path, func() error { t.Fatal("took a nonempty lock"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("lock error = %v", err)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
		t.Fatalf("existing lock contents changed: %q, %v", data, err)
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

func TestWorkBuddySecondEditionPublicationFailureRollsBackFirstExactly(t *testing.T) {
	root := t.TempDir()
	international := filepath.Join(root, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(root, ".workbuddy", "models.json")
	journal := filepath.Join(root, ".kobashi", "workbuddy-config-state.json")
	intlBefore := []byte("[\n  {\"id\":\"international-personal\"}\n]\n")
	cnBefore := []byte("{\"models\":[{\"id\":\"domestic-personal\"}]}\n")
	journalBefore := []byte("{\"version\":2}\n")
	for path, data := range map[string][]byte{international: intlBefore, domestic: cnBefore, journal: journalBefore} {
		if err := writeAtomic(path, data); err != nil {
			t.Fatal(err)
		}
	}
	targets := []workbuddyConfigTarget{{Name: workbuddyInternational, Path: international}, {Name: workbuddyDomestic, Path: domestic}}
	changed := map[string]bool{international: true, domestic: true}
	encoded := map[string][]byte{international: []byte("international-after"), domestic: []byte("domestic-after")}
	before := map[string][]byte{international: intlBefore, domestic: cnBefore}
	injected := errors.New("synthetic second-edition publication failure")
	err := publishWorkBuddyTransaction(targets, changed, encoded, before, journal, journalBefore, []byte("journal-after"), func(path string, data []byte) error {
		if path == domestic {
			return injected
		}
		return writeAtomic(path, data)
	})
	if !errors.Is(err, injected) {
		t.Fatalf("second-edition failure was not returned: %v", err)
	}
	for path, expected := range map[string][]byte{international: intlBefore, domestic: cnBefore, journal: journalBefore} {
		actual, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(actual, expected) {
			t.Fatalf("transaction did not restore %s exactly: %q, %v", path, actual, readErr)
		}
	}
}

func TestWorkBuddyInstallDetectionRequiresReviewedVersionAndLayout(t *testing.T) {
	root := t.TempDir()
	launcher := filepath.Join(root, "WorkBuddy.exe")
	if err := os.WriteFile(launcher, []byte("launcher"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"5.12.2", "5.12.4", "5.13.1"} {
		runtimePath := filepath.Join(root, "versions", version, "WorkBuddy-app.exe")
		if err := os.MkdirAll(filepath.Dir(runtimePath), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(runtimePath, []byte("runtime"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if workbuddySupportedInstall(root, "WorkBuddy.exe", "WorkBuddy-app.exe") {
		t.Fatal("an unreviewed WorkBuddy version was accepted")
	}
	verified := filepath.Join(root, "versions", "5.12.3", "WorkBuddy-app.exe")
	if err := os.MkdirAll(filepath.Dir(verified), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(verified, []byte("runtime"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "activation.record"), []byte("WB-ACTIVATION-1\n1\nhealthy\n5.12.4\n-\n0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if workbuddySupportedInstall(root, "WorkBuddy.exe", "WorkBuddy-app.exe") {
		t.Fatal("a retained 5.12.3 directory overrode the active future version")
	}
	if err := os.WriteFile(filepath.Join(root, "activation.record"), []byte("WB-ACTIVATION-1\n1\nhealthy\n5.12.3\n-\n0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !workbuddySupportedInstall(root, "WorkBuddy.exe", "WorkBuddy-app.exe") {
		t.Fatal("the reviewed WorkBuddy 5.12.3 layout was not detected")
	}
	if err := os.WriteFile(filepath.Join(root, "activation.record"), []byte("WB-ACTIVATION-1\n1\nhealthy\n5.13.1\n-\n0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if workbuddySupportedInstall(root, "WorkBuddy.exe", "WorkBuddy-app.exe") {
		t.Fatal("an unreviewed domestic WorkBuddy 5.13.1 installation was accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "WorkBuddyAI.exe"), []byte("launcher"), 0600); err != nil {
		t.Fatal(err)
	}
	internationalRuntime := filepath.Join(root, "versions", "5.13.1", "WorkBuddyAI-app.exe")
	if err := os.WriteFile(internationalRuntime, []byte("runtime"), 0600); err != nil {
		t.Fatal(err)
	}
	if workbuddySupportedInstall(root, "WorkBuddyAI.exe", "WorkBuddyAI-app.exe") {
		t.Fatal("domestic 5.13.1 evidence broadened the international client contract")
	}
}

func TestWorkBuddyRegistryRootsAcceptOnlyExactProductsAndLocations(t *testing.T) {
	domestic, international := `/custom/domestic`, `/custom/international`
	if runtime.GOOS == "windows" {
		domestic, international = `D:\Apps\WorkBuddy`, `E:\Tools\WorkBuddy AI`
	}
	roots := workbuddyRegistryRoots([]workbuddyRegistryInstall{
		{Name: " WorkBuddy ", Location: domestic},
		{Name: "WorkBuddy AI", Location: international},
		{Name: "WorkBuddyAI", Location: international},
		{Name: "WorkBuddy Preview", Location: `/custom/preview`},
		{Name: "WorkBuddy", Location: "bad\npath"},
		{Name: "WorkBuddy", Location: `relative\path`},
		{Name: "WorkBuddy", Location: ""},
	})
	if !reflect.DeepEqual(roots[workbuddyDomestic], []string{filepath.Clean(domestic)}) ||
		!reflect.DeepEqual(roots[workbuddyInternational], []string{filepath.Clean(international)}) || len(roots) != 2 {
		t.Fatalf("unsafe or unknown uninstall entries were accepted: %#v", roots)
	}
	if runtime.GOOS == "windows" {
		for _, redirected := range []string{`\\server\WorkBuddy`, `\\?\D:\WorkBuddy`, `\\.\D:\WorkBuddy`} {
			if got := workbuddyRegistryRoots([]workbuddyRegistryInstall{{Name: "WorkBuddy", Location: redirected}}); len(got) != 0 {
				t.Fatalf("redirected or device install root was accepted: %q %#v", redirected, got)
			}
		}
	}
}

func TestWorkBuddyInstallDetectionRejectsRedirectedRuntimeChain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("junction coverage runs in the Windows native acceptance suite")
	}
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "activation.record"), []byte("WB-ACTIVATION-1\n1\nhealthy\n5.12.3\n-\n0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "WorkBuddy.exe"), []byte("launcher"), 0600); err != nil {
		t.Fatal(err)
	}
	runtimePath := filepath.Join(outside, "5.12.3", "WorkBuddy-app.exe")
	if err := os.MkdirAll(filepath.Dir(runtimePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimePath, []byte("runtime"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "versions")); err != nil {
		t.Fatal(err)
	}
	if workbuddySupportedInstall(root, "WorkBuddy.exe", "WorkBuddy-app.exe") {
		t.Fatal("a redirected WorkBuddy versions directory was accepted")
	}
}

func TestWorkBuddyRejectsRedirectedEditionDirectoryBeforeWritingEitherTarget(t *testing.T) {
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	outside := t.TempDir()
	redirect := filepath.Join(a.options.Home, ".workbuddy")
	if err := writeJSON(international, []any{object{"id": "personal", "url": "https://personal.example"}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(international)
	linkErr := os.Symlink(outside, redirect)
	if linkErr != nil && runtime.GOOS == "windows" {
		output, err := exec.Command("cmd.exe", "/c", "mklink", "/J", redirect, outside).CombinedOutput()
		if err != nil {
			t.Skipf("cannot create an isolated Windows junction: %v (%s)", err, output)
		}
		linkErr = nil
	}
	if linkErr != nil {
		t.Skipf("cannot create an isolated profile symlink: %v", linkErr)
	}
	t.Cleanup(func() { _ = os.Remove(redirect) })
	entries := []object{workbuddyTestEntry("gpt-6.2-sol", a.workbuddyGatewayURL(), "key")}
	if err := a.updateWorkBuddyConfig(context.Background(), entries); err == nil || !strings.Contains(err.Error(), "redirected") {
		t.Fatalf("redirected WorkBuddy profile was accepted: %v", err)
	}
	after, readErr := os.ReadFile(international)
	if readErr != nil || !bytes.Equal(after, before) {
		t.Fatalf("safe edition changed before redirect rejection: %q, %v", after, readErr)
	}
	if _, err := os.Stat(filepath.Join(outside, "models.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("redirect target was written: %v", err)
	}
}

func TestWorkBuddyAllowsTrustedAncestorAliasWithoutAllowingProfileRedirect(t *testing.T) {
	container := t.TempDir()
	realRoot := t.TempDir()
	alias := filepath.Join(container, "canonical-home-alias")
	linkErr := os.Symlink(realRoot, alias)
	if linkErr != nil && runtime.GOOS == "windows" {
		output, err := exec.Command("cmd.exe", "/c", "mklink", "/J", alias, realRoot).CombinedOutput()
		if err != nil {
			t.Skipf("cannot create an isolated Windows ancestor junction: %v (%s)", err, output)
		}
		linkErr = nil
	}
	if linkErr != nil {
		t.Skipf("cannot create an isolated ancestor symlink: %v", linkErr)
	}
	t.Cleanup(func() { _ = os.Remove(alias) })
	path := filepath.Join(alias, ".workbuddy-ai", "models.json")
	if err := writeJSON(path, []any{}); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkBuddyTargetPath(path); err != nil {
		t.Fatalf("trusted ancestor alias was mistaken for a redirected profile: %v", err)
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
