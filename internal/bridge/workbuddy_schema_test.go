package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkBuddySchemaRejectsAmbiguousOrIncompatibleDocuments(t *testing.T) {
	for name, data := range map[string]string{
		"truncated":                  `{"models":[`,
		"trailing":                   `[] {}`,
		"unknown root":               `{"providers":[{"modelId":"mine"}]}`,
		"model map":                  `{"models":{"mine":{}}}`,
		"model references":           `["mine"]`,
		"mixed model list":           `{"models":[{"id":"mine"},null]}`,
		"unrecognized row":           `[{"modelId":"mine"}]`,
		"structured id":              `[{"id":{"name":"mine"}}]`,
		"allow-list map":             `{"models":[],"availableModels":{"mine":true}}`,
		"mixed allow-list":           `{"models":[],"availableModels":["mine",{"id":"other"}]}`,
		"duplicate root field":       `{"models":[{"id":"mine"}],"mo\u0064els":[]}`,
		"duplicate extension field":  `[{"id":"mine","extra":{"key":null,"key":1}}]`,
		"unknown managed encryption": `[{"id":"managed","KOBASHI_WORKBUDDY_OWNER":"v1","apiKey":{"$wbEncrypted":2,"envelope":"opaque"}}]`,
		"unknown managed protocol":   `[{"id":"managed","KOBASHI_WORKBUDDY_OWNER":"v1","api":"vNext","apiKey":"synthetic"}]`,
		"invalid encoding":           "[{\"id\":\"\xff\"}]",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readWorkBuddyDocument([]byte(data)); !errors.Is(err, errWorkBuddySchema) {
				t.Fatalf("expected models.json schema error, got %v", err)
			}
		})
	}
}

