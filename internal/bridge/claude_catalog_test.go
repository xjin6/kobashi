package bridge

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestClaudeActivationPublishesCapabilitiesBeforeSelectingProfile(t *testing.T) {
	model := serviceTestModel("gpt-5.6-sol", "OpenAI", "/responses")
	obj(model["capabilities"])["limits"] = object{"max_context_window_tokens": 1050000, "max_prompt_tokens": 922000}
	models := []object{model}
	offline := false
	var requests int
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/models" {
			t.Fatalf("Claude bootstrap unexpectedly used %s %s", r.Method, r.URL.Path)
		}
		requests++
		if offline {
			return nil, errors.New("fixture offline")
		}
		return response(200, object{"data": models}), nil
	})
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported Desktop platform")
	}
	if err := os.MkdirAll(dirs[1], 0700); err != nil {
		t.Fatal(err)
	}
	files, _ := desktopFiles(dirs)
	prepareServiceApp(a, nil)
	a.state.Claude = false
	checkRows := func(want int) []any {
		t.Helper()
		profile, err := readDesktopObject(files.Profile)
		if err != nil || profile["inferenceProvider"] != "gateway" {
			t.Fatal("profile was not published", err)
		}
		rows := arr(profile["inferenceModels"])
		if len(rows) != want {
			t.Fatalf("want %d picker rows, got %v", want, rows)
		}
		return rows
	}
	toggle := func() {
		t.Helper()
		if w := controlCall(a, "/api/toggle-claude", object{}); w.Code != 200 {
			t.Fatalf("toggle failed: %d %s", w.Code, w.Body)
		}
	}
	// No Codex discovery primes the shared memory cache. This is what the
	// very first CCD process will see after the enable request returns.
	toggle()
	initial := checkRows(1)
	expected := object{"name": claudePickerID(model), "labelOverride": model["name"],
		"behavesAs": "claude-sonnet-5", "maxEffort": "max", "supports1m": true, "prefer1m": true}
	if !reflect.DeepEqual(initial[0], expected) || requests != 1 {
		t.Fatalf("initial picker: %v (catalog requests %d)", initial, requests)
	}
	meta, err := readDesktopMeta(files.Meta)
	if err != nil || meta["appliedId"] != claudeProfileID {
		t.Fatal("populated profile was not selected", err)
	}
	cache, err := os.ReadFile(a.path(claudeModelCache))
	if err != nil || bytes.Contains(cache, []byte("synthetic-account")) || bytes.Contains(cache, []byte("copilot-bearer")) {
		t.Fatal("missing or credential-bearing Desktop cache", err)
	}
	coldStart := func(account string) {
		t.Helper()
		a.mu.Lock()
		a.state.Token = account
		a.rawModels = nil
		a.rawAt = time.Time{}
		a.accountGeneration++
		a.mu.Unlock()
		toggle()
	}
	toggle() // turn off; restoration removes the managed profile
	offline = true
	coldStart("synthetic-account")
	if !reflect.DeepEqual(checkRows(1), initial) {
		t.Fatal("same-account offline restart lost its picker metadata")
	}
	toggle()
	coldStart("different-fixture-account")
	checkRows(0)
	toggle()
	offline = false
	models = []object{}
	coldStart("synthetic-account")
	checkRows(0)
	toggle()
	offline = true
	coldStart("synthetic-account")
	checkRows(0) // an authoritative empty result supersedes older models
	toggle()
}

func TestClaudeDesktopEnabledSessionRestoresCompleteProfile(t *testing.T) {
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/copilot_internal/v2/token":
			return response(200, object{"token": "fixture-bearer", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		case "/models":
			model := serviceTestModel("future-engine", "Example", "/chat/completions")
			obj(model["capabilities"])["limits"] = object{"max_prompt_tokens": 1000000}
			return response(200, object{"data": []object{model}}), nil
		default:
			return nil, errors.New("unexpected network path")
		}
	})
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported Desktop platform")
	}
	if err := os.MkdirAll(dirs[1], 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(a.path("session.json"), session{Token: "fixture", Claude: true}); err != nil {
		t.Fatal(err)
	}
	a.initialize()
	files, _ := desktopFiles(dirs)
	profile, err := readDesktopObject(files.Profile)
	rows := arr(profile["inferenceModels"])
	if err != nil || len(rows) != 1 || obj(rows[0])["maxEffort"] != "max" || obj(rows[0])["prefer1m"] != true {
		t.Fatalf("restore did not publish a complete picker: rows=%v, err=%v", rows, err)
	}
}

