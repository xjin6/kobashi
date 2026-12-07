package bridge

// Enterprise Gateway model fields and the @effort/display-name convention are
// adapted from CC Switch (MIT), live/project/agy.rs. See THIRD_PARTY_NOTICES.md.

import (
	"errors"
	"regexp"
	"sort"
	"strings"
)

var antigravityModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type antigravityModel struct {
	ID, Name, Effort, Endpoint string
	Model                      object
	Context, Input, Output     int
}

func antigravityModels(raw []object) []antigravityModel {
	out := []antigravityModel{}
	seen := map[string]bool{}
	for _, m := range raw {
		id := str(m["id"])
		if seen[id] || !antigravityModelID.MatchString(id) || !strings.HasPrefix(strings.ToLower(id), "gemini-") {
			continue
		}
		if vendor := strings.ToLower(str(m["vendor"])); vendor != "google" {
			continue
		}
		if nested(m, "capabilities", "type") != "chat" || nested(m, "capabilities", "supports", "streaming") != true || nested(m, "capabilities", "supports", "tool_calls") != true {
			continue
		}
		if picker, ok := m["model_picker_enabled"]; ok && picker != true {
			continue
		}
		if policy := str(nested(m, "policy", "state")); policy != "" && policy != "enabled" {
			continue
		}
		if internalModel.MatchString(id + " " + str(m["name"]) + " " + str(m["description"])) {
			continue
		}
		endpoint := ""
		for _, p := range stringsOf(m["supported_endpoints"]) {
			if p == "/chat/completions" || p == "/v1/chat/completions" {
				endpoint = p
				break
			}
		}
		if endpoint == "" {
			continue
		}
		context := copilotTokenLimit(m, false, "max_context_window_tokens", "max_prompt_tokens")
		input := copilotTokenLimit(m, false, "max_prompt_tokens", "max_context_window_tokens")
		output := copilotTokenLimit(m, false, "max_output_tokens")
		// agy requires a usable input budget (context >= 2 * output). Never
		// invent a window for a newly discovered model with missing limits.
		if context <= 0 || input <= 0 || output <= 0 {
			continue
		}
		output = min(output, context/2)
		if output <= 0 {
			continue
		}
		name := str(m["name"])
		if name == "" {
			name = id
		}
		base := antigravityModel{ID: id, Name: name, Endpoint: endpoint, Model: m, Context: context, Input: input, Output: output}
		levels := stringsOf(advertisedEfforts(m))
		added := false
		for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
			if !contains(levels, level) {
				continue
			}
			variant := base
			variant.ID = id + "@" + level
			variant.Effort = level
			variant.Name = name + " (" + map[string]string{"low": "Low", "medium": "Medium", "high": "High", "xhigh": "XHigh", "max": "Max"}[level] + ")"
			out = append(out, variant)
			added = true
		}
		if !added {
			out = append(out, base)
		}
		seen[id] = true
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Model["id"] == out[j].Model["id"] {
			return false
		}
		return claudeNaturalDescending(str(out[i].Model["id"]), str(out[j].Model["id"]))
	})
	return out
}

func antigravityConfigModels(models []antigravityModel, protocol string) (object, error) {
	if len(models) == 0 {
		return nil, errors.New("no_antigravity_models")
	}
	list := []any{}
	defaultID := models[0].ID
	first := models[0].Model["id"]
	for _, m := range models {
		entry := object{"modelId": m.ID, "displayName": m.Name, "maxTokens": m.Context, "maxOutputTokens": m.Output}
		if protocol == "genai" && nested(m.Model, "capabilities", "supports", "vision") == true {
			entry["supportsImages"] = true
		}
		if m.Effort != "" {
			entry["supportsThinking"] = true
		}
		if m.Model["id"] == first && m.Effort == "medium" {
			defaultID = m.ID
		}
		list = append(list, entry)
	}
	return object{"defaultModelId": defaultID, "list": list}, nil
}

func antigravityPublicModel(m antigravityModel) object {
	return object{"name": "models/" + m.ID, "displayName": m.Name, "inputTokenLimit": m.Input, "outputTokenLimit": m.Output, "thinking": m.Effort != "", "supportedGenerationMethods": []string{"generateContent", "streamGenerateContent", "countTokens"}}
}

func resolveAntigravityModel(models []antigravityModel, id string) *antigravityModel {
	for i := range models {
		if models[i].ID == id {
			return &models[i]
		}
	}
	// Retain the exact base ID for an existing conversation; aliases remain
	// an explicit effort selection, never an arbitrary cross-model fallback.
	for _, m := range models {
		if str(m.Model["id"]) == id {
			m.ID = id
			m.Name = str(m.Model["name"])
			m.Effort = ""
			return &m
		}
	}
	return nil
}
