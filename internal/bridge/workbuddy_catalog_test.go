package bridge

import (
	"reflect"
	"strings"
	"testing"
)

func workbuddyTestModel() object {
	return object{
		"id":                   "gpt-6.2-sol",
		"name":                 "GPT-6.2 Sol",
		"vendor":               "OpenAI",
		"model_picker_enabled": true,
		"supported_endpoints":  []any{"/responses", "ws:/responses"},
		"capabilities": object{
			"type": "chat",
			"supports": object{
				"streaming":        true,
				"tool_calls":       true,
				"vision":           true,
				"reasoning_effort": []any{"LOW", "medium", "high", "xhigh", "max", "unexpected"},
			},
			"limits": object{
				"max_context_window_tokens": 1048576,
				"max_prompt_tokens":         983040,
				"max_output_tokens":         65536,
			},
		},
	}
}

func TestWorkBuddyResponsesCatalogPublishesExactCapabilities(t *testing.T) {
	models := workbuddyModels([]object{workbuddyTestModel()})
	if len(models) != 1 {
		t.Fatal(models)
	}
	model := models[0]
	if model.ID != "gpt-6.2-sol" || model.ClientID != "GPT-6.2 Sol · Kobashi" || model.Format != "responses" || model.Endpoint != "/responses" || model.Input != 983040 || model.Output != 65536 {
		t.Fatalf("incorrect route: %+v", model)
	}
	if !reflect.DeepEqual(model.Efforts, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("incorrect efforts: %#v", model.Efforts)
	}
	entries, err := workbuddyConfigEntries(models, "http://127.0.0.1:18926/v1", "local-only-key")
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries: %v, %v", entries, err)
	}
	entry := entries[0]
	if entry["id"] != model.ClientID || entry["name"] != model.ClientID || entry[workbuddyUpstreamField] != model.ID || entry["vendor"] != "OpenAI" || entry["api"] != "openai-responses" || entry["apiKey"] != "local-only-key" ||
		entry["supportsToolCall"] != true || entry["supportsImages"] != true || entry["supportsReasoning"] != true ||
		number(entry["maxInputTokens"]) != 983040 || number(entry["maxOutputTokens"]) != 65536 || entry[workbuddyOwnerField] != workbuddyOwnerValue {
		t.Fatalf("incorrect config entry: %#v", entry)
	}
	if nested(entry, "relatedModels", "lite") != model.ClientID || nested(entry, "relatedModels", "reasoning") != model.ClientID {
		t.Fatalf("auxiliary harness calls can leave the gateway: %#v", entry["relatedModels"])
	}
	if nested(entry, "reasoning", "defaultEffort") != "high" || nested(entry, "reasoning", "summary") != "auto" ||
		nested(entry, "reasoning", "canDisableThinking") != false ||
		!reflect.DeepEqual(stringsOf(nested(entry, "reasoning", "supportedEfforts")), model.Efforts) {
		t.Fatalf("incorrect reasoning declaration: %#v", entry["reasoning"])
	}
	if route := resolveWorkBuddyModel(models, "custom-local:"+model.ClientID); route == nil || route.ID != model.ID || route.ClientID != model.ClientID {
		t.Fatalf("WorkBuddy custom prefix was not removed: %#v", route)
	}
	if legacy := resolveWorkBuddyModel(models, "custom-local:gpt-6.2-sol"); legacy == nil || legacy.ID != model.ID || legacy.ClientID != model.ID {
		t.Fatalf("legacy raw model ID no longer routes: %#v", legacy)
	}
}

func TestWorkBuddyClientAliasesAreCleanStableAndCollisionSafe(t *testing.T) {
	first := workbuddyTestModel()
	first["id"], first["name"] = "gpt-first", "Same: Name"
	second := clone(first)
	second["id"] = "gpt-second"
	models := workbuddyModels([]object{first, second})
	if len(models) != 2 || strings.Contains(models[0].ClientID, ":") || strings.Contains(models[1].ClientID, ":") || models[0].ClientID == models[1].ClientID {
		t.Fatalf("client aliases are not clean and unique: %#v", models)
	}
	persisted := map[string]string{"Pinned Friendly · Kobashi": "gpt-first"}
	models, err := assignWorkBuddyClientIDs(models, persisted)
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range models {
		if model.ID == "gpt-first" && model.ClientID != "Pinned Friendly · Kobashi" {
			t.Fatalf("persisted alias was not reused: %#v", models)
		}
	}
}

