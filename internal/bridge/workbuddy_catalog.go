package bridge

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

const workbuddyOwnerField = "KOBASHI_WORKBUDDY_OWNER"
const workbuddyOwnerValue = "v1"
const workbuddyUpstreamField = "KOBASHI_WORKBUDDY_MODEL"

type workbuddyModel struct {
	ID, ClientID, Name, Format, Endpoint string
	Model                                object
	Input, Output                        int
	Efforts                              []string
}

func workbuddyResponsesEndpoint(model object) string {
	for _, path := range stringsOf(model["supported_endpoints"]) {
		clean := strings.TrimRight(strings.SplitN(path, "?", 2)[0], "/")
		if clean == "/responses" || clean == "/v1/responses" {
			return clean
		}
	}
	return ""
}

func workbuddyChatEndpoint(model object) string {
	for _, path := range stringsOf(model["supported_endpoints"]) {
		clean := strings.TrimRight(strings.SplitN(path, "?", 2)[0], "/")
		if clean == "/chat/completions" || clean == "/v1/chat/completions" {
			return clean
		}
	}
	return ""
}

func workbuddyTransport(model object) (string, string) {
	if endpoint := workbuddyResponsesEndpoint(model); endpoint != "" {
		return "responses", endpoint
	}
	id, vendor := strings.ToLower(str(model["id"])), strings.ToLower(str(model["vendor"]))
	if (strings.HasPrefix(id, "gemini-") || vendor == "google") && strings.HasPrefix(id, "gemini-") {
		if endpoint := workbuddyChatEndpoint(model); endpoint != "" {
			return "chat", endpoint
		}
	}
	return "", ""
}

// WorkBuddy AI 5.12.3 speaks the Responses wire natively for custom models.
// Only publish account-visible Copilot models that declare the complete
// streaming/tool contract; the official WorkBuddy harness remains the caller.
func workbuddyModels(raw []object) []workbuddyModel {
	out := []workbuddyModel{}
	seen := map[string]bool{}
	for _, model := range raw {
		id := strings.TrimSpace(str(model["id"]))
		if id == "" || seen[id] || fastBaseID(id) != "" || !antigravityModelID.MatchString(id) {
			continue
		}
		if nested(model, "capabilities", "type") != "chat" ||
			nested(model, "capabilities", "supports", "streaming") != true ||
			nested(model, "capabilities", "supports", "tool_calls") != true {
			continue
		}
		if picker, ok := model["model_picker_enabled"]; ok && picker != true {
			continue
		}
		if policy := strings.ToLower(str(nested(model, "policy", "state"))); policy != "" && policy != "enabled" {
			continue
		}
		if internalModel.MatchString(id + " " + str(model["name"]) + " " + str(model["description"])) {
			continue
		}
		format, endpoint := workbuddyTransport(model)
		if endpoint == "" {
			continue
		}
		input := copilotTokenLimit(model, false, "max_prompt_tokens", "max_context_window_tokens")
		output := copilotTokenLimit(model, false, "max_output_tokens")
		if input <= 0 || output <= 0 {
			continue
		}
		name := strings.TrimSpace(str(model["name"]))
		if name == "" {
			name = id
		}
		efforts := []string{}
		for _, allowed := range protocolValues["reasoning.effort"] {
			for _, advertised := range stringsOf(advertisedEfforts(model)) {
				if strings.EqualFold(allowed, advertised) && !contains(efforts, allowed) {
					efforts = append(efforts, allowed)
				}
			}
		}
		out = append(out, workbuddyModel{ID: id, Name: name, Format: format, Endpoint: endpoint, Model: model, Input: input, Output: output, Efforts: efforts})
		seen[id] = true
	}
	sort.SliceStable(out, func(i, j int) bool { return modelLess(out[i].ID, out[j].ID) })
	_, _ = assignWorkBuddyClientIDs(out, nil)
	return out
}

func workbuddyDisplayAlias(name, upstream string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(name), ":", " –")), " ")
	if name == "" {
		name = upstream
	}
	runes := []rune(name)
	if len(runes) > 80 {
		name = strings.TrimSpace(string(runes[:80]))
	}
	return name + " · Kobashi"
}

func workbuddyAliasFallback(base, upstream string, used map[string]bool) string {
	hash := digest(upstream)
	for length := 6; length <= 16; length += 2 {
		candidate := fmt.Sprintf("%s (%s)", base, hash[:length])
		if !used[candidate] {
			return candidate
		}
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s (%s-%d)", base, hash[:16], suffix)
		if !used[candidate] {
			return candidate
		}
	}
}

