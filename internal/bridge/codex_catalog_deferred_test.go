package bridge

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func validCatalogFixture() object {
	return object{"models": []any{fallbackModel("gpt-test", "GPT Test", 1)}}
}

func TestCodexInjectionDefersOccupiedCatalogReplacement(t *testing.T) {
	a, config := codexConfigFixture(t, "model_provider = 'openai'\n")
	catalog := a.path("codex-model-catalog.json")
	if err := writeJSON(catalog, validCatalogFixture()); err != nil {
		t.Fatal(err)
	}
	a.models.writeCatalog = func(string, any) error { return errors.New("synthetic sharing violation") }
	if err := a.injectCodex(); err != nil {
		t.Fatal("an occupied valid picker disabled the bridge", err)
	}
	if !a.models.deferredCatalog() {
		t.Fatal("occupied picker was not marked for a later refresh")
	}
	live, err := os.ReadFile(config)
	if err != nil || !strings.Contains(string(live), `[model_providers.kobashi]`) {
		t.Fatal("bridge configuration was not committed", err)
	}
	a.models.writeCatalog = writeJSON
	deferred, err := a.models.retryDeferredCatalog()
	if err != nil || deferred {
		t.Fatal("picker did not recover after the reader released it", deferred, err)
	}
}

func TestCodexInjectionRejectsCatalogFailureWithoutFallback(t *testing.T) {
	a, _ := codexConfigFixture(t, "model_provider = 'openai'\n")
	a.models.writeCatalog = func(string, any) error { return errors.New("synthetic write failure") }
	if err := a.injectCodex(); err == nil {
		t.Fatal("missing picker was accepted after a write failure")
	}
	if a.models.deferredCatalog() {
		t.Fatal("missing picker was advertised as a deferred valid catalog")
	}
}

func TestCodexToggleUsesValidOccupiedCatalogAndRequestsRestart(t *testing.T) {
	a := reliabilityApp(t, nil)
	a.state.Codex = false
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	a.models.writeCatalog = func(string, any) error { return errors.New("synthetic sharing violation") }

	result := controlCall(a, "/api/toggle-codex", object{})
	status := decodedServiceResponse(t, result)
	if result.Code != 200 || !a.snapshot().Codex || !a.active("codex") ||
		nested(status, "providers", "codex", "phase") != "needs_restart" ||
		nested(status, "providers", "codex", "reason") != "restart_required" {
		t.Fatalf("valid occupied catalog did not keep Codex active: HTTP %d %s", result.Code, result.Body)
	}
}

func TestCodexDeferredCatalogLaunchState(t *testing.T) {
	for _, test := range []struct {
		name, state             string
		wasDeferred, deferred   bool
		wantRestart, wantActive bool
	}{
		{name: "running-client-keeps-old-picker", state: "already_running", wasDeferred: true, wantRestart: true},
		{name: "new-client-reads-retried-picker", state: "opened", wasDeferred: true, wantActive: true},
		{name: "still-occupied", state: "opened", wasDeferred: true, deferred: true, wantRestart: true},
		{name: "ordinary-open", state: "already_running", wantActive: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := reliabilityApp(t, nil)
			a.state.Codex = true
			result := object{"state": test.state}
			a.finishCodexLaunch(test.wasDeferred, test.deferred, result)
			row := a.providerSummary(object{})["providers"].(map[string]providerState)["codex"]
			if (result["restartRequired"] == true) != test.wantRestart || (row.Phase == "active") != test.wantActive {
				t.Fatal(result, row)
			}
		})
	}
}
