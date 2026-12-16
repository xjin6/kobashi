package bridge

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func workbuddyUpgradeApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t, nil)
	// Exercise normal install gating against synthetic discovery, not the
	// alternate --home mode that deliberately admits development fixtures.
	a.workbuddyDiscovery = func(context.Context) []workbuddyInstall { return nil }
	t.Setenv("WORKBUDDY_CONFIG_DIR", "")
	t.Setenv("CODEBUDDY_CONFIG_DIR", "")
	return a
}

func (a *App) updateWorkBuddyForInstalls(ctx context.Context, entries []object, discover func(context.Context) []workbuddyInstall) error {
	a.workbuddyDiscovery = discover
	return a.updateWorkBuddyConfig(ctx, entries)
}

func TestWorkBuddyUpgradeDuringActivationAndRetry(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	a.state = session{Token: "fixture"}
	a.rawModels = []object{workbuddyTestModel()}
	a.rawAt = time.Now()
	setInstall := func(version string, healthy bool) {
		a.workbuddyDiscovery = func(context.Context) []workbuddyInstall {
			return []workbuddyInstall{workbuddyIdentity(workbuddyInternational, "test", version, healthy)}
		}
	}
	toggle := func(code int, phase, reason string) {
		t.Helper()
		w := controlCall(a, "/api/toggle-workbuddy", object{})
		status := decodedServiceResponse(t, w)
		if w.Code != code || nested(status, "providers", "workbuddy", "phase") != phase || nested(status, "providers", "workbuddy", "reason") != reason {
			t.Fatal(w.Code, status)
		}
	}
	setInstall("5.12.3", true)
	toggle(200, "active", "")
	path := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	setInstall("5.13.1", false)
	w := controlCall(a, "/api/workbuddy/open", object{})
	if w.Code != 400 || a.active("workbuddy") {
		t.Fatal("incomplete upgrade reported as available", w.Body)
	}
	toggle(400, "failed", "install_pending")
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) || !workbuddyPathExists(a.workbuddyJournalPath()) {
		t.Fatal("retry lost recovery state", err)
	}
	setInstall("5.13.1", true)
	toggle(200, "active", "")
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(before, data) || !workbuddyPathExists(a.workbuddyJournalPath()) {
		t.Fatal("changing only the version rewrote or retired the overlay")
	}
	toggle(200, "paused", "")
	setInstall("99.2.3.456", true)
	toggle(200, "active", "")
	toggle(200, "paused", "")
}

func TestWorkBuddyUpgradeFailureDetailsAndRecovery(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	a.state = session{Token: "fixture"}
	a.rawModels, a.rawAt = []object{workbuddyTestModel()}, time.Now()
	path := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	unknown := []byte(`{"providers":[{"id":"personal"}]}`)
	if err := writeAtomic(path, unknown); err != nil {
		t.Fatal(err)
	}
	fail := func(reason string) {
		t.Helper()
		w := controlCall(a, "/api/toggle-workbuddy", object{})
		status := decodedServiceResponse(t, w)
		provider := obj(nested(status, "providers", "workbuddy"))
		if w.Code != 400 || provider["phase"] != "failed" || provider["reason"] != reason || provider["detail"] != "workbuddy_"+reason {
			t.Fatal(w.Code, provider)
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, unknown) || workbuddyPathExists(a.workbuddyJournalPath()) {
			t.Fatal("failure changed an unrecognized profile", err)
		}
	}
	fail("not_installed")
	row := workbuddyIdentity(workbuddyDomestic, "domestic", "13.0.0", true)
	a.workbuddyDiscovery = func(context.Context) []workbuddyInstall { return []workbuddyInstall{row} }
	row.checkCapabilities("custom_models_unavailable")
	fail("custom_models_unavailable")
	row = workbuddyIdentity(workbuddyDomestic, "domestic", "13.0.1", true)
	fail("model_format")
	if err := writeAtomic(path, []byte(`{"models":[{"id":"personal"}]}`)); err != nil {
		t.Fatal(err)
	}
	if w := controlCall(a, "/api/toggle-workbuddy", object{}); w.Code != 200 || !a.active("workbuddy") {
		t.Fatal("fixed configuration could not be retried", w.Code)
	}
}

