package bridge

import (
	"maps"
	"slices"
	"strings"
)

// Gemini CLI 0.73.0's convertToFunctionResponse emits fileData, and on
// models without a known multimodal functionResponse contract also inlineData,
// immediately after the owning functionResponse. Normalize this real client
// grouping before applying the same parallel-call ordering as nested media.
// Ordinary user text/media and the original GenAI request remain intact.
func geminiToolResultParts(parts []any) []any {
	var normalized []any
	for i := 0; i < len(parts); i++ {
		part := obj(parts[i])
		call := obj(part["functionResponse"])
		end := i + 1
		if call != nil {
			for end < len(parts) {
				media := obj(parts[end])
				if len(media) != 1 || (obj(media["inlineData"]) == nil && obj(media["fileData"]) == nil) {
					break
				}
				end++
			}
		}
		if end == i+1 {
			if normalized != nil {
				normalized = append(normalized, parts[i])
			}
			continue
		}
		if normalized == nil {
			normalized = append(make([]any, 0, len(parts)), parts[:i]...)
		}
		group := maps.Clone(call)
		group["parts"] = append(slices.Clone(arr(call["parts"])), parts[i+1:end]...)
		out := maps.Clone(part)
		out["functionResponse"] = group
		normalized = append(normalized, out)
		i = end - 1
	}
	if normalized == nil {
		return parts
	}
	return normalized
}

// 0.73.0's built-in google_web_search uses its own fixed utility model
// and puts the user's actual selected model in the agent string. This is
// client-shape detection only. The gateway still authenticates the local key
// and checks both the selected model and the real search helper in the catalog.
func geminiCLISearchSessionModel(userAgent, requested, method string) string {
	if requested != "gemini-3-flash-preview" || method != "generateContent" {
		return ""
	}
	agent, _, _ := strings.Cut(userAgent, " ")
	model, ok := strings.CutPrefix(agent, "GeminiCLI-tui/"+geminiCLIReviewedVersion+"/")
	if !ok || !strings.HasPrefix(model, "gemini-") {
		return ""
	}
	return model
}

func geminiCLISearchQuery(body object) (string, bool) {
	if len(body) != 4 {
		return "", false
	}
	system := arr(nested(body, "systemInstruction", "parts"))
	if len(system) != 1 || str(obj(system[0])["text"]) == "" ||
		string(jsonBytes(body["generationConfig"])) != `{"temperature":0,"topP":1}` {
		return "", false
	}
	tools, contents := arr(body["tools"]), arr(body["contents"])
	if len(tools) != 1 || len(obj(tools[0])) != 1 || len(contents) != 1 || obj(contents[0])["role"] != "user" {
		return "", false
	}
	search := obj(obj(tools[0])["googleSearch"])
	parts := arr(obj(contents[0])["parts"])
	if search == nil || len(search) != 0 || len(parts) != 1 || len(obj(parts[0])) != 1 {
		return "", false
	}
	query := strings.TrimSpace(str(obj(parts[0])["text"]))
	// Like agy's hosted search, only the query is public search input. The
	// CLI adds its full workspace/system prompt, which must stay out of it.
	return query, query != ""
}
