package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func antigravitySearchHelperModel() object {
	return object{
		"id":                   "gpt-5.6-sol",
		"name":                 "GPT-5.6 Sol",
		"vendor":               "OpenAI",
		"model_picker_enabled": true,
		"supported_endpoints":  []any{"/responses"},
		"capabilities": object{
			"type":     "chat",
			"supports": object{"streaming": true, "tool_calls": true, "reasoning_effort": []any{"low", "medium", "high"}},
			"limits":   object{"max_context_window_tokens": 200000, "max_prompt_tokens": 180000, "max_output_tokens": 32000},
		},
	}
}

func antigravitySearchFixture() object {
	return object{
		"id":     "resp_search",
		"status": "completed",
		"output": []any{
			object{
				"type":   "web_search_call",
				"id":     "search_call",
				"status": "completed",
				"action": object{
					"type":  "search",
					"query": "current Go stable release",
					"sources": []any{
						object{"url": "https://go.dev/dl/", "title": "Go Downloads", "snippet": "Official stable releases and downloads."},
					},
				},
			},
			object{
				"type": "message",
				"content": []any{
					object{
						"type": "output_text",
						"text": "The current stable release is listed on the official downloads page.",
						"annotations": []any{
							object{"type": "url_citation", "url": "https://go.dev/dl/", "title": "Go Downloads"},
						},
					},
				},
			},
		},
		"usage": object{"input_tokens": 12, "output_tokens": 8},
	}
}

func antigravitySearchApp(t *testing.T) (*App, *int) {
	t.Helper()
	calls := 0
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.githubcopilot.com" || r.URL.Path != "/responses" {
			return nil, fmt.Errorf("unexpected search upstream: %s", r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-copilot" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Goog-Api-Key") != "" {
			t.Fatal("client or Google credentials reached Copilot Web Search")
		}
		body, err := readObject(r.Body, 4<<20)
		if err != nil {
			return nil, err
		}
		if body["model"] != "gpt-5.6-sol" || nested(arr(body["tools"])[0], "type") != "web_search" || nested(body, "tool_choice", "type") != "web_search" {
			t.Fatal("Antigravity search did not use the eligible Copilot Responses route", body)
		}
		if input := str(nested(arr(body["input"])[0], "content")); !strings.Contains(input, "Go stable") {
			t.Fatal("search query did not reach the hosted search route")
		}
		return response(200, antigravitySearchFixture()), nil
	})
	a.rawModels = append(a.rawModels, antigravitySearchHelperModel())
	return a, &calls
}

func TestAntigravityHostedSearchBothWireProtocols(t *testing.T) {
	for _, protocol := range []string{"openai", "genai", "genai-v1"} {
		t.Run(protocol, func(t *testing.T) {
			a, calls := antigravitySearchApp(t)
			var path string
			var body object
			if protocol == "openai" {
				path = "/v1/chat/completions"
				body = object{
					"model": "gemini-4-neon@medium",
					"messages": []any{
						object{"role": "system", "content": []any{object{"type": "text", "text": antigravitySearchInstruction}}},
						object{"role": "user", "content": "current Go stable release"},
					},
					"stream_options": object{"include_usage": true},
				}
			} else {
				path = "/v1beta/models/gemini-4-neon@medium:generateContent"
				if protocol == "genai-v1" {
					path = "/v1/models/gemini-4-neon@medium:generateContent"
				}
				body = object{
					"systemInstruction": object{"role": "user", "parts": []any{object{"text": antigravitySearchInstruction}}},
					"contents":          []any{object{"role": "user", "parts": []any{object{"text": "current Go stable release"}}}},
					"tools":             []any{object{"googleSearch": object{"enhancedContent": object{"imageSearch": object{"maxResultCount": 5}}}}},
					"generationConfig":  object{"candidateCount": 1},
				}
			}
			w := antigravityCall(t, a, "POST", path, body)
			if w.Code != 200 || *calls != 1 {
				t.Fatalf("hosted search failed: HTTP %d calls=%d %s", w.Code, *calls, w.Body.String())
			}
			var got object
			decoder := json.NewDecoder(strings.NewReader(w.Body.String()))
			decoder.UseNumber()
			if decoder.Decode(&got) != nil {
				t.Fatal("invalid search response", w.Body.String())
			}
			var text string
			if protocol == "openai" {
				text = str(nested(arr(got["choices"])[0], "message", "content"))
				if nested(arr(got["choices"])[0], "finish_reason") != "stop" {
					t.Fatal("native Chat search did not complete", got)
				}
			} else {
				candidate := obj(arr(got["candidates"])[0])
				text = str(arr(nested(candidate, "content", "parts"))[0].(map[string]any)["text"])
				if candidate["finishReason"] != "STOP" || nested(candidate, "groundingMetadata", "groundingChunks") == nil {
					t.Fatal("GenAI search response lost completion or grounding metadata", got)
				}
			}
			if !strings.Contains(text, "https://go.dev/dl/") || !strings.Contains(text, "official downloads page") {
				t.Fatal("search summary lost its verified source", text)
			}
		})
	}
}

