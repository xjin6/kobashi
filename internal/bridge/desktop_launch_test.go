package bridge

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCodexLaunchArgumentsPreserveNativeAuthOptOut(t *testing.T) {
	for _, native := range []bool{false, true} {
		args := desktopCodexArguments("/Applications/Codex.app", "/isolated", "/isolated/.codex", map[string]string{"HTTPS_PROXY": "http://127.0.0.1:7890"}, native)
		hasKey, hasBase := false, false
		for _, arg := range args {
			hasKey = hasKey || arg == "OPENAI_API_KEY="
			hasBase = hasBase || arg == "OPENAI_BASE_URL="
		}
		if hasKey != native || hasBase != native {
			t.Fatal("native opt-out overridden", native, args)
		}
		if !contains(args, "HTTPS_PROXY=http://127.0.0.1:7890") || !contains(args, "https_proxy=http://127.0.0.1:7890") || contains(args, "-n") {
			t.Fatal(args)
		}
	}
}
func TestWindowsCodexLaunchPreservesLegacyEnvironment(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "native"}[native], func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("LOCALAPPDATA", home)
			t.Setenv("OPENAI_API_KEY", "PROXY_MANAGED")
			t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:18921/v1")
			file := filepath.Join(home, "Programs", "OpenAI", "Codex", "Codex.exe")
			activated := false
			var environment []string
			l := &desktopLauncher{Platform: "windows", Home: home, CodexHome: filepath.Join(home, ".codex"), Exists: func(p string) bool { return p == file }, Wait: waitLaunch, NativeAccount: func() (bool, error) { return native, nil }, Run: func(_ context.Context, _ string, args, env []string) (string, error) {
				switch args[len(args)-1] {
				case windowsCodexDiscovery:
					return "[]", nil
				case windowsCodexProcesses:
					if !activated {
						return "[]", nil
					}
					return string(jsonBytes([]object{{"pid": 42, "executable": file}})), nil
				case windowsCodexActivate:
					environment = env
					activated = true
					return "", nil
				}
				return "", errors.New("unexpected script")
			}}
			result, e := l.openWindowsCodex(context.Background())
			if e != nil || result["state"] != "opened" {
				t.Fatal(result, e)
			}
			expected := "OPENAI_API_KEY=PROXY_MANAGED"
			if native {
				expected = "OPENAI_API_KEY="
			}
			if !contains(environment, expected) {
				t.Fatal(native, environment)
			}
			if native && !contains(environment, "OPENAI_BASE_URL=") {
				t.Fatal("native base not cleared")
			}
			if !native && !contains(environment, "OPENAI_BASE_URL=http://127.0.0.1:18921/v1") {
				t.Fatal("legacy base removed")
			}
		})
	}
}
func TestDesktopProxyMappingAndAutoProxyFailure(t *testing.T) {
	got, e := parseDesktopProxy("HTTPEnable : 1\nHTTPProxy : localhost\nHTTPPort : 7890\nSOCKSEnable : 1\nSOCKSProxy : ::1\nSOCKSPort : 1080\n")
	if e != nil || !reflect.DeepEqual(got, map[string]string{"HTTP_PROXY": "http://localhost:7890", "ALL_PROXY": "socks5h://[::1]:1080"}) {
		t.Fatal(got, e)
	}
	for _, text := range []string{"ProxyAutoConfigEnable : 1", "HTTPEnable : 1\nHTTPProxy : user@host\nHTTPPort : 80", "HTTPEnable : 1\nHTTPProxy : localhost\nHTTPPort : 70000"} {
		if _, e = parseDesktopProxy(text); e == nil {
			t.Fatal("invalid proxy accepted", text)
		}
	}
}
func TestGrokLauncherRequiresProfileEvidenceAndReusesConfirmedWindow(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".kobashi", "grok-desktop")
	app := "/Applications/Grok.app"
	running, launched := false, 0
	prepared := 0
	const asn = "ASN:0x1-0x2:"
	runner := func(_ context.Context, file string, args, env []string) (string, error) {
		switch file {
		case "/usr/bin/plutil":
			return `{"CFBundleIdentifier":"com.grokapp.desktop","CFBundleExecutable":"grok-app"}`, nil
		case "/usr/bin/lsappinfo":
			if args[0] == "-nonames" {
				if running {
					return asn, nil
				}
				return "", nil
			}
			return `"pid"=42` + "\n" + `"LSBundlePath"="/Applications/Grok.app"`, nil
		case "/usr/bin/open":
			if !reflect.DeepEqual(args, []string{"-g", "--env", "GROK_APP_HOME=" + root, "--env", "GROK_HOME=" + filepath.Join(root, "agent-home"), app}) {
				t.Fatal(args)
			}
			launched++
			running = true
			return "", nil
		case "/usr/sbin/lsof":
			return "p42\nf1\naw\nn" + filepath.Join(root, "logs", "app.log.2026-12-06"), nil
		case "/usr/bin/osascript":
			return "activated", nil
		}
		return "", errors.New("unexpected command")
	}
	l := &desktopLauncher{Platform: "darwin", Home: home, Run: runner, Exists: func(string) bool { return true }, Ready: func() bool { return true }, Wait: waitLaunch, Prepare: func(context.Context) (string, string, error) {
		prepared++
		return root, filepath.Join(root, "agent-home"), nil
	}, pending: map[string]*launchOperation{}}
	result, e := l.open(context.Background(), "grok")
	if e != nil || result["state"] != "opened" || prepared != 1 || launched != 1 {
		t.Fatal(result, e, prepared, launched)
	}
	result, e = l.open(context.Background(), "grok")
	if e != nil || result["state"] != "already_running" || prepared != 2 || launched != 1 {
		t.Fatal(result, e, prepared, launched)
	}
	l.confirmed = nil
	if _, e = l.open(context.Background(), "grok"); e == nil || e.Error() != "grok_other_profile_running" {
		t.Fatal("adopted foreign process", e)
	}
	if launched != 1 || prepared != 2 {
		t.Fatal("mutated foreign profile")
	}
}
func TestGrokForeignProviderNonStringURLsFailClosed(t *testing.T) {
	providers, e := grokDesktopProviders(profileTestCatalog("grok-4.6"))
	if e != nil {
		t.Fatal(e)
	}
	source := grokProfileConfig(providers, "http://127.0.0.1:18924/v1", "key", nil)
	settings := object{"sessionDataMode": "independent", "officialAuxInject": false, "modelId": "grok-4.6"}
	for _, value := range []string{"123", "{}", "false", "[\"x\"]", "unparseable"} {
		changed := source + "\n[model.foreign]\nbase_url = " + value + "\n"
		if _, _, e = refreshGrokConfig(changed, settings, providers, "http://127.0.0.1:18924/v1", "key"); e == nil {
			t.Fatal("unparseable foreign provider accepted", value)
		}
	}
	for _, empty := range []string{`""`, `''`, `"" # deliberately empty`} {
		if _, _, e = refreshGrokConfig(source+"\n[model.foreign]\nbase_url = "+empty+"\n", settings, providers, "http://127.0.0.1:18924/v1", "key"); e != nil {
			t.Fatal(empty, e)
		}
	}
}
func TestSearchPathCanonicalizationBlocksDotSegmentEscape(t *testing.T) {
	for _, raw := range []string{"https://example.com/allowed/../private", "https://example.com/allowed/%2e%2e/private", "https://example.com/allowed/.%2E/private", "https://example.com/allowed/%2E./private"} {
		u := searchWebURL(raw)
		if matchesSearchDomain(u, "example.com/allowed") {
			t.Fatal("escaped allowed path", raw)
		}
		if !matchesSearchDomain(u, "example.com/private") {
			t.Fatal("blocked path escape not recognized", raw, u)
		}
	}
	if !matchesSearchDomain(searchWebURL("https://example.com/allowed%2Fprivate"), "example.com/allowed%2F") {
		t.Fatal("decoded escaped path separator")
	}
	a, b := searchWebURL("https://EXAMPLE.com:0443/a?utm_source=x&query=1"), searchWebURL("https://example.com/a?query=1")
	if searchSourceKey(a) != searchSourceKey(b) {
		t.Fatal(a, b, searchSourceKey(a), searchSourceKey(b))
	}
	if strings.Contains(searchSourceKey(a), "utm_") {
		t.Fatal("tracking query retained")
	}
}
