package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xjin6/kobashi/internal/imagemcp"
)

func reliabilityApp(t *testing.T, rt roundTripFunc) *App {
	a := testApp(t, rt)
	a.options.WorkBuddyHome = filepath.Join(a.options.Home, ".workbuddy")
	a.options.NativeCatalog = func(context.Context, string) ([]object, error) { return nil, nil }
	a.options.Executable = "/example/Kobashi"
	a.watchOnce.Do(func() {})
	a.state = session{Token: "synthetic-account", Method: "token"}
	a.bearer = "synthetic-bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	return a
}

func TestReliabilityDisabledCodexRetries(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-release:
				return response(400, object{"error": object{"message": "Unknown parameter: 'reasoning.context'."}}), nil
			}
		}
		return response(200, object{"status": "completed"}), nil
	})
	a.state.Codex = true
	a.models.sessionStarted = true
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.codex(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader("{\"model\":\"gpt-test\",\"input\":\"synthetic\",\"reasoning\":{\"context\":\"all_turns\"}}")))
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no start")
	}
	pause := controlCall(a, "/api/toggle-codex", object{})
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("not released")
	}
	if !(pause.Code == 200 && !a.snapshot().Codex && calls.Load() == 1 && w.Code != 200) {
		t.Fatalf("pause=%d enabled=%v requests=%d final=%d", pause.Code, a.snapshot().Codex, calls.Load(), w.Code)
	}
}

func TestReliabilityCodexOfflineRecovery(t *testing.T) {
	calls := 0
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			calls++
			if calls == 1 {
				return nil, errors.New("offline")
			}
			return response(200, object{"data": []object{compatibleModel("gpt-test")}}), nil
		}
		return successfulProbe(), nil
	})
	a.state.Codex = true
	a.models.setAccount(a.state.Token)
	first := a.models.ensureSession(t.Context())
	a.models.wg.Wait()
	second := a.models.ensureSession(t.Context())
	a.models.wg.Wait()
	if !(first != nil && second != nil && calls == 1) {
		t.Fatalf("firstFailed=%t secondErr=%v catalogRequests=%d visible=%d", first != nil, second, calls, len(a.models.visible()))
	}
	if err := a.models.beginRound(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	a.models.wg.Wait()
	if !(calls == 2 && len(a.models.visible()) == 1) {
		t.Fatalf("after explicit new round: catalogRequests=%d visible=%d", calls, len(a.models.visible()))
	}
}

func TestReliabilityLateConfigFailure(t *testing.T) {
	a := reliabilityApp(t, func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.options.CodexHome, "config.toml")
	if err := writeAtomic(path, []byte("model_provider = \"openai\"\n")); err != nil {
		t.Fatal(err)
	}
	a.options.WriteEnvironment = func(string, *string) error { return errors.New("synthetic environment failure") }
	result := controlCall(a, "/api/toggle-codex", object{})
	if err := a.Stop(); err != nil {
		t.Fatal(err)
	}
	b, err := New(a.options)
	if err != nil {
		t.Fatal(err)
	}
	b.watchOnce.Do(func() {})
	b.initialize()
	if err := b.Stop(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !(result.Code == 400 && !a.snapshot().Codex && !b.snapshot().Codex && !bytes.Contains(data, []byte("kobashi"))) {
		t.Fatalf("HTTP=%d enabled=%v nextStart=%v managedProvider=%v imageMCP=%v", result.Code, a.snapshot().Codex, b.snapshot().Codex, bytes.Contains(data, []byte("model_providers.kobashi")), bytes.Contains(data, []byte("mcp_servers.kobashi_image")))
	}
}

func TestReliabilityStartupWorkBuddy(t *testing.T) {
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) { return nil, errors.New("fixture offline") })
	a.state.WorkBuddy = true
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}
	a.initialize()
	status := decodedServiceResponse(t, controlCall(a, "/api/status", nil))
	_, err := os.Stat(a.workbuddyConfigPath())
	if !(status["ready"] == true && status["workbuddyEnabled"] == false && nested(status, "providers", "workbuddy", "phase") == "failed" && errors.Is(err, os.ErrNotExist)) {
		t.Fatalf("ready=%v enabled=%v globalError=%v configAbsent=%t", status["ready"], status["workbuddyEnabled"], str(status["error"]) != "", errors.Is(err, os.ErrNotExist))
	}
	r := controlCall(a, "/api/toggle-grok", object{})
	status = decodedServiceResponse(t, controlCall(a, "/api/status", nil))
	if !(r.Code == 200 && nested(status, "providers", "workbuddy", "phase") == "failed") {
		t.Fatalf("unrelatedToggle=%d enabled=%v globalError=%v", r.Code, status["workbuddyEnabled"], str(status["error"]) != "")
	}
}

