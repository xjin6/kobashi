package bridge

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func desktopTestApp(t *testing.T) *App {
	return testApp(t, func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network forbidden in config tests")
	})
}
func TestClaudeDesktopJournalPreservesForeignGatewayAndRuntimeEdits(t *testing.T) {
	a := desktopTestApp(t)
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported config platform")
	}
	target, _ := desktopFiles(dirs)
	first := object{"deploymentMode": "custom", "unrelated": "one"}
	second := object{"deploymentMode": "3p", "unrelated": "two"}
	meta := object{"appliedId": "personal", "entries": []any{object{"id": "personal", "name": "Personal", "custom": true}}, "other": "keep"}
	profile := object{"unrelated": "managed-file-user-field"}
	for path, value := range map[string]object{target.Configs[0]: first, target.Configs[1]: second, target.Meta: meta, target.Profile: profile} {
		if e := writeDesktopObject(path, value); e != nil {
			t.Fatal(e)
		}
	}
	routes := buildClaudeRoutes([]object{serviceTestModel("gpt-6-test", "OpenAI", "/responses")})
	if e := a.applyClaudeDesktop(routes, false); e != nil {
		t.Fatal(e)
	}
	key, e := a.claudeGatewayKey()
	if e != nil {
		t.Fatal(e)
	}
	injected, e := readDesktopObject(target.Profile)
	if e != nil {
		t.Fatal(e)
	}
	if injected["inferenceGatewayApiKey"] != key || nested(obj(arr(injected["inferenceModels"])[0]), "maxEffort") != "max" {
		t.Fatal(injected)
	}
	config, _ := readDesktopObject(target.Configs[0])
	config["live-change"] = true
	if e = writeDesktopObject(target.Configs[0], config); e != nil {
		t.Fatal(e)
	}
	if e = a.applyClaudeDesktop(routes, true); e != nil {
		t.Fatal(e)
	}
	if e = a.restoreClaudeDesktop(); e != nil {
		t.Fatal(e)
	}
	want := copyObject(first)
	want["live-change"] = true
	got, _ := readDesktopObject(target.Configs[0])
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	got, _ = readDesktopObject(target.Configs[1])
	if !reflect.DeepEqual(got, second) {
		t.Fatal(got)
	}
	got, _ = readDesktopObject(target.Meta)
	if !reflect.DeepEqual(got, meta) {
		t.Fatal(got)
	}
	got, _ = readDesktopObject(target.Profile)
	if !reflect.DeepEqual(got, profile) {
		t.Fatal(got)
	}
	if _, e = os.Stat(a.path("claude-desktop-state.json")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("journal not cleared", e)
	}
}
func TestClaudeDesktopExternalProfileSelectionSurvivesRestore(t *testing.T) {
	a := desktopTestApp(t)
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	target, _ := desktopFiles(dirs)
	if e := writeDesktopObject(target.Configs[0], object{"deploymentMode": "native"}); e != nil {
		t.Fatal(e)
	}
	if e := a.applyClaudeDesktop(nil, false); e != nil {
		t.Fatal(e)
	}
	meta, _ := readDesktopObject(target.Meta)
	meta["appliedId"] = "new-personal"
	meta["entries"] = append(arr(meta["entries"]), object{"id": "new-personal", "name": "New Personal"})
	if e := writeDesktopObject(target.Meta, meta); e != nil {
		t.Fatal(e)
	}
	if e := a.restoreClaudeDesktop(); e != nil {
		t.Fatal(e)
	}
	got, _ := readDesktopObject(target.Meta)
	if got["appliedId"] != "new-personal" || len(arr(got["entries"])) != 1 {
		t.Fatal(got)
	}
	config, _ := readDesktopObject(target.Configs[0])
	if config["deploymentMode"] != "3p" {
		t.Fatal("changed newly selected deployment", config)
	}
}
func TestClaudeDesktopWindowsRedirectedFolders(t *testing.T) {
	home, local := t.TempDir(), t.TempDir()
	custom := filepath.Join(local, "ClaudeEnterprise")
	if e := writeDesktopObject(filepath.Join(custom, "claude_desktop_config.json"), object{}); e != nil {
		t.Fatal(e)
	}
	dirs := claudeDesktopDirs(home, "windows", local)
	if dirs[0] != custom || dirs[1] != filepath.Join(local, "Claude-3p") {
		t.Fatal(dirs)
	}
	if strings.HasPrefix(dirs[0], home) {
		t.Fatal("ignored redirected LocalAppData")
	}
}
func TestClaudeGatewayKeyContinuityAndSymlinkRefusal(t *testing.T) {
	a := desktopTestApp(t)
	path := a.path("claude-gateway-key")
	if e := writeAtomic(path, []byte("legacy-key\n")); e != nil {
		t.Fatal(e)
	}
	key, e := a.claudeGatewayKey()
	if e != nil || key != "legacy-key" {
		t.Fatal(key, e)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if e = os.Remove(path); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(t.TempDir(), "key")
	if e = os.WriteFile(outside, []byte("foreign"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(outside, path); e != nil {
		t.Fatal(e)
	}
	if _, e = a.claudeGatewayKey(); e == nil {
		t.Fatal("followed key symlink")
	}
	content, _ := os.ReadFile(outside)
	if string(content) != "foreign" {
		t.Fatal("changed foreign key")
	}
}

func TestClaudeRepurposedDesktopProfileSurvivesRefreshAndDisable(t *testing.T) {
	for _, customKey := range []bool{false, true} {
		t.Run(map[bool]string{true: "new key", false: "old local key"}[customKey], func(t *testing.T) {
			a := desktopTestApp(t)
			dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
			if len(dirs) != 2 {
				t.Skip("unsupported Desktop platform")
			}
			target, _ := desktopFiles(dirs)
			if err := writeDesktopObject(target.Configs[0], object{}); err != nil {
				t.Fatal(err)
			}
			if err := a.applyClaudeDesktop(nil, false); err != nil {
				t.Fatal(err)
			}
			p, err := readDesktopObject(target.Profile)
			if err != nil {
				t.Fatal(err)
			}
			const foreignURL = "https://example.invalid/another-gateway"
			p["inferenceGatewayBaseUrl"] = foreignURL
			p["inferenceModels"] = []any{"foreign-only"}
			if customKey {
				p["inferenceGatewayApiKey"] = "foreign-key"
			}
			if err = writeDesktopObject(target.Profile, p); err != nil {
				t.Fatal(err)
			}
			for _, refresh := range []bool{true, false} {
				if err = a.applyClaudeDesktop(nil, refresh); err != nil {
					t.Fatal(err)
				}
				live, err := readDesktopObject(target.Profile)
				if err != nil || !reflect.DeepEqual(live, p) {
					t.Fatal("repurposed gateway was overwritten on refresh/start")
				}
			}
			if err = a.restoreClaudeDesktop(); err != nil {
				t.Fatal(err)
			}
			got, err := readDesktopObject(target.Profile)
			if !customKey {
				delete(p, "inferenceGatewayApiKey")
			}
			if err != nil || !reflect.DeepEqual(got, p) {
				t.Fatal("repurposed profile was changed on disable")
			}
			meta, err := readDesktopMeta(target.Meta)
			if err != nil || meta["appliedId"] != claudeProfileID || len(arr(meta["entries"])) != 1 {
				t.Fatal("user's gateway was unregistered")
			}
			if _, err := os.Stat(a.path("claude-desktop-state.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("previous ownership still active")
			}
		})
	}
}

func TestClaudeSettingsPreserveLargeNumbersOutsideManagedFields(t *testing.T) {
	a := desktopTestApp(t)
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported Desktop platform")
	}
	target, _ := desktopFiles(dirs)
	cli := filepath.Join(a.options.Home, ".claude", "settings.json")
	for _, p := range []string{cli, target.Configs[0]} {
		if err := writeAtomic(p, []byte(`{"userField":9007199254740993}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.injectClaudeSettings(); err != nil {
		t.Fatal(err)
	}
	if err := a.applyClaudeDesktop(nil, false); err != nil {
		t.Fatal(err)
	}
	verify := func() {
		for _, p := range []string{cli, target.Configs[0]} {
			b, err := os.ReadFile(p)
			if err != nil || !strings.Contains(string(b), "9007199254740993") {
				t.Fatalf("numeric value in %s changed: %s (%v)", filepath.Base(p), b, err)
			}
		}
	}
	verify()
	if err := a.restoreClaude(); err != nil {
		t.Fatal(err)
	}
	verify()
}

func TestClaudeActiveRestartRespectsSameGatewayCredentialAndSelection(t *testing.T) {
	a := desktopTestApp(t)
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	target, err := desktopFiles(dirs)
	if err != nil {
		t.Skip("unsupported Desktop platform")
	}
	if err = writeDesktopObject(target.Configs[0], object{}); err != nil {
		t.Fatal(err)
	}
	if err = a.applyClaudeDesktop(nil, false); err != nil {
		t.Fatal(err)
	}
	profile, err := readDesktopObject(target.Profile)
	if err != nil {
		t.Fatal(err)
	}
	profile["inferenceGatewayApiKey"] = "user-edited"
	profile["modelDiscoveryEnabled"] = false
	if err = writeDesktopObject(target.Profile, profile); err != nil {
		t.Fatal(err)
	}
	for _, refresh := range []bool{false, true} {
		if err = a.applyClaudeDesktop(nil, refresh); err != nil {
			t.Fatal(err)
		}
		got, err := readDesktopObject(target.Profile)
		if err != nil || !reflect.DeepEqual(got, profile) {
			t.Fatal("same-gateway runtime edits were overwritten", err)
		}
	}
	meta, err := readDesktopMeta(target.Meta)
	if err != nil {
		t.Fatal(err)
	}
	meta["appliedId"] = "personal"
	meta["entries"] = append(arr(meta["entries"]), object{"id": "personal", "name": "Personal"})
	if err = writeDesktopObject(target.Meta, meta); err != nil {
		t.Fatal(err)
	}
	if err = a.applyClaudeDesktop(nil, false); err != nil {
		t.Fatal(err)
	}
	got, err := readDesktopMeta(target.Meta)
	if err != nil || !reflect.DeepEqual(got, meta) {
		t.Fatal("an already active restart reselected the Kobashi profile")
	}
}