func TestAntigravitySearchRecognitionIsNarrow(t *testing.T) {
	route := antigravityModels([]object{antigravityTestModel()})[0]
	raw := []object{antigravityTestModel(), antigravitySearchHelperModel()}
	ordinary := object{"model": route.ID, "messages": []any{object{"role": "system", "content": "summarize"}, object{"role": "user", "content": "query"}}}
	if plan, err := planAntigravitySearch(ordinary, route, raw, true, ""); err != nil || plan != nil {
		t.Fatal("ordinary non-stream Chat request was mistaken for search", plan, err)
	}
	invalid := object{
		"systemInstruction": object{"parts": []any{object{"text": antigravitySearchInstruction}}},
		"contents":          []any{object{"role": "user", "parts": []any{object{"text": ""}}}},
		"tools":             []any{object{"googleSearch": object{}}},
	}
	if _, err := planAntigravitySearch(invalid, route, raw, false, "generateContent"); err == nil {
		t.Fatal("empty hosted search query was accepted")
	}
	for name, request := range map[string]object{
		"chat stream type": {
			"model":  route.ID,
			"stream": "false",
			"messages": []any{
				object{"role": "system", "content": antigravitySearchInstruction},
				object{"role": "user", "content": "query"},
			},
		},
		"chat tools type": {
			"model": route.ID,
			"tools": object{},
			"messages": []any{
				object{"role": "system", "content": antigravitySearchInstruction},
				object{"role": "user", "content": "query"},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := planAntigravitySearch(request, route, raw, true, ""); err == nil {
				t.Fatal("malformed Chat search utility request was accepted")
			}
		})
	}
	for name, request := range map[string]object{
		"null google search": {
			"systemInstruction": object{"parts": []any{object{"text": antigravitySearchInstruction}}},
			"contents":          []any{object{"role": "user", "parts": []any{object{"text": "query"}}}},
			"tools":             []any{object{"googleSearch": nil}},
		},
		"multiple candidates": {
			"systemInstruction": object{"parts": []any{object{"text": antigravitySearchInstruction}}},
			"contents":          []any{object{"role": "user", "parts": []any{object{"text": "query"}}}},
			"tools":             []any{object{"googleSearch": object{}}},
			"generationConfig":  object{"candidateCount": 2},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := planAntigravitySearch(request, route, raw, false, "generateContent"); err == nil {
				t.Fatal("malformed GenAI search utility request was accepted")
			}
		})
	}
}

