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
