# Kobashi

Native local bridge that proxies inference for Codex, Claude Desktop and Grok.
The shared core is Go; macOS uses Cocoa/Swift and Windows uses Win32/Go. Native
packages contain no Node.js runtime, browser engine or HTML interface. Retained
JavaScript files are development references for the v2.4.3 migration baseline.

## Feature update ledger

Read [FEATURE_UPDATES.md](FEATURE_UPDATES.md) before implementing changes. Every
feature, user-visible fix, compatibility change, UI/layout adjustment, and
packaging/lifecycle update must update that file in the same change. Keep its
current capability baseline and dated history accurate, with source pointers,
actual validation, limits, and TokenX catch-up notes. Distinguish implemented,
built, and released changes. See [AGENTS.md](AGENTS.md) for the shared convention.

## NEVER kill the running Kobashi process

**Kobashi is the user's live connection to the AI they are talking to right now — including this session.** Killing it cuts the conversation mid-flight. There is no "quick restart"; the user is left with a dead client and no way to tell you so.

Do not run any of these, in any form:

- `pkill -f kobashi` / `pkill -f Kobashi.app` / `pkill -f kobashi-arm64`
- `killall Kobashi`
- `kill <pid>` against a kobashi or Kobashi.app process
- `launchctl kickstart -k` on anything kobashi-related

This holds even when it seems obviously necessary — installing a new build, freeing port 18921/18923, "just for a second". It is never worth it. **Ask the user to restart it themselves**, then wait.

The same applies to Claude Desktop (`/Applications/Claude.app`) when it is the surface the user is talking through.

### If a task seems to require a restart

Do the part that doesn't, then stop and hand off:

> The new Mac builds are `dist/Kobashi-macOS-arm64.zip` for Apple Silicon and
> `dist/Kobashi-macOS-x64.zip` for Intel. Quit Kobashi from its menu, extract the
> matching ZIP outside the synced checkout, replace `/Applications/Kobashi.app`,
> and relaunch.

Editing files, building, and verifying logic against a copy are all fine — none of that needs the process down.

## Ports

- `18921` — Codex bridge (`~/.codex/config.toml` → `model_providers.kobashi`)
- `18923` — Claude gateway (`~/.claude/settings.json`, Claude Desktop managed-config)
- `18924` — Grok gateway (managed profile, local gateway key)
- `18922` — authenticated native window control API

Client configuration is written at startup and restored on exit. A port showing
as busy is normal operation, not a stale process to clean up. Isolated tests use
temporary homes and unused ports; `--home` also isolates user-environment writes.

## Config injection

`App.injectCodex()` / `App.injectClaude()` inject; `App.restoreCodex()` /
`App.restoreClaude()` undo. Claude Desktop has a separate ownership journal.

`restoreConfig()` in `internal/bridge/toml.go` exists because an old restore path
deleted the user's entire `config.toml` without a backup. Keep restore surgical:
remove only managed provider fields and marked `kobashi_image` MCP, preserve
user-owned configuration and runtime edits, and never delete the config file.
Native ChatGPT login is the default; only the exact legacy placeholder is migrated,
and its recovery backup is kept. `codex-native-auth.json` remains an explicit legacy
compatibility preference. Do not forward the client's account credentials upstream.

## Session state

`~/.kobashi/session.json` (holds `github_token` — chmod 600).

Migrated from legacy `~/.codex/ccb-session.json` by `App.initialize()`; do not put
Kobashi state back in the client directory. Preserve persisted Grok toggle/revision
and gateway key paths across the Node-to-native upgrade.

## Build

```bash
go test -race ./...
go run ./cmd/build -test-mac       # isolated Cocoa tests
go run ./cmd/build -target darwin  # builds Apple Silicon and Intel ZIPs
go run ./cmd/build -target windows # Go + native PE resources → dist/Kobashi.exe
go run ./cmd/build -target darwin -arch arm64 # Apple Silicon-only ZIP
go run ./cmd/build -target darwin -arch amd64 # Intel-only ZIP
```

Go 1.26 and macOS 12+ are required for the native app; a macOS host with Xcode
Command Line Tools is required for Cocoa builds. Windows targets Windows 10/11 x64.
Version comes from `package.json` only. `cmd/build` stages sources and compiler
caches in a unique local temporary directory outside OneDrive, injects version
through linker flags, and removes the workspace on success or failure. It compares
source hashes before publication and rejects a build if source changed meanwhile.

Only finished `Kobashi-macOS-arm64.zip`, `Kobashi-macOS-x64.zip`, `Kobashi.exe`
and `SHA256SUMS.txt` go in `dist`;
provenance goes in ignored `output`. Keep compiler output, `.app` bundles and
intermediate binaries outside the synced checkout. `KOBASHI_BUILD_TMPDIR` may select
another local scratch directory outside OneDrive and the checkout. Do not bypass
staging. macOS uses `ditto`, followed by extraction, every executable's mode (755)
and selected architecture checks, full signature verification, and a no-side-effect runtime
`--self-test`. Windows cross-builds validate x64 GUI PE and resources; Windows-host
builds also execute `--self-test`. Only host-matching architectures are executed;
Intel cross-builds on Apple Silicon are recorded as statically verified. macOS
packages stay architecture-specific. Cross-compilation is not visual Windows testing.

For visual work, compare against `assets/ui.html` using the isolated renderers in
`macos/tests/visual-check.cjs`, not just an approximate recollection. Keep synthetic
state, viewport, theme, animation phase and sRGB color space consistent. This test
uses WebKit only as the historical reference renderer; the app remains native.
Dock composition must preserve the source artwork's aspect ratio and established
padding/optical offset; `scripts/verify-native-icon-parity.sh` compares the old
Pillow/sips reference with the native build tool.

Extract installation archives outside the repository: `open -a Kobashi` matches by bundle id and can launch an unpacked build copy instead of the installed app.