func TestReliabilityClaudeDiscovery(t *testing.T) {
	var paths []string
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/models" {
			return nil, errors.New("offline")
		}
		return response(200, object{"type": "message", "role": "assistant", "content": []any{object{"type": "text", "text": "ok"}}}), nil
	})
	model := serviceTestModel("claude-sonnet-4.6", "Anthropic", "/v1/messages")
	prepareServiceApp(a, []object{model})
	a.rawAt = time.Now().Add(-2 * time.Minute)
	w := callClaude(a, "/v1/messages", object{"model": buildClaudeRoutes([]object{model})[0].ID, "messages": []any{object{"role": "user", "content": "example"}}, "max_tokens": 15}, "")
	if !(len(paths) == 1 && w.Code == 503) {
		t.Fatalf("paths=%v final=%d", paths, w.Code)
	}
}

func TestReliabilityColdStartLock(t *testing.T) {
	// Deliberately hold the *probe* after the catalog has already arrived.
	slow, release, claudePost := make(chan struct{}), make(chan struct{}), make(chan struct{})
	model := serviceTestModel("claude-sonnet-4.6", "Anthropic", "/v1/messages")
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/models":
			return response(200, object{"data": []object{model, compatibleModel("gpt-test")}}), nil
		case "/v1/responses":
			close(slow)
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-release:
				return successfulProbe(), nil
			}
		case "/v1/messages":
			close(claudePost)
			return response(200, object{"type": "message", "role": "assistant", "content": []any{object{"type": "text", "text": "ok"}}}), nil
		default:
			return nil, errors.New("unplanned call")
		}
	})
	a.state.Claude = true
	toggle := make(chan int, 1)
	go func() { toggle <- controlCall(a, "/api/toggle-codex", object{}).Code }()
	select {
	case <-slow:
	case <-time.After(time.Second):
		t.Fatal("probe missing")
	}
	result := make(chan int, 1)
	go func() {
		result <- callClaude(a, "/v1/messages", object{"model": buildClaudeRoutes([]object{model})[0].ID, "messages": []any{object{"role": "user", "content": "hi"}}, "max_tokens": 8}, "").Code
	}()
	select {
	case <-claudePost:
		t.Log("Claude started before probe finished")
	case <-time.After(200 * time.Millisecond):
		t.Error("Claude did not dispatch during 200ms probe gate")
	}
	close(release)
	if x, y := <-toggle, <-result; x != 200 || y != 200 {
		t.Fatal(x, y)
	}
}
func TestReliabilityAGLifecycle(t *testing.T) {
	a := antigravityTestApp(t, nil)
	if err := a.injectAntigravity(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := antigravityReadConfig(a.antigravityConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	disable := controlCall(a, "/api/toggle-antigravity", object{})
	if err = writeJSON(a.path("antigravity-wire.json"), object{"wireProtocol": "openai"}); err != nil {
		t.Fatal(err)
	}
	enable := controlCall(a, "/api/toggle-antigravity", object{})
	home, data := a.options.Home, a.antigravityElectronData()
	app := filepath.Join(home, "Applications", "Antigravity.app")
	exe := filepath.Join(app, "Contents", "MacOS", "Antigravity")
	launcher := &desktopLauncher{Platform: "darwin", Home: home, AntigravityHome: a.antigravityProfileHome(), AntigravityData: data,
		pending: map[string]*launchOperation{},
		Wait:    func(context.Context) error { return nil },
		Exists:  func(p string) bool { return p == exe || p == filepath.Join(app, "Contents", "Info.plist") },
		Start:   func(context.Context, string, []string, []string) error { return nil },
		Run: func(_ context.Context, file string, _ []string, _ []string) (string, error) {
			if strings.Contains(file, "plutil") {
				return "{\"CFBundleExecutable\":\"Antigravity\"}", nil
			}
			if file == "/bin/ps" {
				return exe + " --user-data-dir=" + data + "\n", nil
			}
			return "", errors.New("unexpected desktop operation")
		},
	}
	appLaunchers.Store(a, launcher)
	defer appLaunchers.Delete(a)
	opened := controlCall(a, "/api/antigravity/open", object{})
	after, _, err := antigravityReadConfig(a.antigravityConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if !(opened.Code == 200 && strings.Contains(opened.Body.String(), "restartRequired") && enable.Code == 200) {
		t.Fatalf("disable=%d %v -> %v enable=%s open=%s", disable.Code, nested(cfg, "gateway", "wireProtocol"), nested(after, "gateway", "wireProtocol"), enable.Body, opened.Body)
	}
}
func TestReliabilityCatalogDenialInterrupted(t *testing.T) {
	var count int
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		count++
		return &http.Response{StatusCode: 403, Body: io.NopCloser(brokenStreamReader{}), Header: http.Header{}}, nil
	})
	_, err := a.discoverStrict(t.Context(), false)
	if !(count == 1 && err != nil) {
		t.Fatalf("403 with interrupted body: requests=%d error=%v", count, err)
	}
}
func TestReliabilityBrokenSessionPersistence(t *testing.T) {
	a := reliabilityApp(t, nil)
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	if err := os.MkdirAll(a.path("session.json"), 0700); err != nil {
		t.Fatal(err)
	}
	result := controlCall(a, "/api/toggle-codex", object{})
	data, err := os.ReadFile(filepath.Join(a.options.CodexHome, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !(result.Code == 400 && !a.snapshot().Codex && !bytes.Contains(data, []byte("model_providers.kobashi"))) {
		t.Fatalf("save failure: HTTP=%d enabled=%v applied=%t", result.Code, a.snapshot().Codex, bytes.Contains(data, []byte("model_providers.kobashi")))
	}
}
func TestReliabilityMixedDisconnect(t *testing.T) {
	a := reliabilityApp(t, nil)
	a.state.Codex, a.state.Claude, a.state.WorkBuddy = true, true, true
	setVerifiedModels(a, []object{compatibleModel("gpt-test")})
	if err := a.injectCodex(); err != nil {
		t.Fatal(err)
	}
	if err := a.injectClaudeSettings(); err != nil {
		t.Fatal(err)
	}
	entry := workbuddyTestEntry("gpt-test", a.workbuddyGatewayURL(), "local-fixture")
	if err := a.updateWorkBuddyConfig(t.Context(), []object{entry}); err != nil {
		t.Fatal(err)
	}
	path := a.workbuddyConfigPath()
	doc := readWorkBuddyTestValue(t, path)
	var rows []any
	if obj(doc) != nil {
		rows = arr(obj(doc)["models"])
	} else {
		rows = arr(doc)
	}
	obj(rows[0])["name"] = "externally-edited"
	if err := writeJSON(path, doc); err != nil {
		t.Fatal(err)
	}
	rr := controlCall(a, "/api/disconnect", object{})
	codex, _ := os.ReadFile(filepath.Join(a.options.CodexHome, "config.toml"))
	claude, _ := os.ReadFile(filepath.Join(a.options.Home, ".claude", "settings.json"))
	wb, _ := os.ReadFile(path)
	state := a.snapshot()
	if !(rr.Code == 200 && state.Token == "" && !state.Codex && !state.Claude && !state.WorkBuddy && !bytes.Contains(codex, []byte("model_providers.kobashi")) && !bytes.Contains(claude, []byte("ANTHROPIC_BASE_URL")) && bytes.Contains(wb, []byte("externally-edited")) && strings.Contains(rr.Body.String(), "pending_restore")) {
		t.Fatalf("disconnect=%d loggedIn=%t enabled=%t/%t/%t codexApplied=%t claudeApplied=%t workbuddyEdit=%t", rr.Code, state.Token != "", state.Codex, state.Claude, state.WorkBuddy, bytes.Contains(codex, []byte("model_providers.kobashi")), bytes.Contains(claude, []byte("ANTHROPIC_BASE_URL")), bytes.Contains(wb, []byte("externally-edited")))
	}
	if err := writeJSON(path, []any{entry}); err != nil {
		t.Fatal(err)
	}
	if retry := controlCall(a, "/api/toggle-workbuddy", object{}); retry.Code != 200 || strings.Contains(retry.Body.String(), "pending_restore") {
		t.Fatal(retry.Code, retry.Body)
	}
}
func TestReliabilityCodexUnmatchedModel(t *testing.T) {
	model := compatibleModel("gpt-6.3-example")
	model["kobashi_verified"] = object{"native": nil}
	obj(nested(model, "capabilities", "supports"))["vision"] = false
	template := fallbackModel("gpt-6.2-example", "previous", 1)
	template["base_instructions"] = "PREVIOUS_TEMPLATE_MARKER"
	for _, templates := range [][]object{{template}, nil} {
		first := obj(arr(buildCatalog(templates, []object{model})["models"])[0])
		if !(first["slug"] == "gpt-6.3-example" && !strings.Contains(str(first["base_instructions"]), "PREVIOUS_TEMPLATE_MARKER") && !contains(stringsOf(first["input_modalities"]), "image") && first["supports_image_detail_original"] == false) {
			t.Fatalf("templates=%d slug=%s inheritsPrevious=%t input=%v originalDetail=%v", len(templates), str(first["slug"]), strings.Contains(str(first["base_instructions"]), "PREVIOUS_TEMPLATE_MARKER"), first["input_modalities"], first["supports_image_detail_original"])
		}
	}
}
func TestReliabilityImageMCPModel(t *testing.T) {
	target := ""
	a := imageApp(t, func(r *http.Request) (*http.Response, error) {
		body, err := readObject(r.Body, 1<<20)
		if err != nil {
			return nil, err
		}
		target = str(body["model"])
		return response(200, object{"data": []any{object{"b64_json": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/w8AAgMBApjyZScAAAAASUVORK5CYII="}}}), nil
	})
	a.rawModels = []object{imageModel("gpt-image-future")}
	c := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		a.codex(w, r)
		return w.Result(), nil
	})}
	tool, err := imagemcp.New(imagemcp.Options{Home: t.TempDir(), Client: c})
	if err != nil {
		t.Fatal(err)
	}
	actual := tool.Call(t.Context(), object{"prompt": "test"})
	if !(actual["isError"] == false && target == "gpt-image-future" && nested(actual, "structuredContent", "model") == target) {
		t.Fatalf("err=%v target=%v report=%v", actual["isError"], target, nested(actual, "structuredContent", "model"))
	}
}
func TestReliabilityUnchangedWorkBuddy(t *testing.T) {
	a := reliabilityApp(t, nil)
	path := a.workbuddyConfigPath()
	entries := []object{workbuddyTestEntry("gpt-test", a.workbuddyGatewayURL(), "test-key")}
	if err := a.updateWorkBuddyConfig(t.Context(), entries); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.updateWorkBuddyConfig(t.Context(), entries); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	next, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !(bytes.Equal(old, next) && os.SameFile(before, after)) {
		t.Fatalf("identicalBytes=%t sameFile=%t", bytes.Equal(old, next), os.SameFile(before, after))
	}
}
func TestReliabilityDisconnectAndDevice(t *testing.T) {
	a := reliabilityApp(t, func(*http.Request) (*http.Response, error) {
		return response(200, object{"error": "access_denied"}), nil
	})
	if next := decodedServiceResponse(t, controlCall(a, "/api/disconnect", object{}))["next"]; next != "token" {
		t.Fatal(next)
	}
	if poll := decodedServiceResponse(t, controlCall(a, "/api/poll", object{"device_code": "test"})); poll["reason"] != "access_denied" || poll["pending"] == true {
		t.Fatal(poll)
	}
}
func TestReliabilityWaitingForCatalog(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return response(200, object{"data": []any{compatibleModel("gpt-test")}}), nil
	})
	first := make(chan error, 1)
	go func() { _, err := a.discoverStrict(t.Context(), false); first <- err }()
	<-entered
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	second := make(chan error, 1)
	go func() { _, err := a.discoverStrict(ctx, false); second <- err }()
	<-ctx.Done()
	select {
	case err := <-second:
		if !(errors.Is(err, context.DeadlineExceeded)) {
			t.Fatalf("returned early=%v", err)
		}
		close(release)
	case <-time.After(120 * time.Millisecond):
		close(release)
		t.Errorf("still waiting after deadline+120ms, second after release=%v", <-second)
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}
func TestReliabilitySameSnapshotWorkBuddy(t *testing.T) {
	route := workbuddyNeonRoute()
	ordinary := object{"model": route.ID, "input": "ordinary question", "reasoning": object{"effort": "none"}}
	wire, _, err := prepareWorkBuddyRequest(jsonBytes(ordinary), ordinary, route)
	if err != nil {
		t.Fatal(err)
	}
	body, err := decodeObject(wire)
	if err != nil {
		t.Fatal(err)
	}
	if !(nested(body, "reasoning", "effort") == "low") {
		t.Fatalf("ordinary none maps to %v", nested(body, "reasoning", "effort"))
	}
}

func TestStartupDoesNotClaimManualToggle(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			once.Do(func() { close(entered) })
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-release:
			}
			return response(200, object{"data": []object{serviceTestModel("claude-sonnet-4.6", "Anthropic", "/v1/messages"), compatibleModel("gpt-test")}}), nil
		}
		return successfulProbe(), nil
	})
	block := make(chan struct{})
	a.options.NativeCatalog = func(ctx context.Context, _ string) ([]object, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-block:
			return nil, nil
		}
	}
	a.state.Claude = true
	if err := a.saveSession(); err != nil {
		t.Fatal(err)
	}
	startup := make(chan struct{})
	go func() { a.initialize(); close(startup) }()
	<-entered
	done := make(chan int, 1)
	go func() { done <- controlCall(a, "/api/toggle-codex", object{}).Code }()
	var rev uint64
	for i := 0; i < 100; i++ {
		a.mu.RLock()
		if a.preparing["codex"] != nil {
			rev = a.providerLocked("codex").Revision
		}
		a.mu.RUnlock()
		if rev != 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	select {
	case <-startup:
	case <-time.After(3 * time.Second):
		close(block)
		t.Fatal("startup waited on a user-initiated toggle")
	}
	close(block)
	code := <-done
	raw, err := os.ReadFile(a.path("session.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved session
	if err = json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if code != 200 || !a.snapshot().Codex || !saved.Codex || rev == 0 {
		t.Fatalf("manual HTTP=%d memory=%v persisted=%v", code, a.snapshot().Codex, saved.Codex)
	}
}
func TestModelRoundFirstWaiterCanCancel(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	a := reliabilityApp(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-release:
		}
		return response(200, object{"data": []any{}}), nil
	})
	a.models.setAccount("test")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.models.ensureSession(ctx) }()
	<-entered
	cancel()
	select {
	case err := <-done:
		close(release)
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(100 * time.Millisecond):
		close(release)
		t.Error("owner blocked after cancellation, result", <-done)
	}
}
