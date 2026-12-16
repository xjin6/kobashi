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
	setInstall(workbuddyReviewedVersion, true)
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
	toggle(400, "failed", "unsupported_version")
	if workbuddyPathExists(a.workbuddyJournalPath()) {
		t.Fatal("retired edition still registered")
	}
	setInstall(workbuddyReviewedVersion, true)
	toggle(200, "active", "")
	toggle(200, "paused", "")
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
	verifiedAI := workbuddyIdentity(workbuddyInternational, "international", workbuddyReviewedVersion, true)
	verifiedDomestic := workbuddyIdentity(workbuddyDomestic, "domestic", workbuddyReviewedVersion, true)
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
	check(domestic, "personal")
	journal, err = readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil || journal == nil || len(journal.Targets) != 1 || journal.Targets[workbuddyInternational].Deferred || journal.Routes["next"] != "next" {
		t.Fatalf("retired edition still active: %+v %v", journal, err)
	}
	if err := apply("both", verifiedAI, verifiedDomestic); err != nil {
		t.Fatal(err)
	}
	check(ai, "personal", "both")
	check(domestic, "personal", "both")
	if err := apply("ignored", upgraded, workbuddyIdentity(workbuddyInternational, "international", "5.12.4", true)); !errors.Is(err, errWorkBuddyUnsupported) {
		t.Fatalf("reported success with only unverified versions: %v", err)
	}
	check(ai, "personal")
	check(domestic, "personal")
	if _, err := os.Stat(a.workbuddyJournalPath()); !os.IsNotExist(err) {
		t.Fatal("retired journal retained", err)
	}
	if err := apply("ignored", upgraded); !errors.Is(err, errWorkBuddyUnsupported) {
		t.Fatal(err)
	}
	check(domestic, "personal")
	// The deliberate single-profile override remains available on its own,
	// without making the unverified executable launchable.
	a.options.WorkBuddyHome = filepath.Dir(domestic)
	if err := apply("explicit", verifiedAI, upgraded); err != nil {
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

func TestWorkBuddyUpgradePreservesPendingAndConflictedOwnership(t *testing.T) {
	a := workbuddyUpgradeApp(t)
	domestic := filepath.Join(a.options.Home, ".workbuddy", "models.json")
	entries := []object{workbuddyTestEntry("original", a.workbuddyGatewayURL(), "synthetic")}
	verified := workbuddyIdentity(workbuddyDomestic, "domestic", workbuddyReviewedVersion, true)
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
	}); err == nil || errors.Is(err, errWorkBuddyUnsupported) || errors.Is(err, errWorkBuddyUpdating) {
		t.Fatal("external edit was not surfaced", err)
	}
	assertPreserved(edited)
}