func TestWorkBuddyNeonUsesResponsesFacadeForChatOnlyCopilotModel(t *testing.T) {
	neon := clone(workbuddyTestModel())
	neon["id"], neon["name"], neon["vendor"] = "gemini-4-neon", "Gemini 4 Neon", "Google"
	neon["supported_endpoints"] = []any{"/chat/completions"}
	models := workbuddyModels([]object{neon})
	if len(models) != 1 || models[0].Format != "chat" || models[0].Endpoint != "/chat/completions" || workbuddyVendor(models[0]) != "Google" {
		t.Fatalf("Neon Chat model was not published through the Responses facade: %#v", models)
	}
	entries, err := workbuddyConfigEntries(models, "http://127.0.0.1:18926/v1", "key")
	if err != nil || len(entries) != 1 || entries[0]["api"] != "openai-responses" || entries[0]["vendor"] != "Google" || nested(entries[0], "reasoning", "defaultEffort") != "medium" {
		t.Fatalf("Neon was not exposed as a native WorkBuddy Responses model: %#v, %v", entries, err)
	}

	// A model that offers both contracts stays on the native Responses path.
	neon["supported_endpoints"] = []any{"/chat/completions", "/responses"}
	models = workbuddyModels([]object{neon})
	if len(models) != 1 || models[0].Format != "responses" || models[0].Endpoint != "/responses" {
		t.Fatalf("Responses did not win over Chat: %#v", models)
	}
}

func TestWorkBuddyMAIUsesMicrosoftVendorAndPinnedLocalIcon(t *testing.T) {
	model := clone(workbuddyTestModel())
	model["id"], model["name"], model["vendor"] = "mai-code-2", "MAI Code 2", "Microsoft"
	models := workbuddyModels([]object{model})
	entries, err := workbuddyConfigEntries(models, "http://127.0.0.1:18926/v1", "local-key")
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if entries[0]["vendor"] != "Microsoft" || entries[0]["iconUrl"] != "https://cdn.jsdelivr.net/npm/@lobehub/icons-static-png@2.13.0/dark/microsoft-color.png" {
		t.Fatalf("MAI did not retain Microsoft identity: %#v", entries[0])
	}
}

func TestWorkBuddyResponsesCatalogRejectsUnprovenModels(t *testing.T) {
	base := workbuddyTestModel()
	patches := []object{
		{"id": "gpt-6.2-sol-fast"},
		{"description": "Internal only"},
		{"policy": object{"state": "disabled"}},
		{"model_picker_enabled": false},
		{"supported_endpoints": []any{"/chat/completions"}},
		{"id": "gemini-third-party", "vendor": "Unverified", "supported_endpoints": []any{"/chat/completions"}},
		{"capabilities": object{"type": "chat", "supports": object{"streaming": true, "tool_calls": false}, "limits": nested(base, "capabilities", "limits")}},
		{"capabilities": object{"type": "chat", "supports": object{"streaming": true, "tool_calls": true}, "limits": object{"max_prompt_tokens": 1000}}},
		{"id": "../../escape"},
	}
	for _, patch := range patches {
		model := clone(base)
		for key, value := range patch {
			model[key] = value
		}
		if got := workbuddyModels([]object{model}); len(got) != 0 {
			t.Fatalf("ineligible model published for %#v: %#v", patch, got)
		}
	}
	if entries, err := workbuddyConfigEntries(nil, "http://127.0.0.1:18926/v1", "key"); err == nil || entries != nil || err.Error() != "no_workbuddy_models" {
		t.Fatalf("empty catalog accepted: %v, %v", entries, err)
	}
}
