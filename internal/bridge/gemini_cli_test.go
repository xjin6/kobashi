package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGeminiCLIParallelSiblingMediaStayWithToolCalls(t *testing.T) {
	media := object{"inlineData": object{"mimeType": "image/png", "data": "YWJj"}}
	parts := func(id string) []any {
		return []any{object{"functionResponse": object{"name": "read_file", "id": id, "response": object{"output": "Binary content provided (1 item(s))."}}}, media}
	}
	body := object{"contents": []any{
		object{"role": "model", "parts": []any{
			object{"functionCall": object{"id": "A", "name": "read_file", "args": object{"file_path": "one"}}},
			object{"functionCall": object{"id": "B", "name": "read_file", "args": object{"file_path": "two"}}},
		}},
		object{"role": "user", "parts": parts("B")},
		object{"role": "user", "parts": parts("A")},
	}}
	original := jsonBytes(body)
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		payload, err := readObject(r.Body, 1<<20)
		if err != nil {
			return nil, err
		}
		messages := arr(payload["messages"])
		if len(messages) != 4 || obj(messages[1])["tool_call_id"] != "B" || obj(messages[2])["tool_call_id"] != "A" {
			return nil, fmt.Errorf("misordered parallel tool results")
		}
		content := arr(obj(messages[3])["content"])
		if len(content) != 4 || !strings.Contains(str(obj(content[0])["text"]), "call B") || !strings.Contains(str(obj(content[2])["text"]), "call A") ||
			r.Header.Get("X-Initiator") != "agent" || r.Header.Get("Copilot-Vision-Request") != "true" {
			return nil, fmt.Errorf("unassociated or misclassified Gemini CLI media")
		}
		return response(200, object{"choices": []any{object{"message": object{"role": "assistant", "content": "ok"}, "finish_reason": "stop"}}}), nil
	})
	w := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon:generateContent", body)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	first := obj(arr(body["contents"])[1])
	if len(geminiToolResultParts(arr(first["parts"]))) != 1 || !bytes.Equal(jsonBytes(body), original) {
		t.Fatal("normalizing tool media modified the original client request")
	}
	turnWithText := object{"contents": []any{object{"role": "user", "parts": append(parts("A"), object{"text": "I have a new question"})}}}
	if antigravityToolTurn(turnWithText, false) {
		t.Fatal("a new user instruction was classified as a tool continuation")
	}
}

