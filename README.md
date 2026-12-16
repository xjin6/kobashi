# Kobashi

Route Claude Code, OpenAI Codex, Grok Build, Antigravity, WorkBuddy, and WorkBuddy AI through
your GitHub Copilot subscription.

Kobashi is a local bridge for macOS and Windows. It discovers the models enabled
for your Copilot account, exposes compatible models to each client, and manages
the local configuration needed to use them. [Kobashi 3.2.4](docs/releases/3.2.4.md)
improves client update handling while retaining the 3.1.3 Codex configuration path.
See the [client update guide](docs/NON_CODEX_COMPATIBILITY.md) for supported
versions, upgrade behavior and testing limits.

Kobashi uses a native Go core with Cocoa on macOS and Win32 on Windows.
Its packages contain no Node.js runtime, browser engine, or Web UI.

## Download

| Platform | Download |
| --- | --- |
| **macOS — Apple Silicon** | **[Kobashi_Mac.zip](https://github.com/xjin6/kobashi/releases/latest/download/Kobashi_Mac.zip)** |
| **Windows x64** | **[Kobashi_Windows.zip](https://github.com/xjin6/kobashi/releases/latest/download/Kobashi_Windows.zip)** |

Kobashi 3.0.0 remains the final Intel-compatible Mac release.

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

Download `Kobashi_Windows.zip`, extract it outside the synced checkout, and run
the contained `Kobashi.exe`. The native Win32 dashboard needs no installed
browser for its interface.

## Quick start

1. Open Kobashi and connect your GitHub account.
2. Enable the bridges you want to use.
3. Click the Claude, Codex, Grok, Antigravity, or WorkBuddy icon to open the corresponding desktop app.
4. Start a new client session and select one of the models available to your
   Copilot account.

After connecting, open a new terminal window before starting the `codex` or
`claude` CLI so it inherits the bridge environment.

## What Kobashi includes

### OpenAI Codex

Codex has no fixed desktop or CLI version requirement. On Windows the CLI
installed under Programs takes priority over older extracted copies. A Store
upgrade can change the executable path while preserving the application ID.

- Account-aware model discovery with an online streaming tool-call check before a
  new model enters the picker.
- Model-specific reasoning levels, context limits, Ultra support, and verified
  same-model Fast routing.
- Copilot-backed image generation and editing. Kobashi uses Codex's native image
  tool when available and supplies the managed `kobashi_image` MCP fallback when
  the client hides that tool.
- Long image-heavy chats remain usable when their temporary upstream request
  approaches Copilot's body limit: Kobashi omits the oldest inline images first,
  keeps the newest images plus text, tool calls/results and reasoning state, and
  never rewrites Codex's saved conversation.
- Native ChatGPT account and workspace login remain available while inference is
  routed through Kobashi.

Codex reads its model and tool snapshots at process or thread startup. Fully quit
and reopen Codex after a model-directory update. Start a new chat after installing
a version that adds a new MCP tool.

### Claude Code and Claude Desktop

- Both support exact lookups of the models published to that client. The
  hosted search adapter accepts direct-mode requests for the 20260209 and
  20260318 tools. Dynamic filtering still requires a compatible native route.
- Anthropic-compatible Messages gateway with streaming, images, tool calls, and
  tool-result translation.
- Dynamic mapping from the Claude model picker to compatible Copilot models and
  their supported reasoning levels.
- Claude Code WebSearch through Copilot-hosted search, including source links.
- In **3.1.3**, the gateway preserves an inline PDF as a document on
  Anthropic Messages and as an input file on Responses. For a vision-capable
  Chat model, Kobashi renders the pages locally. Claude Code's native `Read`
  tool can return a PDF alongside its tool result.

### Grok Build

- A local OpenAI-compatible gateway for enabled xAI Grok models.
- On macOS, v3.1.2 supports the native `Grok.app` and its managed profile.
  **3.1.3** also recognizes the Anysphere-signed `Grok Build.app`
  3.33.38 when the older native app is absent. The launcher checks the signed
  bundle and Grok product identity, uses separate user-data and extensions
  directories, and respects a machine-wide Cursor private-inference policy.
  An unverified build displays **Unsupported version** on launch. The local
  gateway and native Grok.app have independent availability.
- On Windows, the product distributed as Grok Build is an Anysphere-signed
  Cursor shell. Kobashi verifies that exact Grok-branded identity, then launches
  a separate Kobashi user-data/extensions profile with the current private-
  inference contract. A normal Cursor or personal Grok Build profile is never
  repurposed or foregrounded as the managed window.
- Grok voice, Imagine, and other official services continue to use Grok's own
  connections.

### Antigravity

- The GenAI gateway accepts both the stable v1 and v1beta model endpoints.
  The OpenAI-compatible model list still accepts the local Bearer header.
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
- In **3.1.3**, the default GenAI mode accepts inline PDFs from both the
  desktop attachment picker and the client's `read_file` tool. Kobashi sends
  each page, in order, as an image to the selected vision-capable Gemini model.
  Text, diagrams and scanned pages stay visible. The conversion accepts up to
  16 MiB per PDF, 24 MiB of PDF input per request, and 12 rendered pages across
  the request. The model's image and byte limits can lower those ceilings.
  Encrypted PDFs and oversized inputs produce an error. For a longer document,
  attach a smaller page range. In explicit OpenAI compatibility mode, agy 1.5.30
  omits the PDF bytes from `read_file`. Select GenAI and reopen the managed window
  to use that tool with PDFs.
- Both routes add an empty `properties` map when a function's root schema is
  `type: object` and omits that field. Copilot Gemini rejects the desktop
  client's zero-argument `list_plugin_accounts` declaration without it. This
  keeps every tool, its arguments and its permissions intact.
- Antigravity Desktop 2.38 and 2.40.0 declared 18 built-in client tools in an empty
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

The managed profile's built-in tools cover workspace I/O, commands, workflows,
agent orchestration, scheduling, questions and web search. Optional MCP tools are
added dynamically by Antigravity and therefore have no fixed count. Google-account
plugin services, Marketplace entitlements and Voice still require Antigravity's
own login and are not acquired from a Copilot model entitlement. Other hosted
Gemini tools and Google file/cache references remain unsupported. The candidate's
document adapter accepts inline PDF bytes. Audio, video and other binary document
formats remain outside this route. `countTokens` is a local estimate, not the upstream model's exact
tokenizer. See [third-party notices](THIRD_PARTY_NOTICES.md).
The upstream error is returned to the managed client. Local diagnostics retain
only status/code/parameter plus a content-free request shape summary; prompts,
tool names/descriptions, schema property names and credentials are not logged.
Desktop/MCP function names that Chat Completions cannot accept are represented by
stable wire aliases and restored before Antigravity sees them. The GenAI adapter
removes JSON Schema dialect metadata without changing real parameter properties.

### Standalone Gemini CLI

Kobashi **3.1.3** also supports the official Gemini CLI 0.73.0
through the Antigravity GenAI gateway. Enable Antigravity in Kobashi. For a
separate CLI session, select API-key authentication, set `GOOGLE_GEMINI_BASE_URL`
to `http://127.0.0.1:18925`, and supply the local key from
`~/.kobashi/antigravity-gateway.key` through `GEMINI_API_KEY`. Use a Gemini
model offered by the connected Copilot account. These settings apply to the CLI
process. Kobashi does not manage a personal Gemini login or install the CLI.
The verified client paths include PDF results from `read_file` and cited results
from `google_web_search`. [Compatibility and validation](docs/NON_CODEX_COMPATIBILITY.md)

### WorkBuddy and WorkBuddy AI

- An opt-in Responses gateway on `127.0.0.1:18926` publishes the current Copilot
  account's streaming, tool-capable Responses models and verified Google
  Gemini/Neon Chat models. WorkBuddy always sees its native Responses contract;
  Chat-only Neon is converted inside Kobashi with reasoning opaque data, tool
  images and Gemini thought signatures preserved across turns. Model limits,
  vision support and reasoning levels come from the live Copilot catalog.
- Kobashi adds owned custom-model rows to each installed or already-created
  WorkBuddy profile. The domestic client uses `~/.workbuddy/models.json`; the
  international WorkBuddy AI client uses `~/.workbuddy-ai/models.json`. One UI
  row and toggle manage both editions without merging their profiles or adding
  another launcher icon.
  WorkBuddy keeps running its own prompts, permissions, harness, tools,
  subagents, skills, plugins, MCP servers, automations and Remote Host tools;
  Kobashi forwards the native Responses input, tool calls/results, images,
  encrypted reasoning and SSE events instead of recreating that harness.
- WorkBuddy's strict completion parser receives standard usage fields and
  `output_text.annotations`; the nonstandard object-shaped Copilot
  `cache_write_tokens_details` extension is removed only at this client boundary.
  Model entries keep their real upstream vendor, and MAI models use a
  version-pinned Microsoft artwork URL from the MIT LobeHub icon package.
- WorkBuddy 5.12.3 uses the selected conversation model for its automatic title
  request and explicitly asks for reasoning effort `none`. When that model is
  reasoning-only, Kobashi maps this impossible value to the model's lowest
  advertised effort. Other unsupported effort values still fail explicitly.
- Expired model permissions remain fail-closed. A transient 408, 5xx, or
  interrupted model-directory response receives two short retries before the
  WorkBuddy request returns a diagnostic 503. Permission denials are never
  retried and an expired catalog is never used to authorize inference.
- Personal login, official models, conversations, workspaces and Remote settings
  remain inside each edition's original profile. Kobashi does not touch WorkBuddy
  cookies, account files, `settings.json`, databases or Electron user data.
  This is additive inside each edition's existing window/profile, unlike
  Antigravity's mutually exclusive authentication modes.
- Both editions hot-load their model files. On disable or Kobashi Quit, only rows
  with Kobashi's semantic owner marker are removed. The v3 ownership journal
  records each target separately, tolerates each client's at-rest encryption of
  the local gateway key and refuses to overwrite fields edited while Kobashi was
  running. A multi-profile update is one logical transaction: if a later target
  or journal write fails, earlier writes from that update are restored exactly.
- WorkBuddy normally renders custom models as `name:id`. Kobashi assigns each
  owned row a stable friendly client ID identical to its display name, so the
  picker shows `GPT-5.6 Sol · Kobashi` without the appended raw ID; the gateway
  privately maps that alias back to `gpt-5.6-sol`. Legacy raw IDs remain routable,
  but WorkBuddy 5.12.3 tasks already opened on the old raw custom ID must select
  the new friendly model once (or start a new task) because client-side aliases
  do not bypass its preflight model lookup.
- The verified native Responses contract is 5.12.3 for both domestic WorkBuddy
  and international WorkBuddy AI. `WORKBUDDY_CONFIG_DIR` and
  `CODEBUDDY_CONFIG_DIR` overrides remain single-target explicit overrides.
  Automatic discovery requires the reviewed 5.12.3 active-version record/runtime
  on Windows or exact bundle/version on macOS. Windows also checks exact
  WorkBuddy uninstall-registry entries for installations on another local drive,
  then applies the same activation, runtime and redirected-path checks.
  An old leftover profile directory by itself is not modified. Redirected profile
  directories or `models.json` symlinks/junctions fail closed.
  Enterprise policy may hide local custom models; Kobashi does not bypass that
  policy.
  Domestic WorkBuddy 5.13.1 has only been observed through an explicit
  `WORKBUDDY_CONFIG_DIR` override with model hot-load and a normal conversation.
  Automatic discovery remains disabled until its tools, images, reasoning, SSE,
  key encryption, locking and restore contract are exercised.
- Kobashi checks the active installation when applying models and opening
  WorkBuddy. If the updater is still switching files, let it finish and retry.
  Hover over the WorkBuddy row for edition and version details. Two copies
  of the same edition share one profile, so a verified old copy cannot
  authorize a new unverified copy. The other edition is evaluated separately.
- The fifth platform row and desktop launcher are implemented for Windows and
  Apple Silicon macOS. The native release uses a compact 400×456
  logical-pixel dashboard with one continuous five-row panel; the launcher
  uses the near-full green WorkBuddy artwork inside the shared one-pixel tile
  border, hover border and blue glow; the status menu uses its separate
  monochrome template. The same icon opens an edition whose installation is
  verified and whose Kobashi configuration was applied. When both are already
  running on Windows it foregrounds the most recently stacked compatible
  WorkBuddy window. When neither is running it preserves WorkBuddy AI as the
  default among eligible editions.

### Shared behavior

- GitHub device-flow or token login, automatic Copilot token refresh, and current
  AI-credit usage in the dashboard.
- Surgical client configuration injection and restoration. Unrelated settings,
  credentials, conversation history, and user changes are preserved.
- System HTTP, HTTPS, and SOCKS proxy discovery while loopback bridge traffic stays
  direct. Windows device login also follows the current user's PAC or WPAD result
  and the machine WinHTTP proxy. Transient pre-response device-code failures use
  a short bounded retry and return an actionable fallback message.
- Light and dark themes, fully opaque compact native windows, and desktop launch
  shortcuts. A failed bridge toggle stays visible on its provider row on both
  platforms.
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
- Claude Code, OpenAI Codex, Grok Build, Antigravity, WorkBuddy, or WorkBuddy AI for the corresponding bridge

Model and tool availability remains account- and organization-policy-specific.
Image generation is billed separately against GitHub AI credits.

## Build and test

Repository-wide working, validation and release conventions are maintained in
[AGENTS.md](AGENTS.md).

```bash
go test -race ./...
go run ./cmd/build -test-mac       # isolated native window and lifecycle checks
go run ./cmd/build -target darwin  # dist/Kobashi_Mac.zip
go run ./cmd/build -target windows # dist/Kobashi_Windows.zip
go run ./cmd/build -target all     # both from one staged source snapshot on macOS
node scripts/check-native-pair.cjs # check the local paired build against this checkout
```

Single-target builds preserve the existing installer for the other platform.
Use the paired build and its provenance records to verify a coordinated set.
The release workflow checks the source manifest, commit, runtime self-tests,
architectures and installer digests from both hosts.

For optional local request timings, set `KOBASHI_TIMINGS=1` before starting
the bridge. The default is off. Each group reports rolling p50 and p95 times
for up to 64 requests. The first visible event means the bridge wrote text
or a tool event. Client rendering can happen later. The timing summaries
exclude request bodies, tool arguments, URLs, account names and file paths.
The authenticated control endpoint `GET /api/model-sources` reports template
and vision capability sources plus the number of WorkBuddy effort repairs.

The macOS package targets Apple Silicon and includes one Go core and one Cocoa launcher.
The candidate also bundles a signed Core Graphics PDF renderer. On Windows,
the EXE invokes the built-in Windows PowerShell and Windows.Data.Pdf runtime to
render pages.
ZIP download size and extracted `.app` size are separate measurements; build
provenance records both.

Go 1.26+ is required; Cocoa builds also require macOS and Xcode Command Line Tools.
Builds run from a disposable local copy outside the checkout and OneDrive. Only
the two completed ZIP installers return to `dist`; failed builds leave the
previous artifacts in place. macOS packaging verifies executable modes,
architectures, and the completed bundle signature. Windows cross-builds verify the
x64 GUI executable structure, while Windows-native builds also run the packaged
self-test.

Do not stop a running Kobashi instance to build or test it. `go run ./cmd/build -test-mac`
uses an isolated test app and does not bind the live bridge ports.

For headless development, use `go run ./cmd/kobashi --no-open --home <temporary-home>
--port-offset 10000`. All six loopback ports are offset. `--grok-only` serves the standalone Grok gateway using the
desktop-owned session; `--grok-prepare` prepares the managed desktop profile.
`--image-mcp` is the bundled stdio image tool and does not launch the app.
`--licenses` prints the bundled third-party notices without starting services.

To check an official Antigravity CLI against the isolated native gateway fixture,
set `KOBASHI_ANTIGRAVITY_BIN` to that executable and run
`go test ./internal/bridge -run TestAntigravityNativeGatewayContract -count=1 -v`.
It uses synthetic credentials, a temporary home/workspace and mock Copilot replies;
its file permissions cover only temporary text, image and PDF fixtures.

The retained JavaScript code under `legacy/` and fixture-generating scripts are development-only
behavior references. They are not included in native packages. Native source,
package checks, and actual Windows UI validation are reported separately.

## License

MIT
