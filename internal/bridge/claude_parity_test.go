package bridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func serviceRouteObject(route claudeRoute) object {
	v := object{"id": route.ID, "name": route.Name, "model": route.Model, "format": route.Format, "path": route.Path, "supports1m": route.Supports1M}
	if route.BehavesAs != "" {
		v["behavesAs"] = route.BehavesAs
		v["maxEffort"] = route.MaxEffort
	}
	return v
}
func serviceRawModels(input object) []object {
	raw := []object{}
	for _, v := range arr(input["raw"]) {
		raw = append(raw, obj(v))
	}
	return raw
}

// JSON object key order within a bridge-owned base64 signature has no meaning.
// Compare the decoded replay payload to ensure Node -> Go history remains valid.
func canonicalServiceValue(value any) any {
	data, _ := json.Marshal(value)
	var out any
	_ = json.Unmarshal(data, &out)
	var visit func(any) any
	visit = func(v any) any {
		switch value := v.(type) {
		case string:
			for _, prefix := range []string{responsesReasoningPrefix, chatSignaturePrefix} {
				if strings.HasPrefix(value, prefix) {
					if data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(value, prefix)); err == nil {
						var decoded any
						if json.Unmarshal(data, &decoded) == nil {
							return object{"signature_kind": prefix, "payload": visit(decoded)}
						}
					}
				}
			}
			return value
		case map[string]any:
			for k, v := range value {
				value[k] = visit(v)
			}
			return value
		case []any:
			for i, v := range value {
				value[i] = visit(v)
			}
			return value
		default:
			return value
		}
	}
	return visit(out)
}
func serviceStreamEvents(text string) []any {
	out := []any{}
	_ = readSSE(strings.NewReader(text), func(e sseEvent) error {
		v, _ := e.data()
		if v != nil {
			out = append(out, v)
		}
		return nil
	})
	return out
}
func TestServiceBehaviorMatchesV243JavaScript(t *testing.T) {
	data, err := os.ReadFile("testdata/service-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []object
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(str(fixture["kind"])+"/"+str(fixture["name"]), func(t *testing.T) {
			input := obj(fixture["input"])
			var got any
			var err error
			switch fixture["kind"] {
			case "routes":
				routes := []any{}
				for _, r := range buildClaudeRoutes(serviceRawModels(input)) {
					routes = append(routes, serviceRouteObject(r))
				}
				got = routes
			case "resolve":
				route := resolveClaudeRoute(buildClaudeRoutes(serviceRawModels(input)), str(input["requested"]))
				if route != nil {
					got = serviceRouteObject(*route)
				}
			case "list":
				listing := listClaudeRouteModels(buildClaudeRoutes(serviceRawModels(input)), input["desktop"] == true)
				// The retained v2.4.3 oracle predates CCD's HTTP discovery fields.
				// Compare its fields verbatim. The current schema has a separate test.
				if input["desktop"] == true {
					for _, row := range arr(listing["data"]) {
						delete(obj(row), "supports_1m")
						delete(obj(row), "max_input_tokens")
					}
				}
				got = listing
			case "request":
				got, err = translateClaudeRequest(t.Context(), str(input["format"]), obj(input["body"]), obj(input["model"]))
				// v2.4.3 replaced every Chat PDF with an omission notice. The
				// oracle's one-byte dummy PDF must now fail before forwarding.
				if fixture["name"] == "document-chat" {
					if err == nil {
						t.Fatalf("malformed PDF was accepted: %v", got)
					}
					return
				}
			case "response":
				got, err = translateClaudeResponse(str(input["format"]), obj(input["body"]), str(input["model"]), str(input["upstream"]))
			case "stream":
				var output bytes.Buffer
				_ = translateClaudeStream(str(input["format"]), &tinyServiceReader{data: []byte(str(input["text"]))}, &output, str(input["model"]), str(input["upstream"]), int(number(input["estimate"])))
				got = serviceStreamEvents(output.String())
				fixture["output"] = serviceStreamEvents(str(fixture["output"]))
			case "search":
				plan := obj(input["plan"])
				got, err = claudeSearchBlocks(obj(input["body"]), &claudeSearchPlan{Tool: obj(input["tool"]), Query: str(plan["query"]), ResultsOnly: plan["resultsOnly"] == true})
			case "grok":
				got = listGrokModels(serviceRawModels(input))
			case "profile":
				var providers []grokProvider
				providers, err = grokDesktopProviders(obj(input["catalog"]))
				v := []any{}
				for _, p := range providers {
					v = append(v, object{"id": p.ID, "name": p.Name, "backend": p.Backend, "models": p.Models})
				}
				got = v
			default:
				t.Fatalf("unknown fixture kind %v", fixture["kind"])
			}
			if expected := str(fixture["error"]); expected != "" {
				if err == nil {
					t.Fatalf("expected error %s, got %s", expected, jsonBytes(got))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := canonicalServiceValue(fixture["output"])
			got = canonicalServiceValue(got)
			if !reflect.DeepEqual(got, want) {
				a, _ := json.MarshalIndent(got, "", "  ")
				b, _ := json.MarshalIndent(want, "", "  ")
				t.Fatalf("Go:\n%s\nJavaScript:\n%s", a, b)
			}
		})
	}
}

type tinyServiceReader struct{ data []byte }

func (r *tinyServiceReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data[:min(3, len(r.data))])
	r.data = r.data[n:]
	return n, nil
}
