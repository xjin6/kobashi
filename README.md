# Kobashi

Route Claude Code, OpenAI Codex, and Grok Build through your GitHub Copilot
subscription.

Kobashi is a local bridge for macOS and Windows. It discovers the models enabled
for your Copilot account, exposes compatible models to each client, and manages
the local configuration needed to use them. The current release is **2.4.3**.

Implementation details, validation history, and the TokenX comparison ledger live
in [FEATURE_UPDATES.md](FEATURE_UPDATES.md).

<p align="center">
  <img src="assets/light.png?v=2.4.0" width="380" alt="Kobashi — light mode">
  &nbsp;&nbsp;
  <img src="assets/dark.png?v=2.4.0" width="380" alt="Kobashi — dark mode">
</p>

## Download

| Platform | Download |
| --- | --- |
| **macOS** — Apple Silicon and Intel | **[Kobashi.zip (v2.4.3)](https://github.com/xjin6/kobashi/releases/download/v2.4.3/Kobashi.zip)** |
| **Windows x64** | **[Kobashi.exe (v2.4.3)](https://github.com/xjin6/kobashi/releases/download/v2.4.3/Kobashi.exe)** |

Kobashi is self-contained and needs no additional runtime.

### macOS

1. Extract `Kobashi.zip` with macOS Archive Utility.
2. Move `Kobashi.app` to `/Applications`.
3. For a download you trust from this repository, remove its quarantine flag once:

   ```bash
   sudo xattr -dr com.apple.quarantine /Applications/Kobashi.app
   ```

4. Open Kobashi from Applications.

The command affects only this app. It does not disable Gatekeeper globally.

### Windows

Download `Kobashi.exe` and run it directly. The dashboard opens in an Edge,
Chrome, or Brave app window when one is available.

## Quick start

1. Open Kobashi and connect your GitHub account.
2. Enable the bridges you want to use.
3. Click the Claude, Codex, or Grok icon to open the corresponding desktop app.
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

### Shared behavior

- GitHub device-flow or token login, automatic Copilot token refresh, and current
  AI-credit usage in the dashboard.
- Surgical client configuration injection and restoration. Unrelated settings,
  credentials, conversation history, and user changes are preserved.
- System HTTP, HTTPS, and SOCKS proxy discovery while loopback bridge traffic stays
  direct.
- Light and dark themes, compact native windows, and desktop launch shortcuts.

Closing the macOS window leaves enabled bridges running. Use **Cmd-Q**,
**Kobashi → Quit Kobashi**, or **Dock → Quit** to stop Kobashi and run its normal
configuration cleanup. Remote access remains a capability of the official Codex
client and the signed-in ChatGPT account.

## Requirements

- macOS on Apple Silicon or Intel, or Windows 10/11 x64
- A GitHub Copilot plan that includes the models or tools you want to use
- Claude Code, OpenAI Codex, or Grok Build for the corresponding bridge

Model and tool availability remains account- and organization-policy-specific.
Image generation is billed separately against GitHub AI credits.

## Build and test

```bash
npm test
npm run test:mac       # macOS native window and lifecycle checks
npm run build:mac      # dist/Kobashi.zip
npm run build:win      # dist/Kobashi.exe
```

Builds run from a disposable local copy outside the checkout and OneDrive. Only
the completed installer and `SHA256SUMS.txt` return to `dist`; failed builds leave
the previous artifacts in place. macOS packaging verifies executable modes,
architectures, and the completed bundle signature. Windows cross-builds verify the
x64 GUI executable structure, while Windows-native builds also run the packaged
self-test.

Do not stop a running Kobashi instance to build or test it. `npm run test:mac`
uses an isolated test app and does not bind the live bridge ports.

## License

MIT