func TestWorkBuddySchemaAcceptsKnownContainersAndPreservesExtensions(t *testing.T) {
	const gateway = "http://127.0.0.1:12345/v1"
	for _, data := range []string{
		"", "null", "{}", "\ufeff[]", `{"models":null,"availableModels":null}`, `{"availableModels":["official"]}`,
		`{"models":[{"id":"custom:厂商/Agent [v2]","api":"other","apiKey":{"$wbEncrypted":2,"opaque":[1,null]}}],"availableModels":["official"],"future":{"revision":9007199254740993}}`,
	} {
		doc, err := readWorkBuddyDocument([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if len(doc.models) > 0 && nested(doc.root, "future", "revision") != json.Number("9007199254740993") {
			t.Fatal("lost precision or dropped an extension during decoding")
		}
		expected, err := marshalWorkBuddyDocument(doc)
		if err != nil {
			t.Fatal(err)
		}
		entry := workbuddyTestEntry("managed", gateway, "synthetic")
		doc, changed, err := updateWorkBuddyDocument(doc, []object{entry}, gateway, nil)
		if err != nil || !changed {
			t.Fatalf("failed to add model: %v", err)
		}
		doc, changed, err = updateWorkBuddyDocument(doc, nil, gateway, nil)
		if err != nil || !changed {
			t.Fatalf("failed to restore model: %v", err)
		}
		if got, err := marshalWorkBuddyDocument(doc); err != nil || !bytes.Equal(got, expected) {
			t.Fatalf("changed unrelated data: %s, %v", got, err)
		}
	}
}

func TestWorkBuddySchemaChangePreservesBothEditionsAndJournal(t *testing.T) {
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	t.Setenv("CODEBUDDY_CONFIG_DIR", "")
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	for _, path := range []string{international, domestic} {
		if err := writeJSON(path, object{"models": []any{}, "availableModels": []string{"official"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.updateWorkBuddyConfig(t.Context(), []object{workbuddyTestEntry("old", a.workbuddyGatewayURL(), "synthetic")}); err != nil {
		t.Fatal(err)
	}
	doc := obj(readWorkBuddyTestValue(t, domestic))
	doc["availableModels"] = []any{object{"id": "official"}, object{"id": "old"}}
	if err := writeJSON(domestic, doc); err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	for _, path := range []string{international, domestic, a.workbuddyJournalPath()} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = data
	}
	for _, entries := range [][]object{{workbuddyTestEntry("new", a.workbuddyGatewayURL(), "synthetic")}, nil} {
		if err := a.updateWorkBuddyConfig(t.Context(), entries); !errors.Is(err, errWorkBuddySchema) {
			t.Fatalf("incompatible allow-list did not stop the transaction: %v", err)
		}
		for path, expected := range before {
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, expected) {
				t.Fatalf("unexpected change to %s: %v", path, err)
			}
		}
		for _, path := range []string{a.workbuddyPendingPath(), workbuddyLockPath(domestic), workbuddyLockPath(international)} {
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("left pending transaction or lock: %s", path)
			}
		}
	}
}

func TestWorkBuddyRestoreRetainsAllowListIDForLaterPersonalRow(t *testing.T) {
	const gateway = "http://127.0.0.1:12345/v1"
	doc := workbuddyDocument{
		root:   object{"availableModels": []any{"shared"}},
		models: []any{workbuddyTestEntry("shared", gateway, "synthetic"), object{"id": "shared", "personal": true}},
	}
	restored, changed, err := updateWorkBuddyDocument(doc, nil, gateway, nil)
	if err != nil || !changed || len(restored.models) != 1 || obj(restored.models[0])["personal"] != true ||
		!contains(stringsOf(restored.root["availableModels"]), "shared") {
		t.Fatalf("restore removed a personal model or its allow-list entry: %v", err)
	}
}

func TestWorkBuddySchemaKeyRotationProtectsUnknownEncoding(t *testing.T) {
	const gateway = "http://127.0.0.1:12345/v1"
	previous := workbuddyTestEntry("managed", gateway, "old-synthetic")
	journal := &workbuddyConfigJournal{
		KeyHash: digest("old-synthetic"),
		Entries: map[string]string{"managed": workbuddyEntryDigest(previous)},
	}
	for _, stored := range []any{"old-synthetic", "new-synthetic", object{"$wbEncrypted": 1, "envelope": "opaque"}, "unknown-encoding"} {
		previous["apiKey"] = stored
		doc := workbuddyDocument{array: true, models: []any{previous}}
		entry := workbuddyTestEntry("managed", gateway, "new-synthetic")
		next, changed, err := updateWorkBuddyDocument(doc, []object{entry}, gateway, journal)
		if stored == "unknown-encoding" {
			if err == nil || changed || obj(next.models[0])["apiKey"] != stored {
				t.Fatal("key rotation replaced an unexpected external edit")
			}
		} else if err != nil || changed != (stored != "new-synthetic") || obj(next.models[0])["apiKey"] != "new-synthetic" {
			t.Fatalf("expected only stale key material to be replaced, changed=%v, err=%v", changed, err)
		}
	}
}

func TestWorkBuddySchemaReservesOfficialIDsAcrossEditions(t *testing.T) {
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	t.Setenv("CODEBUDDY_CONFIG_DIR", "")
	a := testApp(t, nil)
	international := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	if err := writeJSON(international, []any{}); err != nil {
		t.Fatal(err)
	}
	// A client upgrade may publish an official ID without a local model row.
	if err := writeJSON(domestic, object{"models": []any{}, "availableModels": []string{"official"}}); err != nil {
		t.Fatal(err)
	}
	entries := []object{workbuddyTestEntry("official", a.workbuddyGatewayURL(), "synthetic")}
	for range 2 {
		if err := a.updateWorkBuddyConfig(t.Context(), entries); err != nil {
			t.Fatal(err)
		}
		intl := arr(readWorkBuddyTestValue(t, international))
		local := obj(readWorkBuddyTestValue(t, domestic))
		rows, allow := arr(local["models"]), stringsOf(local["availableModels"])
		if len(rows) != 1 || len(intl) != 1 || len(allow) != 2 || allow[0] != "official" ||
			allow[1] == "official" || workbuddyModelID(rows[0]) != allow[1] || workbuddyModelID(intl[0]) != allow[1] {
			t.Fatal("both editions must use one distinct alias")
		}
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	local := obj(readWorkBuddyTestValue(t, domestic))
	if allow := stringsOf(local["availableModels"]); len(allow) != 1 || allow[0] != "official" {
		t.Fatal("restore lost an official allow-list entry")
	}
}
