package bridge

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xjin6/kobashi/assets"
)

// Opt-in real-client contract test. The CLI uses a fresh home/config/workspace,
// generated local key and a fake Copilot transport. No account credentials,
// installed client configuration, live bridge ports or paid inference are used.
func TestAntigravityNativeGatewayContract(t *testing.T) {
	binary := os.Getenv("KOBASHI_ANTIGRAVITY_BIN")
	if binary == "" {
		t.Skip("set KOBASHI_ANTIGRAVITY_BIN to an official agy executable for the isolated native check")
	}
	for _, protocol := range []string{"openai", "genai"} {
		t.Run(protocol, func(t *testing.T) { checkAntigravityCLI(t, binary, protocol) })
	}
}

func checkAntigravityCLI(t *testing.T, binary, protocol string) {
	var calls atomic.Int32
	var phase, phaseCalls atomic.Int32
	var expectedEffort atomic.Value
	expectedEffort.Store("high")
	var textFixture, imageFixture, pdfFixture string
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.githubcopilot.com" || r.URL.Path != "/chat/completions" {
			return nil, fmt.Errorf("unexpected native-test upstream: %s", r.URL.Host+r.URL.Path)
		}
		body, err := readObject(r.Body, 16<<20)
		if err != nil {
			return nil, err
		}
		if body["model"] != "gemini-4-neon" || body["reasoning_effort"] != expectedEffort.Load() {
			return nil, fmt.Errorf("unexpected model/effort: %v / %v", body["model"], body["reasoning_effort"])
		}
		calls.Add(1)
		message := object{"content": "KOBASHI_ANTIGRAVITY_OK"}
		finish := "stop"
		if phase.Load() == 0 {
			names := []string{}
			for _, tool := range arr(body["tools"]) {
				names = append(names, str(nested(tool, "function", "name")))
			}
			if !contains(names, "search_web") || !contains(names, "read_file") {
				return nil, fmt.Errorf("native search/file tools missing: %v", names)
			}
			t.Log("Native search_web and read_file declarations survived protocol conversion")
		} else if phaseCalls.Add(1) == 1 {
			path := textFixture
			if phase.Load() == 2 {
				path = imageFixture
			} else if phase.Load() == 3 {
				path = pdfFixture
			}
			message = object{"tool_calls": []any{object{"index": 0, "id": "call-native-read", "type": "function", "function": object{"name": "read_file", "arguments": string(jsonBytes(object{"Path": path}))}, "extra_content": object{"google": object{"thought_signature": "c3ludGhldGlj"}}}}}
			finish = "tool_calls"
		} else {
			wire := string(jsonBytes(body["messages"]))
			// GenAI clients may omit the provider's id when sending history back;
			// the result must still reference the same call in the new request.
			callID, resultID := "", ""
			for _, turn := range arr(body["messages"]) {
				if obj(turn)["role"] == "assistant" {
					for _, call := range arr(obj(turn)["tool_calls"]) {
						if nested(call, "function", "name") == "read_file" {
							callID = str(obj(call)["id"])
						}
					}
				}
				if obj(turn)["role"] == "tool" {
					resultID = str(obj(turn)["tool_call_id"])
				}
			}
			if callID == "" || resultID != callID || (protocol == "openai" && callID != "call-native-read") || (protocol == "genai" && !strings.Contains(wire, "c3ludGhldGlj")) {
				t.Errorf("file result did not match its call: call=%q result=%q signature=%t", callID, resultID, strings.Contains(wire, "c3ludGhldGlj"))
				return response(400, object{"error": object{"message": "invalid fixture tool history"}}), nil
			}
			if phase.Load() == 1 && !strings.Contains(wire, "KOBASHI_TOOL_FIXTURE") {
				return nil, fmt.Errorf("native file result missing")
			}
			if phase.Load() == 2 && (!strings.Contains(wire, "data:image/png;base64,") || r.Header.Get("Copilot-Vision-Request") != "true") {
				return nil, fmt.Errorf("native tool image did not reach Copilot")
			}
			if phase.Load() == 3 && (strings.Count(wire, "data:image/") != 2 || !strings.Contains(wire, "Showing binary file of type application/pdf") || r.Header.Get("Copilot-Vision-Request") != "true" || r.Header.Get("X-Initiator") != "agent") {
				return nil, fmt.Errorf("native PDF result did not reach Copilot as two vision pages in the tool's turn")
			}
		}
		message["role"] = "assistant"
		if body["stream"] != true {
			return response(200, object{"id": "native-fixture", "object": "chat.completion", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "message": message, "finish_reason": finish}}}), nil
		}
		chunk := func(delta object, reason any) string {
			return "data: " + string(jsonBytes(object{"id": "native-fixture", "object": "chat.completion.chunk", "model": "gemini-4-neon", "choices": []any{object{"index": 0, "delta": delta, "finish_reason": reason}}})) + "\n\n"
		}
		stream := chunk(message, nil) + chunk(object{}, finish) + "data: [DONE]\n\n"
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})
	server := httptest.NewServer(http.HandlerFunc(a.antigravityGateway))
	defer server.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	a.options.Ports.Antigravity, _ = strconv.Atoi(port)
	if err := writeJSON(a.path("antigravity-wire.json"), object{"wireProtocol": protocol}); err != nil {
		t.Fatal(err)
	}
	if err := a.injectAntigravity(a.ctx); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(a.options.Home, "workspace")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	textFixture = filepath.Join(work, "fixture.txt")
	imageFixture = filepath.Join(work, "fixture.png")
	pdfFixture = filepath.Join(work, "fixture.pdf")
	if err := os.WriteFile(textFixture, []byte("KOBASHI_TOOL_FIXTURE"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imageFixture, assets.Antigravity, 0600); err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdfFixture, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	permissions := []string{}
	for _, file := range []string{textFixture, imageFixture, pdfFixture} {
		permissions = append(permissions, "read_file("+file+")", "read_file("+filepath.ToSlash(file)+")")
	}
	if err := writeJSON(filepath.Join(a.options.Home, ".gemini", "antigravity-cli", "settings.json"), object{"permissions": object{"allow": permissions}}); err != nil {
		t.Fatal(err)
	}
	env := os.Environ()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
		env = replaceEnv(env, key, a.options.Home)
	}
	for _, key := range []string{"AGY_LLM_GATEWAY_URL", "AGY_LLM_GATEWAY_API_KEY", "AGY_LLM_GATEWAY_WIRE_PROTOCOL", "AGY_LLM_GATEWAY_MODELS", "AGY_LLM_GATEWAY_HEADERS", "AGY_LLM_GATEWAY_CA_CERT", "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "ANTIGRAVITY_API_KEY"} {
		filtered := []string{}
		for _, entry := range env {
			if !strings.HasPrefix(strings.ToUpper(entry), key+"=") {
				filtered = append(filtered, entry)
			}
		}
		env = filtered
	}
	if runtime.GOOS == "windows" {
		env = replaceEnv(env, "PATH", "")
		env = replaceEnv(env, "NoDefaultCurrentDirectoryInExePath", "1")
	}
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, binary, append([]string{"--gemini_dir=" + filepath.Join(a.antigravityProfileHome(), ".gemini")}, args...)...)
		command.Env = env
		command.Dir = work
		hideCommand(command)
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("native agy %v: %v\n%s", args, err, string(out))
		}
		return string(out)
	}
	models := run("models")
	if !strings.Contains(models, "Neon") {
		t.Fatal("native model list did not read the injected catalog", models)
	}
	t.Log("Native agy models accepted the generated gateway catalog")
	out := run("--model=gemini-4-neon@high", "--disable-slash-commands", "--print-timeout=45s", "--output-format=json", "--print=Say hello briefly. Do not call tools.")
	if !strings.Contains(out, "KOBASHI_ANTIGRAVITY_OK") || calls.Load() == 0 {
		t.Fatal("native client did not receive the upstream assistant response", out, calls.Load())
	}
	t.Logf("Native agy completed through the isolated bridge (%d mock Copilot requests)", calls.Load())
	for _, effort := range []string{"low", "medium", "xhigh"} {
		expectedEffort.Store(effort)
		out = run("--model=gemini-4-neon@"+effort, "--disable-slash-commands", "--print-timeout=45s", "--output-format=json", "--print=Say hello briefly. Do not call tools.")
		if !strings.Contains(out, "KOBASHI_ANTIGRAVITY_OK") {
			t.Fatalf("native effort %s failed: %s", effort, out)
		}
	}
	expectedEffort.Store("high")
	t.Log("Native low/medium/high/xhigh model aliases all reached their matching Copilot effort")
	for _, scenario := range []struct {
		id         int32
		name, path string
	}{{1, "text tool", textFixture}, {2, "image tool", imageFixture}, {3, "PDF tool", pdfFixture}} {
		if scenario.id >= 2 && protocol == "openai" {
			continue
		} // The client omits tool-result binaries in OpenAI mode.
		phase.Store(scenario.id)
		phaseCalls.Store(0)
		out = run("--model=gemini-4-neon@high", "--disable-slash-commands", "--print-timeout=45s", "--output-format=json", "--print=Read "+scenario.path+" and report the marker. Only read that file.")
		if !strings.Contains(out, "KOBASHI_ANTIGRAVITY_OK") || phaseCalls.Load() != 2 {
			t.Fatalf("native %s failed: calls=%d, output=%s", scenario.name, phaseCalls.Load(), out)
		}
		t.Logf("Native %s round-trip passed (%s)", scenario.name, protocol)
	}
}
