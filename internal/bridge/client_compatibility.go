package bridge

// Exact versions are shared by discovery, launch and protocol checks. Empty
// versions denote an identity/contract check instead of a version comparison.
const (
	workbuddyReviewedVersion = "5.12.3"
	geminiCLIReviewedVersion = "0.73.0"
	macGrokBuildVersion      = "3.33.38"
)

type clientContract struct {
	Product, Platform, Version, Detection string
	Configure, Launch                     bool
	Tools, Search, LastVerified           string
}

// LastVerified records only historical, client-specific acceptance. A bridge
// fixture is never evidence that a desktop or a signed-in chat was exercised.
var reviewedClients = []clientContract{
	{"Codex", "darwin,windows", "", "native provider and bundled model metadata", true, true, "Responses and image MCP", "client", "2026-12-16 macOS app-server, synthetic account and inference"},
	{"Claude Code", "darwin,windows", "", "Messages settings and API", true, false, "Messages, Responses and Chat", "direct WebSearch", "2026-12-13 macOS CLI 2.1.72 with mock upstream"},
	{"Claude Desktop", "darwin,windows", "", "desktop identity and managed gateway profile", true, true, "Messages, Responses and Chat", "direct WebSearch", "isolated profile and protocol fixtures only"},
	{"Antigravity", "darwin,windows", "", "managed profile and GenAI or OpenAI API", true, true, "GenAI v1beta and v1", "search_web", "2026-12-13 macOS 2.40.0 and CLI 1.5.30 with mock upstream"},
	{"WorkBuddy", "darwin,windows", workbuddyReviewedVersion, "bundle or healthy activation and runtime", true, true, "native Responses", "client", "configuration and protocol fixtures only"},
	{"WorkBuddy AI", "darwin,windows", workbuddyReviewedVersion, "bundle or healthy activation and runtime", true, true, "native Responses", "client", "2026-12-13 macOS embedded CLI 2.181.0, PDF with mock upstream"},
	{"Gemini CLI", "darwin,windows", geminiCLIReviewedVersion, "utility request and exact user agent", false, false, "parallel tools and read_file media", "google_web_search", "2026-12-13 macOS read_file, PDF and cited search with mock upstream"},
	{"Grok.app", "darwin", "", "native bundle and executable", true, true, "Chat and Responses", "client", "managed profile fixtures"},
	{"Grok Build", "darwin", macGrokBuildVersion, "signature, branding and sealed commit", true, true, "Chat and Responses", "client", "2026-12-13 signed parser, isolated launch and reuse only"},
	{"Grok Build", "windows", "", "signed executable and bundled branding", true, true, "Chat and Responses", "client", "identity and launcher fixtures only"},
}