func TestWorkBuddyUpgradeSeparatesRefreshRestoreAndLaunch(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	ai := filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	for _, path := range []string{ai, domestic} {
		if err := writeJSON(path, object{"models": []any{object{"id": "personal"}}, "availableModels": []any{"personal"}, "custom": true}); err != nil {
			t.Fatal(err)
		}
	}
	verifiedAI := workbuddyIdentity(workbuddyInternational, "international", "5.12.3", true)
	verifiedDomestic := workbuddyIdentity(workbuddyDomestic, "domestic", "5.12.3", true)
	upgraded := workbuddyIdentity(workbuddyDomestic, "domestic", "5.13.1", true)
	updating := workbuddyIdentity(workbuddyDomestic, "domestic", "5.13.1", false)
	apply := func(id string, installs ...workbuddyInstall) error {
		entries := []object{workbuddyTestEntry(id, a.workbuddyGatewayURL(), "synthetic")}
		return a.updateWorkBuddyForInstalls(t.Context(), entries, func(context.Context) []workbuddyInstall { return installs })
	}
	check := func(path string, expected ...string) {
		t.Helper()
		doc := obj(readWorkBuddyTestValue(t, path))
		var ids []string
		for _, row := range arr(doc["models"]) {
			ids = append(ids, workbuddyModelID(row))
		}
		if !reflect.DeepEqual(ids, expected) || !reflect.DeepEqual(stringsOf(doc["availableModels"]), expected) || doc["custom"] != true {
			t.Fatal("model or policy mismatch", doc)
		}
	}
	if err := apply("old", verifiedAI, verifiedDomestic); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(domestic)
	if err := apply("current", verifiedAI, updating); err != nil {
		t.Fatal(err)
	}
	check(ai, "personal", "current")
	if data, err := os.ReadFile(domestic); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("transient update rewrote the old overlay: %v", err)
	}
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal == nil || !journal.Targets[workbuddyDomestic].Deferred {
		t.Fatalf("missing deferred ownership: %+v %v", journal, err)
	}
	rows := workbuddyProfileCapabilities([]workbuddyInstall{verifiedAI, verifiedDomestic}, journal, a.options.Home, "")
	if !rows[0].CanLaunch || rows[1].CanLaunch || !rows[1].CanRestore {
		t.Fatal("a deferred overlay counted as an active configuration", rows)
	}
	if err := apply("next", verifiedAI, upgraded); err != nil {
		t.Fatal(err)
	}
	check(ai, "personal", "next")
	check(domestic, "personal", "next")
	journal, err = readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal == nil || len(journal.Targets) != 2 || journal.Targets[workbuddyDomestic].Deferred || journal.Routes["next"] != "next" {
		t.Fatalf("upgraded edition not refreshed: %+v %v", journal, err)
	}
	if err := apply("both", verifiedAI, verifiedDomestic); err != nil {
		t.Fatal(err)
	}
	check(ai, "personal", "both")
	check(domestic, "personal", "both")
	if err := apply("future", upgraded, workbuddyIdentity(workbuddyInternational, "international", "2040.8.7+42", true)); err != nil {
		t.Fatal(err)
	}
	check(ai, "personal", "future")
	check(domestic, "personal", "future")
	if err := apply("domestic", upgraded); err != nil {
		t.Fatal(err)
	}
	check(domestic, "personal", "domestic")
	check(ai, "personal", "future")
	if err := a.updateWorkBuddyForInstalls(t.Context(), nil, func(context.Context) []workbuddyInstall { return nil }); err != nil {
		t.Fatal(err)
	}
	check(ai, "personal")
	check(domestic, "personal")
	// An explicit profile is still a single target. Installation verification
	// is independent of the path override.
	a.options.WorkBuddyHome = filepath.Dir(domestic)
	if err := apply("explicit", verifiedAI, updating); err != nil {
		t.Fatal(err)
	}
	check(domestic, "personal", "explicit")
	check(ai, "personal")
	for _, item := range a.workbuddyCompatibilitySnapshot() {
		if item.CanLaunch {
			t.Fatal("directory override expanded launch authorization")
		}
	}
	if err := a.updateWorkBuddyForInstalls(t.Context(), nil, func(context.Context) []workbuddyInstall { return nil }); err != nil {
		t.Fatal(err)
	}
	check(domestic, "personal")
}

func TestWorkBuddyUpgradePreservesClientEncodingAndOrder(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	paths := []string{
		filepath.Join(a.options.Home, ".workbuddy", "models.json"),
		filepath.Join(a.options.Home, ".workbuddy-ai", "models.json"),
	}
	for _, path := range paths {
		if err := writeJSON(path, object{"models": []any{object{"id": "mine"}}, "availableModels": []string{"mine"}}); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(domestic, international string) error {
		return a.updateWorkBuddyForInstalls(t.Context(), []object{workbuddyTestEntry("alias", a.workbuddyGatewayURL(), "synthetic")}, func(context.Context) []workbuddyInstall {
			return []workbuddyInstall{
				workbuddyIdentity(workbuddyDomestic, "domestic", domestic, true),
				workbuddyIdentity(workbuddyInternational, "international", international, true),
			}
		})
	}
	if err := apply("5.12.3", "5.12.3"); err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{}
	for i, path := range paths {
		doc := obj(readWorkBuddyTestValue(t, path))
		rows := arr(doc["models"])
		obj(rows[1])["apiKey"] = object{"$wbEncrypted": 1, "envelope": []string{"cn", "ai"}[i]}
		rows[0], rows[1] = rows[1], rows[0]
		want[path] = jsonBytes(doc)
		if err := os.WriteFile(path, want[path], 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, versions := range [][2]string{{"5.13.1", "6.0.0"}, {"12.8.0+732", "5.12.3"}} {
		if err := apply(versions[0], versions[1]); err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want[path]) {
				t.Fatalf("compatible upgrade rewrote a client-managed file: %v", err)
			}
		}
	}
	if err := a.restoreWorkBuddy(); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		doc := obj(readWorkBuddyTestValue(t, path))
		if rows := arr(doc["models"]); len(rows) != 1 || workbuddyModelID(rows[0]) != "mine" || !reflect.DeepEqual(stringsOf(doc["availableModels"]), []string{"mine"}) {
			t.Fatal("restore did not preserve the personal row and allow-list")
		}
	}
}

