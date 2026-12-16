package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestReviewedClientContracts(t *testing.T) {
	seen := map[string]bool{}
	for _, row := range reviewedClients {
		seen[row.Product] = true
		if row.Detection == "" || row.Tools == "" || row.Search == "" || row.LastVerified == "" {
			t.Fatalf("missing compatibility scope for %s", row.Product)
		}
		switch row.Product {
		case "Codex", "Claude Code", "Claude Desktop", "Antigravity", "Grok.app":
			if row.Version != "" || !row.Configure || row.Launch != (row.Product != "Claude Code") {
				t.Fatal("unexpected client restriction", row.Product)
			}
		case "WorkBuddy", "WorkBuddy AI":
			if !row.Configure || !row.Launch || row.Version != "5.12.3" || !strings.Contains(windowsWorkBuddyOpen, "-ne '"+row.Version+"'") || !workbuddyIdentity("", "", row.Version, true).CanConfigure {
				t.Fatalf("mismatched configuration and launcher contracts for %s", row.Product)
			}
		case "Gemini CLI":
			if row.Configure || row.Launch || row.Search != "google_web_search" || geminiCLISearchSessionModel("GeminiCLI-tui/"+row.Version+"/gemini-4-neon", "gemini-3-flash-preview", "generateContent") != "gemini-4-neon" {
				t.Fatal("incorrect CLI search or profile ownership")
			}
		case "Grok Build":
			if row.Platform == "darwin" && (row.Version != "3.33.38" || macGrokBuildCommit == "") {
				t.Fatal("unreviewed macOS build identity")
			}
			if row.Platform == "windows" && (row.Version != "" || !strings.Contains(windowsGrokBuildIdentity, "Get-AuthenticodeSignature")) {
				t.Fatal("incorrect Windows verification scope")
			}
		}
	}
	for _, product := range []string{"Codex", "Claude Code", "Claude Desktop", "WorkBuddy", "WorkBuddy AI", "Antigravity", "Grok.app", "Grok Build", "Gemini CLI"} {
		if !seen[product] {
			t.Fatal("missing client contract", product)
		}
	}
}

func TestGrokTypedCatalogProjections(t *testing.T) {
	one, two, chat := profileTestRow("grok-one"), profileTestRow("grok-two"), profileTestRow("grok-chat")
	two["context_window"] = 777777
	two["supports_vision"] = false
	two["reasoning_efforts"] = []any{"low", "high", "high", "max"}
	chat["reasoning_efforts"] = []any{}
	chat["supported_endpoints"] = []any{"/chat/completions"}
	providers, err := grokDesktopProviders(object{"data": []any{one, two, chat}})
	if err != nil {
		t.Fatal(err)
	}
	providers[0].Active = "grok-two"
	const base = "http://127.0.0.1:47000/v1"
	native := grokProfileConfig(providers, base, "synthetic-key", nil)
	private, err := grokBuildPrivateConfig(providers, base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(private, "synthetic-key") || strings.Contains(private, "api_key") {
		t.Fatal("Build received a literal key")
	}
	var grok, build object
	if err = toml.Unmarshal([]byte(native), &grok); err != nil {
		t.Fatal(err)
	}
	if err = toml.Unmarshal([]byte(private), &build); err != nil {
		t.Fatal(err)
	}
	if nested(grok, "model", "kobashi-responses", "model") != "grok-two" || nested(build, "models", "default") != "kobashi-responses__2" {
		t.Fatal("default model mismatch")
	}
	for _, provider := range providers {
		var models []object
		if err = json.Unmarshal([]byte(str(nested(grok, "model", provider.ID, "app_models"))), &models); err != nil {
			t.Fatal(err)
		}
		if len(models) != len(provider.Models) {
			t.Fatal("model count mismatch")
		}
		for i, row := range models {
			id := provider.childID(i, nil)
			first, second := obj(nested(grok, "model", id)), obj(nested(build, "model", id))
			for _, field := range []string{"name", "model", "context_window", "api_backend", "base_url", "supports_reasoning_effort"} {
				if first[field] != second[field] {
					t.Fatalf("%s %s mismatch", id, field)
				}
			}
			if first["model"] != row["id"] || first["base_url"] != base || second["env_key"] != grokBuildGatewayKeyEnv || second["vision"] != row["supportsVision"] {
				t.Fatal("route mismatch", id)
			}
			efforts, buildEfforts := arr(row["efforts"]), arr(second["reasoning_efforts"])
			if len(efforts) != len(buildEfforts) {
				t.Fatalf("%s: %v != %v", id, efforts, buildEfforts)
			}
			for index, effort := range efforts {
				if obj(effort)["id"] != obj(buildEfforts[index])["value"] {
					t.Fatal("effort order mismatch", id)
				}
			}
		}
	}
}