// Set KOBASHI_GEMINI_CLI_BIN to the official standalone Google Gemini CLI
// (or a launcher for its pinned npm bundle) to exercise read_file and
// google_web_search. All settings, search results and PDF bytes are fixtures.
func TestGeminiCLINativePDFAndSearchContract(t *testing.T) {
	binary := os.Getenv("KOBASHI_GEMINI_CLI_BIN")
	if binary == "" {
		t.Skip("set KOBASHI_GEMINI_CLI_BIN to run the isolated official Gemini CLI contract test")
	}
	const marker = "KOBASHI_GEMINI_CLI_READ_OK https://go.dev/dl/"
	var calls, counts, searches atomic.Int32
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		body, err := readObject(r.Body, 16<<20)
		if err != nil {
			return nil, err
		}
		if r.URL.Host != "api.githubcopilot.com" || r.Header.Get("X-Goog-Api-Key") != "" || r.Header.Get("Authorization") != "Bearer synthetic-copilot" {
			return nil, fmt.Errorf("unexpected upstream host or credential")
		}
		if r.URL.Path == "/responses" {
			payload := string(jsonBytes(body))
			if body["model"] != "gpt-5.6-sol" || nested(body, "tool_choice", "type") != "web_search" ||
				!strings.Contains(payload, "Go stable") || strings.Contains(payload, "non-interactive CLI agent") || strings.Contains(payload, "fixture.pdf") {
				return nil, fmt.Errorf("search did not isolate the query and eligible helper")
			}
			searches.Add(1)
			return response(200, antigravitySearchFixture()), nil
		}
		if r.URL.Path != "/chat/completions" || body["model"] != "gemini-4-neon" {
			return nil, fmt.Errorf("unexpected model, endpoint or authentication")
		}
		toolCall := object{"index": 0, "id": "cli-call", "type": "function", "function": object{"name": "read_file", "arguments": `{"file_path":"fixture.pdf"}`}, "extra_content": object{"google": object{"thought_signature": "c2ln"}}}
		delta := object{"role": "assistant", "content": marker}
		finish := "stop"
		switch calls.Add(1) {
		case 1:
			var hasRead bool
			for _, tool := range arr(body["tools"]) {
				hasRead = hasRead || nested(tool, "function", "name") == "read_file"
			}
			if !hasRead {
				return nil, fmt.Errorf("missing Gemini CLI read_file declaration")
			}
			delta = object{"role": "assistant", "tool_calls": []any{toolCall}}
			finish = "tool_calls"
		case 2:
			wire := string(jsonBytes(body["messages"]))
			if strings.Count(wire, "data:image/") != 2 || !strings.Contains(wire, "c2ln") || !strings.Contains(wire, "Binary content provided") || r.Header.Get("X-Initiator") != "agent" || r.Header.Get("Copilot-Vision-Request") != "true" {
				return nil, fmt.Errorf("real Gemini CLI PDF or tool metadata missing from upstream request")
			}
			toolCall["id"] = "cli-search"
			toolCall["function"] = object{"name": "google_web_search", "arguments": `{"query":"Go stable"}`}
			delta, finish = object{"role": "assistant", "tool_calls": []any{toolCall}}, "tool_calls"
		case 3:
			if !strings.Contains(string(jsonBytes(body["messages"])), "https://go.dev/dl/") || searches.Load() != 1 {
				return nil, fmt.Errorf("Gemini CLI did not receive cited search results")
			}
		default:
			return nil, fmt.Errorf("unexpected extra CLI inference")
		}
		frame := func(part object, reason any) string {
			return "data: " + string(jsonBytes(object{"id": "cli-fixture", "choices": []any{object{"index": 0, "delta": part, "finish_reason": reason}}})) + "\n\n"
		}
		stream := frame(delta, nil) + frame(object{}, finish) + "data: [DONE]\n\n"
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})
	a.rawModels = append(a.rawModels, antigravitySearchHelperModel())
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-Api-Key") != key {
			http.Error(w, "wrong local gateway key", 401)
			return
		}
		if strings.HasSuffix(r.URL.Path, ":countTokens") {
			counts.Add(1)
		}
		a.antigravityGateway(w, r)
	}))
	defer server.Close()
	home := a.options.Home
	if err := writeJSON(filepath.Join(home, ".gemini", "settings.json"), object{"security": object{"auth": object{"selectedType": "gemini-api-key"}}}); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(home, "workspace")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "fixture.pdf"), pdf, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-m", "gemini-4-neon", "-p", "Read the local fixture.pdf and use google_web_search for Go stable.", "--output-format", "json")
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "GEMINI_CLI_HOME=" + home, "GEMINI_API_KEY=" + key, "GOOGLE_GEMINI_BASE_URL=" + server.URL, "CI=true", "GEMINI_CLI_TRUST_WORKSPACE=true", "NO_COLOR=1", "PATH=" + os.Getenv("PATH"), "TMPDIR=" + home, "TEMP=" + home, "TMP=" + home}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"), "APPDATA="+home, "LOCALAPPDATA="+home)
	}
	result, err := cmd.Output()
	if err != nil {
		t.Fatalf("Gemini CLI: %v (upstream calls %d)", err, calls.Load())
	}
	snapshot, err := decodeObject(result)
	if err != nil || snapshot["response"] != marker || number(nested(snapshot, "stats", "tools", "byName", "read_file", "success")) != 1 ||
		number(nested(snapshot, "stats", "tools", "byName", "google_web_search", "success")) != 1 || counts.Load() == 0 || calls.Load() != 3 || searches.Load() != 1 {
		t.Fatalf("Gemini CLI did not complete PDF/search (chat requests %d, searches %d, counts %d, parse %v)", calls.Load(), searches.Load(), counts.Load(), err)
	}
}