func TestWorkBuddyUpgradeExplicitProfileRechecksCapabilitiesUnderLock(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	a.options.WorkBuddyHome = filepath.Join(a.options.Home, ".workbuddy")
	calls := 0
	discover := func(context.Context) []workbuddyInstall {
		row := workbuddyIdentity(workbuddyDomestic, "domestic", "6.1.2", true)
		calls++
		if calls > 1 {
			row.checkCapabilities("custom_models_unavailable")
		}
		return []workbuddyInstall{row}
	}
	entries := []object{workbuddyTestEntry("test", a.workbuddyGatewayURL(), "synthetic")}
	if err := a.updateWorkBuddyForInstalls(t.Context(), entries, discover); !errors.Is(err, errWorkBuddyUpdating) {
		t.Fatal("installation changed during explicit profile update", err)
	}
	if err := a.updateWorkBuddyConfig(t.Context(), entries); !errors.Is(err, errWorkBuddyCustomModels) {
		t.Fatal("disabled product was accepted on retry", err)
	}
	if workbuddyPathExists(filepath.Join(a.options.WorkBuddyHome, "models.json")) || workbuddyPathExists(a.workbuddyJournalPath()) {
		t.Fatal("unexpected files for an unavailable target")
	}
}

func TestWorkBuddyUpgradePreservesPendingAndConflictedOwnership(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	entries := []object{workbuddyTestEntry("original", a.workbuddyGatewayURL(), "synthetic")}
	verified := workbuddyIdentity(workbuddyDomestic, "domestic", "5.12.3", true)
	upgraded := workbuddyIdentity(workbuddyDomestic, "domestic", "5.13.1", true)
	if err := a.updateWorkBuddyForInstalls(t.Context(), entries, func(context.Context) []workbuddyInstall {
		return []workbuddyInstall{verified}
	}); err != nil {
		t.Fatal(err)
	}
	journal, _ := os.ReadFile(a.workbuddyJournalPath())
	original, _ := os.ReadFile(domestic)
	assertPreserved := func(expected []byte) {
		t.Helper()
		for path, want := range map[string][]byte{domestic: expected, a.workbuddyJournalPath(): journal} {
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(want, got) {
				t.Fatal("unexpected mutation during upgrade", path, err)
			}
		}
	}
	entries = []object{workbuddyTestEntry("changed", a.workbuddyGatewayURL(), "synthetic")}
	for _, pending := range [][]workbuddyInstall{nil, {workbuddyIdentity(workbuddyDomestic, "domestic", "5.13.1", false)}} {
		if err := a.updateWorkBuddyForInstalls(t.Context(), entries, func(context.Context) []workbuddyInstall { return pending }); !errors.Is(err, errWorkBuddyUpdating) {
			t.Fatal("uncertain install accepted", err)
		}
		assertPreserved(original)
	}
	calls := 0
	if err := a.updateWorkBuddyForInstalls(t.Context(), entries, func(context.Context) []workbuddyInstall {
		calls++
		if calls == 1 {
			return []workbuddyInstall{verified}
		}
		return []workbuddyInstall{upgraded}
	}); !errors.Is(err, errWorkBuddyUpdating) {
		t.Fatal("upgrade during lock acquisition committed", err)
	}
	assertPreserved(original)
	edited := bytes.Replace(original, []byte("Managed"), []byte("Edited"), 1)
	if err := os.WriteFile(domestic, edited, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.updateWorkBuddyForInstalls(t.Context(), entries, func(context.Context) []workbuddyInstall {
		return []workbuddyInstall{upgraded}
	}); err == nil || errors.Is(err, errWorkBuddyMissing) || errors.Is(err, errWorkBuddyUpdating) {
		t.Fatal("external edit was not surfaced", err)
	}
	assertPreserved(edited)
}