func TestAntigravitySearchResultFallsBackToVerifiedResults(t *testing.T) {
	route := antigravityModels([]object{antigravityTestModel()})[0]
	plan := &antigravitySearchPlan{Query: "fixture query", Native: true}
	answer := object{
		"id": "response",
		"content": []any{object{
			"type": "web_search_tool_result",
			"content": []any{
				object{"type": "web_search_result", "url": "https://example.com/docs?utm_source=test", "title": "Verified [docs](https://evil.test) https://fake.test", "encrypted_content": "A snippet with [another fake](https://evil.test)."},
				object{"type": "web_search_result", "url": "javascript:alert(1)", "title": "Unsafe", "encrypted_content": "must not appear"},
			},
		}},
		"usage": object{"input_tokens": 2, "output_tokens": 3},
	}
	got, err := antigravitySearchResult(answer, plan, route)
	if err != nil {
		t.Fatal(err)
	}
	text := str(nested(arr(got["choices"])[0], "message", "content"))
	if !strings.Contains(text, "Verified docs") || strings.Contains(text, "A snippet") ||
		!strings.Contains(text, "https://example.com/docs") || strings.Contains(text, "evil.test") ||
		strings.Contains(text, "fake.test") || strings.Contains(text, "javascript:") || strings.Contains(text, "must not appear") {
		t.Fatal("result-only search fallback lost verification boundaries", text)
	}
}

func TestAntigravityHostedSearchAuthRetry(t *testing.T) {
	var calls atomic.Int32
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.github.com" && r.URL.Path == "/copilot_internal/v2/token" {
			return response(200, object{"token": "search-refreshed", "expires_at": time.Now().Add(time.Hour).Unix()}), nil
		}
		if r.URL.Path != "/responses" {
			return nil, fmt.Errorf("unexpected search auth route: %s", r.URL.String())
		}
		if calls.Add(1) == 1 {
			return response(401, object{"error": object{"message": "expired"}}), nil
		}
		if r.Header.Get("Authorization") != "Bearer search-refreshed" {
			t.Fatal("hosted search did not retry with its refreshed Copilot credential")
		}
		return response(200, antigravitySearchFixture()), nil
	})
	a.rawModels = append(a.rawModels, antigravitySearchHelperModel())
	body := object{
		"systemInstruction": object{"parts": []any{object{"text": antigravitySearchInstruction}}},
		"contents":          []any{object{"role": "user", "parts": []any{object{"text": "current Go stable release"}}}},
		"tools":             []any{object{"googleSearch": object{}}},
	}
	w := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon@medium:generateContent", body)
	if w.Code != 200 || calls.Load() != 2 || !strings.Contains(w.Body.String(), "https://go.dev/dl/") {
		t.Fatal("hosted search auth retry failed", w.Code, calls.Load(), w.Body.String())
	}
}

func TestAntigravitySearchActionSourcesWithoutAnnotations(t *testing.T) {
	for _, native := range []bool{true, false} {
		route := antigravityModels([]object{antigravityTestModel()})[0]
		plan, err := planAntigravitySearchQuery("current Go stable release", route, []object{antigravityTestModel(), antigravitySearchHelperModel()}, native)
		if err != nil {
			t.Fatal(err)
		}
		fixture := antigravitySearchFixture()
		items := arr(fixture["output"])
		delete(obj(arr(obj(items[1])["content"])[0]), "annotations")
		action := obj(obj(items[0])["action"])
		action["sources"] = append(arr(action["sources"]), object{"url": "https://go.dev/dl/?utm_source=duplicate"})
		answer, err := runClaudeSearch(plan.Search, object{}, func(claudeRoute, object) (object, error) { return fixture, nil })
		if err != nil {
			t.Fatal(err)
		}
		got, err := antigravitySearchResult(answer, plan, route)
		if err != nil {
			t.Fatal(err)
		}
		if native {
			text := str(nested(arr(got["choices"])[0], "message", "content"))
			if !strings.Contains(text, "official downloads page") || strings.Count(text, "https://go.dev/dl/") != 1 {
				t.Fatalf("missing or duplicate source: %q", text)
			}
		} else {
			chunks := arr(nested(arr(got["candidates"])[0], "groundingMetadata", "groundingChunks"))
			if len(chunks) != 1 || nested(chunks[0], "web", "uri") != "https://go.dev/dl/" {
				t.Fatal(chunks)
			}
		}
		if _, err := antigravitySearchResult(object{"content": []any{object{"type": "text", "text": "unverified summary"}}}, plan, route); err == nil {
			t.Fatal("accepted summary without verified sources")
		}
	}
}
