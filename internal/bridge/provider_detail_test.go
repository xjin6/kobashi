package bridge

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestProviderFailureDetailsAreFixedAndSafe(t *testing.T) {
	for _, test := range []struct {
		message, expected string
	}{
		{`rename C:\Users\private\codex-model-catalog.json: Access is denied.`, "catalog_write"},
		{`Codex provider kobashi already belongs to another configuration`, "external_change"},
		{"The process cannot access the file because it is being used by another process.", "file_access"},
		{"candidate TOML: key model_provider is already defined", "invalid_config"},
		{"Codex config.toml changed during preparation and has been preserved", "external_change"},
		{"rename session.json: permission denied", "file_access"},
		{"unclassified internal failure at C:\\Users\\private", ""},
	} {
		if got := safeProviderDetail(errors.New(test.message)); got != test.expected {
			t.Fatalf("detail for %q: got %q want %q", test.message, got, test.expected)
		}
	}

	a := &App{providers: map[string]providerState{}}
	a.markLocked("codex", true, "failed", "configuration_failed", "catalog_write")
	data, err := json.Marshal(a.providers["codex"])
	if err != nil || !strings.Contains(string(data), `"detail":"catalog_write"`) || strings.Contains(string(data), "Users") {
		t.Fatal(string(data), err)
	}
}
