package bridge

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestSettingsReadRetriesPartialWritesAndReturnsFreshCompleteBytes(t *testing.T) {
	complete := []byte(`{"env":{"ANTHROPIC_MODEL":"user-choice"},"permissions":{"allow":["keep"]}}`)
	reads := [][]byte{[]byte{}, []byte(`{"env":`), complete}
	calls := 0
	var waits []time.Duration
	value, source, err := readSettingsObjectWithRetry("settings.json", func(path string) ([]byte, error) {
		if path != "settings.json" || calls >= len(reads) {
			t.Fatalf("unexpected read %q #%d", path, calls)
		}
		result := reads[calls]
		calls++
		return result, nil
	}, func(delay time.Duration) { waits = append(waits, delay) })
	if err != nil || calls != 3 || !bytes.Equal(source, complete) || nested(value, "env", "ANTHROPIC_MODEL") != "user-choice" {
		t.Fatal(value, string(source), calls, err)
	}
	if !reflect.DeepEqual(waits, []time.Duration{20 * time.Millisecond, 50 * time.Millisecond}) {
		t.Fatal(waits)
	}
}

func TestSettingsRetryReopensTheRealFileAfterWriterCompletes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	partial, complete := []byte(`{"permissions":`), []byte(`{"permissions":{"allow":["user-rule"]},"env":{"CUSTOM":"preserved"}}`)
	if err := os.WriteFile(file, partial, 0600); err != nil {
		t.Fatal(err)
	}
	calls, waits := 0, 0
	value, source, err := readSettingsObjectWithRetry(file, func(path string) ([]byte, error) {
		calls++
		return readOptional(path)
	}, func(delay time.Duration) {
		waits++
		if delay != 20*time.Millisecond {
			t.Fatal(delay)
		}
		// Deterministically model the independent writer completing during the
		// backoff, without a scheduling-sensitive goroutine or wall-clock sleep.
		if err := os.WriteFile(file, complete, 0600); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil || calls != 2 || waits != 1 || !bytes.Equal(source, complete) || nested(value, "env", "CUSTOM") != "preserved" {
		t.Fatal(value, string(source), calls, waits, err)
	}
	live, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(live, complete) {
		t.Fatal("reader modified the completed file", err)
	}
}

func TestSettingsPersistentSyntaxFailureHasBoundedRetriesAndNoMutation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	broken := []byte(`{"env":{"CUSTOM":"unfinished`)
	if err := os.WriteFile(file, broken, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	var waits []time.Duration
	value, source, err := readSettingsObjectWithRetry(file, func(path string) ([]byte, error) { calls++; return readOptional(path) }, func(delay time.Duration) { waits = append(waits, delay) })
	if err == nil || err.Error() != "invalid JSON configuration: "+file || value != nil || !bytes.Equal(source, broken) || calls != 5 {
		t.Fatal(value, string(source), calls, err)
	}
	expected := []time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}
	if !reflect.DeepEqual(waits, expected) {
		t.Fatal(waits)
	}
	var total time.Duration
	for _, delay := range waits {
		total += delay
	}
	if total != 370*time.Millisecond || total >= 500*time.Millisecond {
		t.Fatal(total)
	}
	live, readErr := os.ReadFile(file)
	if readErr != nil || !bytes.Equal(live, broken) {
		t.Fatal("invalid configuration was overwritten or removed", readErr)
	}
}