func TestSignInPreparesClaudeAndGrokEvenIfCodexConfigFails(t *testing.T) {
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/user":
			return response(200, object{"login": "fixture"}), nil
		case "/copilot_internal/v2/token":
			return response(200, object{"token": "fixture-bearer", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		case "/models":
			return response(200, object{"data": []object{serviceTestModel("fixture", "Example", "/responses")}}), nil
		}
		return nil, errors.New("unexpected network path")
	})
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported Desktop platform")
	}
	if err := os.MkdirAll(dirs[1], 0700); err != nil {
		t.Fatal(err)
	}
	pref := a.path("codex-native-auth.json")
	if err := writeAtomic(pref, []byte("invalid")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(pref); err != nil {
			t.Error(err)
		}
	})
	if value, err := a.validateToken(context.Background(), "fixture-account", "token"); err != nil || value["ok"] != true || value["codexEnabled"] != false || value["claudeEnabled"] != true || value["providers"].(map[string]providerState)["codex"].Reason == "" {
		t.Fatal("login must succeed while surfacing the Codex preference failure on its own row", err, value)
	}
	files, _ := desktopFiles(dirs)
	profile, err := readDesktopObject(files.Profile)
	if err != nil || len(arr(profile["inferenceModels"])) != 1 {
		t.Fatal("Codex error prevented Claude profile setup", err)
	}
	if _, err = os.Stat(a.path("grok-gateway.key")); err != nil {
		t.Fatal("Codex error prevented Grok setup", err)
	}
}

func TestClaudeModelDiscoveryReportsWindowAndPromptSeparately(t *testing.T) {
	for _, tc := range []struct {
		name          string
		total, prompt any
		levels        []string
		long          bool
		promptOut     int
		template      string
	}{
		{"long lower prompt", 1050000, 922000, []string{"low", "medium", "high", "xhigh", "max"}, true, 922000, "claude-sonnet-5"},
		{"200k without xhigh", 200000, 180000, []string{"low", "medium", "high"}, false, 180000, "claude-sonnet-4-6"},
		{"400k with xhigh", 400000, 272000, []string{"low", "medium", "high", "xhigh"}, false, 272000, "claude-sonnet-5"},
		{"legacy numeric text", "1000000", "900000", []string{"low", "medium"}, true, 900000, "claude-sonnet-5"},
		{"malformed total", 0.5, 1000000, []string{"low", "medium"}, true, 1000000, "claude-sonnet-5"},
		{"unknown prompt", 1000000, nil, []string{"low", "medium"}, true, 0, "claude-sonnet-5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := serviceTestModel("fixture-ai", "Example", "/responses")
			caps := obj(model["capabilities"])
			caps["limits"] = object{"max_context_window_tokens": tc.total, "max_prompt_tokens": tc.prompt}
			obj(caps["supports"])["reasoning_effort"] = nil
			caps["reasoning_effort"] = tc.levels
			routes := buildClaudeRoutes([]object{model})
			disk := obj(claudeDesktopModels(routes)[0])
			served := obj(arr(listClaudeRouteModels(routes, true)["data"])[0])
			if disk["name"] != served["id"] || disk["behavesAs"] != tc.template || disk["maxEffort"] != tc.levels[len(tc.levels)-1] ||
				(disk["prefer1m"] == true) != tc.long || (disk["supports1m"] == true) != tc.long || (served["supports_1m"] == true) != tc.long {
				t.Fatalf("inconsistent profile and discovery: %v, %v", disk, served)
			}
			if n, present := served["max_input_tokens"]; present != (tc.promptOut > 0) || int(number(n)) != tc.promptOut {
				t.Fatalf("published input limit %v, want %d", n, tc.promptOut)
			}
		})
	}
}

func TestClaudeOpenPreparesPickerBeforeLaunchAndRespectsManualSelection(t *testing.T) {
	model := serviceTestModel("fixture", "Example", "/responses")
	a := desktopTestApp(t)
	prepareServiceApp(a, []object{model})
	dirs := claudeDesktopDirs(a.options.Home, runtime.GOOS, "")
	if len(dirs) != 2 {
		t.Skip("unsupported Desktop platform")
	}
	if err := os.MkdirAll(dirs[1], 0700); err != nil {
		t.Fatal(err)
	}
	files, _ := desktopFiles(dirs)
	if err := a.applyClaudeDesktop(nil, false); err != nil {
		t.Fatal(err)
	}
	wantProfile := claudeProfileID
	launcher := &desktopLauncher{Platform: "windows", pending: map[string]*launchOperation{},
		Run: func(_ context.Context, _ string, _, _ []string) (string, error) {
			meta, err := readDesktopMeta(files.Meta)
			if err != nil || meta["appliedId"] != wantProfile {
				t.Fatalf("unexpected selected profile: %v, %v", meta, err)
			}
			if wantProfile == claudeProfileID {
				profile, err := readDesktopObject(files.Profile)
				rows := arr(profile["inferenceModels"])
				if err != nil || len(rows) != 1 || obj(rows[0])["maxEffort"] != "max" {
					t.Fatal("launcher reached the OS before publishing the effort menu")
				}
			}
			return "opened", nil
		}}
	appLaunchers.Store(a, launcher)
	t.Cleanup(func() { appLaunchers.Delete(a) })
	open := func() {
		t.Helper()
		if w := controlCall(a, "/api/claude/open", object{}); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	open()
	wantProfile = "user-choice"
	if err := writeDesktopObject(files.Meta, object{"entries": []object{{"id": wantProfile}}, "appliedId": wantProfile}); err != nil {
		t.Fatal(err)
	}
	open()
}
