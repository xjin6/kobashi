package bridge

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestAntigravityPDFGateway(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("requires a supported native PDF renderer")
	}
	raw, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(raw)
	pdf := object{"inlineData": object{"mimeType": "application/pdf", "displayName": "report.pdf", "data": data}}
	file := object{"type": "file", "file": object{"filename": "report.pdf", "file_data": "data:application/pdf;base64," + data}}
	for _, protocol := range []string{"genai", "openai"} {
		for _, source := range []string{"user", "tool"} {
			t.Run(protocol+"/"+source, func(t *testing.T) {
				calls := 0
				a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
					calls++
					body, err := readObject(r.Body, 16<<20)
					if err != nil {
						return nil, err
					}
					turns := arr(body["messages"])
					initiator := "user"
					if source == "tool" {
						initiator = "agent"
						if len(turns) != 4 || obj(turns[1])["tool_call_id"] != "b" || obj(turns[2])["tool_call_id"] != "a" || !strings.Contains(string(jsonBytes(turns[3])), "call b") {
							return nil, fmt.Errorf("parallel tool outputs or media association lost")
						}
						if !strings.Contains(string(jsonBytes(turns[0])), "c2ln") {
							return nil, fmt.Errorf("tool thought signature lost")
						}
					}
					if r.Header.Get("X-Initiator") != initiator || r.Header.Get("Copilot-Vision-Request") != "true" || body["model"] != "gemini-4-neon" || body["reasoning_effort"] != "high" {
						return nil, fmt.Errorf("wrong initiator, model or vision negotiation")
					}
					media := arr(obj(turns[len(turns)-1])["content"])
					if !strings.Contains(string(jsonBytes(media)), "report.pdf") {
						return nil, fmt.Errorf("lost attachment name")
					}
					var pages []string
					for _, part := range media {
						if obj(part)["type"] != "image_url" {
							continue
						}
						url := str(nested(part, "image_url", "url"))
						prefix, encoded, ok := strings.Cut(url, ",")
						b, err := base64.StdEncoding.DecodeString(encoded)
						if !strings.HasPrefix(prefix, "data:image/") || !ok || err != nil {
							return nil, fmt.Errorf("page is not inline image data")
						}
						config, _, err := image.DecodeConfig(bytes.NewReader(b))
						if err != nil || config.Width == 0 || config.Height == 0 {
							return nil, fmt.Errorf("page is not a decodable image")
						}
						pages = append(pages, url)
					}
					if len(pages) != 2 || pages[0] == pages[1] {
						return nil, fmt.Errorf("expected two distinct pages, got %d", len(pages))
					}
					return response(200, object{"choices": []any{object{"message": object{"role": "assistant", "content": "Received both pages"}, "finish_reason": "stop"}}}), nil
				})
				path := "/v1beta/models/gemini-4-neon@high:generateContent"
				body := object{"contents": []any{object{"role": "user", "parts": []any{pdf}}}}
				if protocol == "openai" {
					path, body = "/v1/chat/completions", object{"model": "gemini-4-neon@high", "messages": []any{object{"role": "user", "content": []any{file}}}}
				}
				if source == "tool" {
					if protocol == "genai" {
						body["contents"] = []any{
							object{"role": "model", "parts": []any{object{"functionCall": object{"name": "read_file", "id": "a"}, "thoughtSignature": "c2ln"}, object{"functionCall": object{"name": "read_file", "id": "b"}}}},
							object{"role": "user", "parts": []any{object{"functionResponse": object{"id": "b", "name": "read_file", "response": object{"output": "Showing binary file of type application/pdf"}, "parts": []any{pdf}}}}},
							object{"role": "user", "parts": []any{object{"functionResponse": object{"id": "a", "name": "read_file", "response": object{"output": "text result"}}}}},
						}
					} else {
						body["messages"] = []any{
							object{"role": "assistant", "tool_calls": []any{object{"id": "a", "function": object{"name": "read_file", "arguments": "{}"}, "extra_content": object{"google": object{"thought_signature": "c2ln"}}}, object{"id": "b", "function": object{"name": "read_file", "arguments": "{}"}}}},
							object{"role": "tool", "tool_call_id": "b", "content": []any{file}},
							object{"role": "tool", "tool_call_id": "a", "content": "text result"},
						}
					}
				}
				result := antigravityCall(t, a, "POST", path, body)
				if result.Code != 200 || calls != 1 || !strings.Contains(result.Body.String(), "Received both pages") {
					t.Fatal(result.Code, result.Body.String(), calls)
				}
			})
		}
	}
}