func TestGeminiCLISearchRequiresReviewedUtilityAndBothCatalogPermissions(t *testing.T) {
	const agent = "GeminiCLI-tui/0.73.0/gemini-4-neon (darwin; arm64; terminal)"
	body := object{
		"systemInstruction": object{"parts": []any{object{"text": "Private workspace context"}}},
		"contents":          []any{object{"role": "user", "parts": []any{object{"text": "Go stable"}}}},
		"tools":             []any{object{"googleSearch": object{}}},
		"generationConfig":  object{"temperature": 0, "topP": 1},
	}
	for _, tc := range []struct {
		name, ua         string
		selected, search bool
		patch            func(object)
		code             int
	}{
		{"authorized", agent, true, true, nil, 200},
		{"wrong-client", "generic HTTP", true, true, nil, 404},
		{"previous-client", strings.Replace(agent, "0.73.0", "0.72.9", 1), true, true, nil, 404},
		{"next-client", strings.Replace(agent, "0.73.0", "0.73.1", 1), true, true, nil, 404},
		{"model-not-entitled", "GeminiCLI-tui/0.73.0/gemini-unknown (darwin; arm64; terminal)", true, true, nil, 404},
		{"no-selected-model", agent, false, true, nil, 404},
		{"no-search-helper", agent, true, false, nil, 400},
		{"ordinary-prompt", agent, true, true, func(b object) { delete(b, "tools") }, 404},
		{"mixed-tools", agent, true, true, func(b object) { b["tools"] = append(arr(b["tools"]), object{"functionDeclarations": []any{}}) }, 404},
		{"custom-request", agent, true, true, func(b object) { b["toolConfig"] = object{} }, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, calls := antigravitySearchApp(t)
			if !tc.selected {
				a.rawModels = []object{antigravitySearchHelperModel()}
			}
			if !tc.search {
				a.rawModels = []object{antigravityTestModel()}
			}
			b := clone(body)
			if tc.patch != nil {
				tc.patch(b)
			}
			key, err := a.localGatewayKey("antigravity-gateway.key", true)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/v1beta/models/gemini-3-flash-preview:generateContent", bytes.NewReader(jsonBytes(b)))
			r.Header.Set("X-Goog-Api-Key", key)
			r.Header.Set("User-Agent", tc.ua)
			w := httptest.NewRecorder()
			a.antigravityGateway(w, r)
			if w.Code != tc.code || (*calls > 0) != (tc.code == 200) {
				t.Fatalf("HTTP %d, helpers %d: %s", w.Code, *calls, w.Body.String())
			}
		})
	}
}

// Standard GenAI turns remain shape-based. Only the dedicated hosted search
// exception is version-pinned. These are protocol fixtures, not acceptance of
// adjacent client binaries.
func TestGeminiCLIVersionedGenAIShapes(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("PDF fixture requires a supported decoder")
	}
	doc, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"0.72.9", geminiCLIReviewedVersion, "0.73.1"} {
		t.Run(version, func(t *testing.T) {
			calls := 0
			a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
				calls++
				body, e := readObject(r.Body, 16<<20)
				if e != nil {
					return nil, e
				}
				turns := arr(body["messages"])
				if r.URL.Path != "/chat/completions" || body["model"] != "gemini-4-neon" {
					return nil, fmt.Errorf("ordinary turn was rerouted")
				}
				if calls == 1 {
					if len(turns) != 1 || !strings.Contains(string(jsonBytes(turns)), "sample question") {
						return nil, fmt.Errorf("plain turn changed")
					}
				} else {
					if len(turns) != 4 || obj(turns[1])["tool_call_id"] != "pdf" || obj(turns[2])["tool_call_id"] != "photo" {
						return nil, fmt.Errorf("parallel tools reordered")
					}
					wire := string(jsonBytes(turns[3]))
					if strings.Count(wire, "data:image/") != 3 || !strings.Contains(wire, "call pdf") || !strings.Contains(wire, "call photo") {
						return nil, fmt.Errorf("file ownership or page count lost")
					}
				}
				return response(200, object{"choices": []any{object{"message": object{"role": "assistant", "content": "received"}, "finish_reason": "stop"}}}), nil
			})
			key, e := a.localGatewayKey("antigravity-gateway.key", true)
			if e != nil {
				t.Fatal(e)
			}
			send := func(turns ...any) {
				r := httptest.NewRequest("POST", "/v1beta/models/gemini-4-neon:generateContent", bytes.NewReader(jsonBytes(object{"contents": turns})))
				r.Header.Set("X-Goog-Api-Key", key)
				r.Header.Set("User-Agent", "GeminiCLI-tui/"+version+"/gemini-4-neon (darwin; arm64; terminal)")
				w := httptest.NewRecorder()
				a.antigravityGateway(w, r)
				if w.Code != 200 || !strings.Contains(w.Body.String(), "received") {
					t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
				}
			}
			send(object{"role": "user", "parts": []any{object{"text": "sample question"}}})
			file := func(id, mime, data string) object {
				return object{"role": "user", "parts": []any{object{"functionResponse": object{"name": "read_file", "id": id, "response": object{"output": "Binary content provided (1 item(s))."}}}, object{"inlineData": object{"mimeType": mime, "data": data}}}}
			}
			send(object{"role": "model", "parts": []any{object{"functionCall": object{"name": "read_file", "id": "photo"}}, object{"functionCall": object{"name": "read_file", "id": "pdf"}}}}, file("pdf", "application/pdf", base64.StdEncoding.EncodeToString(doc)), file("photo", "image/png", "YWJj"))
			if calls != 2 {
				t.Fatal("unexpected request count", calls)
			}
		})
	}
}