func TestSettingsReadPreservesMissingIOAndWrongShapeSemantics(t *testing.T) {
	for _, tc := range []struct {
		name     string
		data     []byte
		readErr  error
		expected string
	}{
		{"missing", nil, nil, ""},
		{"io", nil, os.ErrPermission, "permission denied"},
		{"null", []byte(`null`), nil, "invalid JSON configuration: settings.json"},
		{"array", []byte(`[]`), nil, "invalid JSON configuration: settings.json"},
		{"scalar", []byte(`42`), nil, "invalid JSON configuration: settings.json"},
		{"env-type", []byte(`{"env":false}`), nil, "configuration env must be an object: settings.json"},
		{"valid", []byte(`{"env":{}}`), nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			value, source, err := readSettingsObjectWithRetry("settings.json", func(string) ([]byte, error) { calls++; return tc.data, tc.readErr }, func(time.Duration) { t.Fatal("unexpected retry") })
			if calls != 1 || !bytes.Equal(source, tc.data) {
				t.Fatal(calls, source)
			}
			if tc.readErr != nil {
				if !errors.Is(err, tc.readErr) {
					t.Fatal(err)
				}
				return
			}
			if tc.expected != "" {
				if err == nil || err.Error() != tc.expected || value != nil {
					t.Fatal(value, err)
				}
				return
			}
			if err != nil || value == nil {
				t.Fatal(value, err)
			}
			if tc.name == "missing" && (source != nil || len(value) != 0) {
				t.Fatal("missing-file semantics changed", value, source)
			}
		})
	}
}

func TestClaudeRestoreNeverReplacesPersistentlyInvalidSettingsOrBackup(t *testing.T) {
	a := testApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("network forbidden") })
	file := filepath.Join(a.options.Home, ".claude", "settings.json")
	broken, backup := []byte(`{"env":`), []byte(`{"env":{"CUSTOM":"original"},"permissions":{"allow":["keep"]}}`)
	if err := writeAtomic(file, broken); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(file+".bak", backup); err != nil {
		t.Fatal(err)
	}
	if err := a.restoreClaude(); err == nil || err.Error() != "invalid JSON configuration: "+file {
		t.Fatal(err)
	}
	live, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(live, broken) {
		t.Fatal("invalid live file changed", err)
	}
	saved, err := os.ReadFile(file + ".bak")
	if err != nil || !bytes.Equal(saved, backup) {
		t.Fatal("recovery backup changed", err)
	}
}

func TestClaudeDesktopInjectionSurvivesPersistentInvalidCLISettings(t *testing.T) {
	a := testApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("network forbidden") })
	settings := filepath.Join(a.options.Home, ".claude", "settings.json")
	broken := []byte(`{"env":{"CUSTOM":"keep"}}
{"runtime":true}
`)
	if err := writeAtomic(settings, broken); err != nil {
		t.Fatal(err)
	}
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported Claude Desktop platform")
	}
	if err := os.MkdirAll(dirs[1], 0700); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.rawModels = []object{serviceTestModel("gpt-6-test", "OpenAI", "/responses")}
	a.mu.Unlock()

	if err := a.injectClaude(); err != nil {
		t.Fatal(err)
	}
	live, err := os.ReadFile(settings)
	if err != nil || !bytes.Equal(live, broken) {
		t.Fatal("invalid CLI settings were changed", err)
	}
	target, _ := desktopFiles(dirs)
	meta, err := readDesktopMeta(target.Meta)
	if err != nil || meta["appliedId"] != claudeProfileID {
		t.Fatal("Desktop profile was not selected", meta, err)
	}
	profile, err := readDesktopObject(target.Profile)
	if err != nil || profile["inferenceProvider"] != "gateway" || profile["inferenceGatewayBaseUrl"] != fmt.Sprintf("http://127.0.0.1:%d/claude-desktop", a.options.Ports.Claude) {
		t.Fatal("Desktop gateway was not configured", profile, err)
	}
	journal, err := readDesktopObject(a.path("claude-desktop-state.json"))
	if err != nil || journal["phase"] != "active" {
		t.Fatal("Desktop ownership journal was not committed", journal, err)
	}

	if err := a.restoreClaude(); err != nil {
		t.Fatal(err)
	}
	live, err = os.ReadFile(settings)
	if err != nil || !bytes.Equal(live, broken) {
		t.Fatal("restore changed invalid CLI settings", err)
	}
	if _, err = os.Stat(a.path("claude-desktop-state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Desktop journal was not removed", err)
	}
}