// Persisted routes keep a clean WorkBuddy-facing ID stable even if a future
// Copilot catalog changes only the display name. The map is client ID ->
// upstream model ID. Every other model receives a deterministic friendly ID.
func assignWorkBuddyClientIDs(models []workbuddyModel, persisted map[string]string) ([]workbuddyModel, error) {
	used := map[string]bool{}
	byUpstream := map[string]string{}
	for client, upstream := range persisted {
		client, upstream = strings.TrimSpace(client), strings.TrimSpace(upstream)
		if client == "" || upstream == "" || strings.Contains(client, ":") {
			return nil, errors.New("invalid WorkBuddy model route journal")
		}
		if previous := byUpstream[upstream]; previous != "" && previous != client {
			return nil, fmt.Errorf("WorkBuddy model %q has multiple client aliases", upstream)
		}
		if used[client] {
			return nil, fmt.Errorf("duplicate WorkBuddy client alias %q", client)
		}
		used[client], byUpstream[upstream] = true, client
	}
	for i := range models {
		models[i].ClientID = byUpstream[models[i].ID]
	}
	for i := range models {
		if models[i].ClientID != "" {
			continue
		}
		client := workbuddyDisplayAlias(models[i].Name, models[i].ID)
		if used[client] {
			client = workbuddyAliasFallback(client, models[i].ID, used)
		}
		models[i].ClientID = client
		used[client] = true
	}
	return models, nil
}

func workbuddyRouteClientID(model workbuddyModel) string {
	if model.ClientID != "" {
		return model.ClientID
	}
	return model.ID
}

func workbuddyDefaultEffort(values []string) string {
	for _, preferred := range []string{"high", "medium", "low", "xhigh", "max", "minimal", "none"} {
		if contains(values, preferred) {
			return preferred
		}
	}
	return ""
}

func workbuddyModelDefaultEffort(model workbuddyModel) string {
	if strings.HasPrefix(strings.ToLower(model.ID), "gemini-") && contains(model.Efforts, "medium") {
		return "medium"
	}
	return workbuddyDefaultEffort(model.Efforts)
}

func workbuddyVendor(model workbuddyModel) string {
	id := strings.ToLower(model.ID)
	switch {
	case strings.HasPrefix(id, "mai-"):
		return "Microsoft"
	case strings.HasPrefix(id, "gemini-"):
		return "Google"
	case strings.HasPrefix(id, "grok-"):
		return "xAI"
	case strings.HasPrefix(id, "gpt-") || strings.HasPrefix(id, "o1-") || strings.HasPrefix(id, "o3-"):
		return "OpenAI"
	}
	if vendor := strings.TrimSpace(str(model.Model["vendor"])); vendor != "" {
		return vendor
	}
	return "Kobashi"
}

func workbuddyConfigEntries(models []workbuddyModel, gateway, key string) ([]object, error) {
	if len(models) == 0 {
		return nil, errors.New("no_workbuddy_models")
	}
	out := make([]object, 0, len(models))
	for _, model := range models {
		clientID := workbuddyRouteClientID(model)
		entry := object{
			"id":                   clientID,
			"name":                 clientID,
			"vendor":               workbuddyVendor(model),
			"url":                  gateway,
			"apiKey":               key,
			"api":                  "openai-responses",
			"supportsToolCall":     true,
			"supportsImages":       nested(model.Model, "capabilities", "supports", "vision") == true,
			"supportsReasoning":    len(model.Efforts) > 0,
			"onlyReasoning":        len(model.Efforts) > 0 && !contains(model.Efforts, "none"),
			"maxInputTokens":       model.Input,
			"maxOutputTokens":      model.Output,
			"relatedModels":        object{"lite": clientID, "reasoning": clientID},
			workbuddyOwnerField:    workbuddyOwnerValue,
			workbuddyUpstreamField: model.ID,
		}
		if strings.HasPrefix(strings.ToLower(model.ID), "mai-") {
			entry["iconUrl"] = "https://cdn.jsdelivr.net/npm/@lobehub/icons-static-png@2.13.0/dark/microsoft-color.png"
		}
		if len(model.Efforts) > 0 {
			efforts := make([]any, len(model.Efforts))
			for i, effort := range model.Efforts {
				efforts[i] = effort
			}
			entry["reasoning"] = object{
				"defaultEffort":      workbuddyModelDefaultEffort(model),
				"supportedEfforts":   efforts,
				"canDisableThinking": contains(model.Efforts, "none"),
				"summary":            "auto",
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

func resolveWorkBuddyModel(models []workbuddyModel, requested string) *workbuddyModel {
	id := strings.TrimSpace(strings.TrimPrefix(requested, "custom-local:"))
	for i := range models {
		if workbuddyRouteClientID(models[i]) == id || models[i].ID == id {
			route := models[i]
			route.ClientID = id
			return &route
		}
	}
	return nil
}