func TestGenAIRequestsDoNotSilentlyLoseModalityOrSafetySettings(t *testing.T) {
	route := antigravityModels([]object{antigravityTestModel()})[0]
	body := object{"contents": []any{object{"parts": []any{object{"text": "example"}}}}, "generationConfig": object{"responseModalities": []any{"IMAGE"}}}
	if _, err := antigravityChatRequest(t.Context(), body, route, false); err == nil {
		t.Fatal("image output silently replaced with text")
	}
	body["generationConfig"] = object{"responseModalities": []any{"TEXT"}, "presencePenalty": 0.5}
	body["safetySettings"] = []any{object{"category": "fixture", "threshold": "fixture"}}
	if _, err := antigravityChatRequest(t.Context(), body, route, false); err == nil {
		t.Fatal("unsupported safety setting silently dropped")
	}
	delete(body, "safetySettings")
	payload, err := antigravityChatRequest(t.Context(), body, route, false)
	if err != nil || payload["presence_penalty"] != 0.5 {
		t.Fatal(err, payload)
	}
}

func TestAntigravityPDFReferenceAndMissingToolBytes(t *testing.T) {
	a := antigravityTestApp(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("unreadable document reached upstream")
		return nil, nil
	})
	for _, ref := range []string{"file:///private/fixture.pdf", "https://example.test/fixture.pdf", "files/provider-owned"} {
		w := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon:generateContent", object{
			"contents": []any{object{"parts": []any{object{"fileData": object{"mimeType": "application/pdf", "fileUri": ref}}}}},
		})
		if w.Code != 400 || !strings.Contains(w.Body.String(), "inline") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	googleFile := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon:generateContent", object{
		"contents": []any{object{"parts": []any{object{"fileData": object{"mimeType": "image/png", "fileUri": "https://generativelanguage.googleapis.com/v1beta/files/fixture"}}}}},
	})
	if googleFile.Code != 400 || !strings.Contains(googleFile.Body.String(), "inline") {
		t.Fatal(googleFile.Code, googleFile.Body.String())
	}
	w := antigravityCall(t, a, "POST", "/v1/chat/completions", object{"model": "gemini-4-neon", "messages": []any{
		object{"role": "assistant", "tool_calls": []any{object{"id": "read", "function": object{"name": "read_file"}}}},
		object{"role": "tool", "tool_call_id": "read", "content": `{"output":"Showing binary file of type application/pdf"}`},
	}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "genai") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestAntigravityCombinedPageAndImageLimit(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("requires a supported native PDF renderer")
	}
	raw, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(raw)
	a := antigravityTestApp(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("document and image exceeded the model limit")
		return nil, nil
	})
	obj(nested(a.rawModels[0], "capabilities", "limits", "vision"))["max_prompt_images"] = 2
	genai := object{"contents": []any{object{"parts": []any{
		object{"inlineData": object{"mimeType": "image/png", "data": "aW1hZ2U="}},
		object{"inlineData": object{"mimeType": "application/pdf", "data": data}},
	}}}}
	chat := object{"model": "gemini-4-neon", "messages": []any{object{"role": "user", "content": []any{
		object{"type": "file", "file": object{"filename": "fixture.pdf", "file_data": data}},
		object{"type": "image_url", "image_url": object{"url": "data:image/png;base64,aW1hZ2U="}},
	}}}}
	for path, body := range map[string]object{"/v1beta/models/gemini-4-neon:generateContent": genai, "/v1/chat/completions": chat} {
		w := antigravityCall(t, a, "POST", path, body)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "image") {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
}
