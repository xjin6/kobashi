# Kobashi

Route Claude Code, OpenAI Codex, Grok Build, and Antigravity through your GitHub Copilot
subscription.

Kobashi is a local bridge for macOS and Windows. It discovers the models enabled
for your Copilot account, exposes compatible models to each client, and manages
the local configuration needed to use them. The current public release is
**3.0.0**; this branch is the reviewed **3.1.0 release target**.

Kobashi 3.1 uses a native Go core with Cocoa on macOS and Win32 on Windows.
Its packages contain no Node.js runtime, browser engine, or Web UI.

## Download

| Platform | Download |
| --- | --- |
| **macOS — Apple Silicon** | **[Kobashi-macOS-arm64.zip (v3.0.0)](https://github.com/xjin6/kobashi/releases/download/v3.0.0/Kobashi-macOS-arm64.zip)** |
| **macOS — Intel (final compatible release)** | **[Kobashi-macOS-x64.zip (v3.0.0)](https://github.com/xjin6/kobashi/releases/download/v3.0.0/Kobashi-macOS-x64.zip)** |
| **Windows x64** | **[Kobashi.exe (v3.0.0)](https://github.com/xjin6/kobashi/releases/download/v3.0.0/Kobashi.exe)** |

Kobashi is self-contained and needs no additional runtime.

### macOS

1. Download the macOS ZIP, then extract it with macOS Archive Utility.
2. Move `Kobashi.app` to `/Applications`.
3. For a download you trust from this repository, remove its quarantine flag once:

   ```bash
   sudo xattr -dr com.apple.quarantine /Applications/Kobashi.app
   ```

4. Open Kobashi from Applications.

The command affects only this app. It does not disable Gatekeeper globally.

### Windows

Download `Kobashi.exe` and run it directly. The native Win32 dashboard needs no
installed browser for its interface.

## Quick start

1. Open Kobashi and connect your GitHub account.
2. Enable the bridges you want to use.
3. Click the Claude, Codex, Grok, or Antigravity icon to open the corresponding desktop app.
4. Start a new client session and select one of the models available to your
   Copilot account.

After connecting, open a new terminal window before starting the `codex` or
`claude` CLI so it inherits the bridge environment.

## What Kobashi includes

### OpenAI Codex

- Account-aware model discovery with an online streaming tool-call check before a
  new model enters the picker.
- Model-specific reasoning levels, context limits, Ultra support, and verified
  same-model Fast routing.
- Copilot-backed image generation and editing. Kobashi uses Codex's native image
  tool when available and supplies the managed `kobashi_image` MCP fallback when
  the client hides that tool.
- Native ChatGPT account and workspace login remain available while inference is
  routed through Kobashi.

Codex reads its model and tool snapshots at process or thread startup. Fully quit
and reopen Codex after a model-directory update. Start a new chat after installing
a version that adds a new MCP tool.

### Claude Code and Claude Desktop

- Anthropic-compatible Messages gateway with streaming, images, tool calls, and
  tool-result translation.
- Dynamic mapping from the Claude model picker to compatible Copilot models and
  their supported reasoning levels.
- Claude Code WebSearch through Copilot-hosted search, including source links.

### Grok Build

- A local OpenAI-compatible gateway for enabled xAI Grok models.
- On macOS, the Grok icon launches a managed desktop profile whose model choices
  and reasoning levels follow the connected Copilot account.
- Grok voice, Imagine, and other official services continue to use Grok's own
  connections.

### Antigravity

- An opt-in bridge for Copilot-enabled Gemini models, including Gemini 4 Neon when
  available on the connected account. Models, context limits and reasoning levels
  come from the Copilot catalog.
- Uses Antigravity's native Gemini GenAI contract by default, following the
  official CC Switch configuration and preserving tool-result images, thinking
  parts and thought signatures. Chat Completions remains an explicit compatibility
  mode, following the
  [official CC Switch adapter](https://github.com/farion1231/cc-switch/blob/6e02dfff0a4772196b0be39364c48967f9dd7cdc/src-tauri/src/proxy/providers/agy.rs).
  Set `~/.kobashi/antigravity-wire.json` to
  `{"wireProtocol":"genai"}` or `{"wireProtocol":"openai"}` to select explicitly.
  Reopen the managed window from Kobashi after the gateway settings are prepared.
- Selecting a reasoning level maps `model@level` to the Copilot model's advertised
  `reasoning_effort`. The current Neon catalog exposes Low, Medium, High and XHigh;
  Kobashi does not invent or silently downgrade levels.
- Both routes add an empty `properties` map when a function's root schema is
  `type: object` and omits that field. Copilot Gemini rejects the desktop
  client's zero-argument `list_plugin_accounts` declaration without it. This
  keeps every tool, its arguments and its permissions intact.
- Antigravity 2.38 currently declares 18 built-in client tools in an empty
  workspace. Kobashi preserves all 18. `search_web` uses Copilot hosted Web
  Search for its separate search-utility request, validates returned URLs and
  supplies the summary and sources back to Neon. The final answer, reasoning
  and tool choice remain on the selected Gemini model.
- Keeps the normal Antigravity Desktop profile, Google login and conversations
  untouched. Kobashi opens a second managed Desktop profile with its own Electron
  data, HOME and `.gemini` directory for Copilot inference. Both windows can run at
  the same time. Antigravity cannot combine personal Google auth and Enterprise
  Gateway in one window; Kobashi therefore does not merge their entitlements.
- A beta.1 global gateway injection is surgically restored on upgrade before the
  managed profile is created. If those fields were edited externally, Kobashi keeps
  its recovery evidence and asks for review instead of overwriting them.
- The fourth bridge card and desktop launcher are implemented for Windows and
  Apple Silicon macOS. The dashboard is now 400×656 logical pixels.

The managed profile's built-in tools cover workspace I/O, commands, workflows,
agent orchestration, scheduling, questions and web search. Optional MCP tools are
added dynamically by Antigravity and therefore have no fixed count. Google-account
plugin services, Marketplace entitlements and Voice still require Antigravity's
own login and are not acquired from a Copilot model entitlement. Other hosted
Gemini tools, Google file/cache references, and binary non-image inputs remain
unsupported. `countTokens` is a local estimate, not the upstream model's exact
tokenizer. See [third-party notices](THIRD_PARTY_NOTICES.md).
The upstream error is returned to the managed client. Local diagnostics retain
only status/code/parameter plus a content-free request shape summary; prompts,
tool names/descriptions, schema property names and credentials are not logged.
Desktop/MCP function names that Chat Completions cannot accept are represented by
stable wire aliases and restored before Antigravity sees them. The GenAI adapter
removes JSON Schema dialect metadata without changing real parameter properties.

### Shared behavior

- GitHub device-flow or token login, automatic Copilot token refresh, and current
  AI-credit usage in the dashboard.
- Surgical client configuration injection and restoration. Unrelated settings,
  credentials, conversation history, and user changes are preserved.
- System HTTP, HTTPS, and SOCKS proxy discovery while loopback bridge traffic stays
  direct.
- Light and dark themes, compact native windows, and desktop launch shortcuts.
- The managed Codex image MCP binds itself to the Kobashi bridge that injected it,
  so it exits after the bridge quits even while Codex remains open. Upgrading from
  a markerless 2.4.3 image MCP requires one full Codex restart to load this binding.

Closing the macOS window leaves enabled bridges running. Use **Cmd-Q**,
**Kobashi → Quit Kobashi**, or **Dock → Quit** to stop Kobashi and run its normal
configuration cleanup. Remote access remains a capability of the official Codex
client and the signed-in ChatGPT account.

## Requirements

- macOS 12+ on Apple Silicon, or Windows 10/11 x64
- A GitHub Copilot plan that includes the models or tools you want to use
- Claude Code, OpenAI Codex, Grok Build, or Antigravity for the corresponding bridge

Model and tool availability remains account- and organization-policy-specific.
Image generation is billed separately against GitHub AI credits.

## Build and test

```bash
go test -race ./...
go run ./cmd/build -test-mac       # isolated native window and lifecycle checks
go run ./cmd/build -target darwin  # dist/Kobashi-macOS.zip
go run ./cmd/build -target windows # dist/Kobashi.exe
```

The macOS package targets Apple Silicon and includes one Go core and one Cocoa launcher.
ZIP download size and extracted `.app` size are separate measurements; build
provenance records both.

Go 1.26+ is required; Cocoa builds also require macOS and Xcode Command Line Tools.
Builds run from a disposable local copy outside the checkout and OneDrive. Only
the completed installer and `SHA256SUMS.txt` return to `dist`; failed builds leave
the previous artifacts in place. macOS packaging verifies executable modes,
architectures, and the completed bundle signature. Windows cross-builds verify the
x64 GUI executable structure, while Windows-native builds also run the packaged
self-test.

Do not stop a running Kobashi instance to build or test it. `go run ./cmd/build -test-mac`
uses an isolated test app and does not bind the live bridge ports.

For headless development, use `go run ./cmd/kobashi --no-open --home <temporary-home>
--port-offset 10000`. All five loopback ports are offset. `--grok-only` serves the standalone Grok gateway using the
desktop-owned session; `--grok-prepare` prepares the managed desktop profile.
`--image-mcp` is the bundled stdio image tool and does not launch the app.
`--licenses` prints the bundled third-party notices without starting services.

To check an official Antigravity CLI against the isolated native gateway fixture,
set `KOBASHI_ANTIGRAVITY_BIN` to that executable and run
`go test ./internal/bridge -run TestAntigravityNativeGatewayContract -count=1 -v`.
It uses synthetic credentials, a temporary home/workspace and mock Copilot replies;
its file permissions cover only two temporary read fixtures.

The retained JavaScript code under `legacy/` and fixture-generating scripts are development-only
behavior references. They are not included in native packages. Native source,
package checks, and actual Windows UI validation are reported separately.

## License

MIT
