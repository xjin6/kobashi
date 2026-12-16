# Kobashi — repository rules

## Single source of project rules

This file is the canonical repository instruction source for every coding agent,
including Codex and Claude Code. Read it before changing or running Kobashi.
All future project rules and changes to those rules belong here. Maintain this
as the only repository instruction entry point, without separate agent-specific
rule files. Other documents may explain architecture, specifications and
validation history, but must link here for working conventions.

Kobashi is a native local bridge that proxies inference for Codex, Claude Code,
Claude Desktop, Grok, Antigravity, standalone Gemini CLI, WorkBuddy and WorkBuddy AI.
The shared core is Go. macOS uses Cocoa/Swift and Windows uses Win32/Go.
Native packages contain no Node.js runtime, browser engine or HTML interface.
JavaScript files retained under `legacy/` are development references for the v2.4.3 migration
baseline. Use the current [feature ledger](docs/FEATURE_UPDATES.md) and that retained
behavior as the baseline; the historical native PR is reference material, not
the specification.

## Mandatory parity across both targets

Treat these as two supported targets of the same product:

| Target | Architecture | Implementation |
| --- | --- | --- |
| macOS — Apple Silicon | `darwin/arm64` | Shared Go core + Cocoa/Swift |
| Windows x64 | `windows/amd64` | Shared Go core + Win32/Go |

Every product change must preserve equivalent functionality and intended UI /
interaction behavior on both targets in the same source change. This
includes features, core functionality, bug fixes, text/assets, layout, controls,
model/protocol behavior, client integration, configuration ownership, compatibility,
window/tray lifecycle and packaging. Parity is not limited to UI changes.

- A bug reported on Windows or macOS still requires a two-target impact review.
  The reporting platform and the agent's current host do not narrow the product
  scope. Do not defer the other platform's implementation merely because its
  compiler or test host is unavailable locally.
- For UI changes, inspect both `macos/main.swift` and the relevant
  `internal/desktop` code, plus shared resources and contracts. Update both UI
  implementations wherever needed to provide the same feature and interaction.
  A shared Go edit does not automatically update Cocoa or Win32 controls.
- A platform-specific defect may need edits only in that platform's adapter or
  renderer when the other targets already satisfy the intended behavior. Verify
  that assessment, document why they need no source edit, and distinguish source
  inspection from actual execution. Do not make empty changes just to touch all
  platforms, or use this as a reason to leave a functionality gap unaddressed.
- Native mechanisms may differ (for example, Cocoa status menus and Win32 tray
  menus, system fonts or focus rings), while the product capability and intended
  behavior stay aligned. Existing platform gaps in the ledger remain explicit
  debt; they are not evidence of parity. When a touched capability cannot be
  aligned, report the exact limitation rather than presenting it as complete.

The compact native dashboard is fully opaque on both targets. Cocoa must not add
an `NSVisualEffectView` or behind-window material. Win32 must resolve design alpha
into final opaque pixels and must not add Mica, Acrylic, frame extension or a
layered whole-window alpha. Normal antialiasing, shadows, hover interpolation and
image alpha remain part of control rendering. A bridge toggle failure belongs on
the affected provider row with an accessible status on both targets.

Source synchronization and artifact production are separate obligations. Make
the required two-target source changes together; build on the appropriate hosts
afterward. Windows can cross-compile the Go core, but the complete macOS
app requires macOS and Xcode Command Line Tools. A missing Mac build host is a
pending build/validation item, not permission to omit the Mac implementation.

For each behavioral change, report source coverage, checks actually run, built
artifacts and release status separately for Apple Silicon and Windows.
Use the same reviewed source revision/snapshot for a coordinated release. Do not
describe a new Windows build alongside older Mac packages as a synchronized new
release. Compilation or a single-platform build does not prove two-target parity.

## NEVER stop or restart the user's running Kobashi

**Kobashi may be the user's live connection to the AI they are talking to right
now, including this chat.** Stopping it can cut the conversation mid-flight.
Never kill, stop, restart or replace the running instance to install a build,
free a port or perform a test. Ask the user to quit and relaunch it themselves
when they are ready.

Do not run commands such as these against the user's live instance:

- `pkill -f kobashi`, `pkill -f Kobashi.app`, `pkill -f kobashi-arm64`
- `killall Kobashi` or `kill <pid>` against Kobashi
- `launchctl kickstart -k` on anything Kobashi-related
- `Stop-Process` or `taskkill` against Kobashi on Windows

This also applies to Claude Desktop when it is the surface carrying the chat.
Editing source, building and verifying an isolated copy do not require stopping
the installed app. Tests must own their own temporary homes, synthetic keys,
mock servers, unused ports and test processes; clean up only those isolated
resources through their normal lifecycle.

If installing a new build needs a restart, finish the source, tests and packaging,
then hand off the exact artifact and manual replacement instructions. On macOS,
the user quits Kobashi, extracts the macOS ZIP outside
the synced checkout, replaces `/Applications/Kobashi.app`, and relaunches. On
Windows, the user quits from the tray, replaces their installed EXE with the
finished Windows artifact, and relaunches. Do not perform that restart for them.

## Ports and test isolation

- `18921` — Codex bridge (`~/.codex/config.toml` → `model_providers.kobashi`)
- `18923` — Claude gateway (`~/.claude/settings.json`, Claude Desktop managed config)
- `18924` — Grok gateway (managed profile, local gateway key)
- `18925` — Antigravity Enterprise Gateway (Chat Completions and GenAI, local key)
- `18926` — WorkBuddy / WorkBuddy AI Responses gateway (local key)
- `18922` — authenticated native window control API

Client configuration is written at startup and restored on exit. A busy port is
normal operation, not a stale process to clean up. Isolated runs use temporary
`--home` directories and unused `--port-offset` values; `--home` also isolates
user-environment writes. Never use live credentials or installed client settings
as automated test fixtures.

GitHub device-code startup may retry only a transient transport failure that
occurred before any HTTP response. Keep retries short, bounded and cancellable.
Do not replay OAuth polling or an HTTP response. TLS verification stays strict.
On Windows, prefer the system WinHTTP interpretation of the current user's
PAC/WPAD/static proxy for the actual target URL, then the machine proxy and the
legacy registry value. Never log proxy credentials.

## Configuration ownership and session state

`App.injectCodex()` / `App.injectClaude()` inject; `App.restoreCodex()` /
`App.restoreClaude()` undo. Claude Desktop has a separate ownership journal.

`restoreConfig()` in `internal/bridge/toml.go` exists because an old restore path
deleted the user's entire `config.toml` without a backup. Keep restore surgical:
remove only managed provider fields and ownership-proven `kobashi_image` MCP, preserve
user-owned configuration and runtime edits, and never delete the config file.
Native ChatGPT login is the default; only the exact legacy placeholder is migrated,
and its recovery backup is kept. `codex-native-auth.json` remains an explicit legacy
compatibility preference. Do not forward the client's account credentials upstream.

The managed image MCP uses a semantic `KOBASHI_IMAGE_OWNER` field because TOML
formatters can discard comments. Its helper is the same executable in
`--image-mcp` mode and must be bound to the injecting bridge PID so it exits
voluntarily with that bridge. Never enumerate or kill processes by the Kobashi
name. Legacy markerless ownership may be migrated only when executable, exact
single argument and both standard timeout fields all match the historical shape.

Session state lives in `~/.kobashi/session.json` and contains `github_token`.
Keep it private (`0600` on systems with Unix permission bits; Windows ACLs are a
separate mechanism). `App.initialize()` migrates the legacy
`~/.codex/ccb-session.json`; do not put Kobashi state back in the client directory.
Preserve persisted Grok toggle/revision and gateway key paths across upgrades.

On macOS, prefer the existing native `Grok.app` with its managed
`GROK_APP_HOME` / `GROK_HOME`. When it is absent, Grok Build.app 3.33.38
uses the Cursor private-inference contract. Before launching it, verify the
signed Anysphere bundle and executable, and match the sealed `product.json`
Grok branding, version and commit to the reviewed values in
`internal/bridge/grok_build_macos.go`. A machine-wide Cursor private-inference
policy takes precedence. To foreground a managed Mac window, verify its lock
PID, live socket ownership and exact executable before activation.
Windows Grok Build retains Cursor executable and AppUserModel identities. Verify
the executable metadata, Authenticode signer and bundled Grok branding on Windows.
For both Grok Build launchers, use Kobashi-owned user-data, extensions, HOME
and `CURSOR_PRIVATE_INFERENCE_CONFIG`. Pass the loopback key through the declared
`env_key` and keep it out of TOML. Never attach managed configuration to, reuse,
foreground or modify a personal Cursor/Grok Build profile.

Antigravity owns its Google login/keychain and personal conversations. The default
Antigravity profile must remain untouched. Kobashi writes `gateway` and `models`
only inside `~/.kobashi/antigravity-profile` and launches a distinct Electron
`--user-data-dir` with a managed HOME/USERPROFILE. This allows the normal personal
window and the Kobashi gateway window to coexist; the client cannot combine both
authentication modes in one window. A legacy `~/.kobashi/antigravity-config-state.json`
from beta.1 is only for surgically restoring the former global injection, and must
be retained when external edits prevent complete restoration. Never read, import,
replace or delete Google credentials. The managed client reads gateway settings at
startup, so tell the user when that managed window needs a manual quit/reopen.
The managed profile defaults to Antigravity's GenAI wire contract so tool-result
images, thinking parts and thought signatures survive. An explicit
`~/.kobashi/antigravity-wire.json` may select `openai` compatibility mode.
Antigravity's client-side `search_web` issues a separate hosted `googleSearch`
utility request; route that request through an eligible Copilot Responses
`web_search` model, validate source URLs, and return a cited summary to the
selected Gemini conversation. The helper does not replace or relabel the main
Neon model. Never fabricate search results or citations.
Built-in client tools, optional MCP tools and Google-account services are
different capability classes. Preserve all declared client tools. Do not claim
that a Copilot entitlement enables Antigravity Voice, plugin accounts or
Marketplace services; those remain owned by Antigravity's personal login.
For Antigravity Desktop acceptance, verify an assistant answer in the main
conversation after submission through the composer. Model lists, a sidebar
title, an echoed prompt, a CLI response or a mock do not prove this path works.
For search acceptance, also verify the visible native search step and a clickable
source link in the final answer.
Keep real-account acceptance separate from automated tests and within the
user-authorized request budget.

Standalone Gemini CLI shares the authenticated Antigravity GenAI endpoint.
Preserve the client-owned `read_file` result and its following inline media as one
tool result when forming Chat history. Keep its `google_web_search` utility
recognition scoped to the reviewed client version and request shape, verify the
selected account model and an eligible hosted search model, and send only the
search query to the helper. CLI integration must preserve the personal Gemini
profile. The client versions and exercised paths are recorded in the
[compatibility report](docs/NON_CODEX_COMPATIBILITY.md).

WorkBuddy and WorkBuddy AI own their personal logins, official models,
conversations, workspaces, plugins, MCP configuration, Remote Host state and
Electron data. Kobashi must not read, copy, replace or delete those stores. They
are separate products and profiles: the domestic client normally uses
`~/.workbuddy/models.json`; the international client normally uses
`~/.workbuddy-ai/models.json`. One Kobashi WorkBuddy toggle manages an additive
custom-model overlay in every installed or already-created supported profile,
without merging the profiles or adding another product row. Write only owned
model entries and use each client's native `openai-responses` contract so
instructions, input, tool calls and results, images, encrypted reasoning and SSE
events remain on that client's harness. Do not create a second Electron profile
or replace either product's official endpoint/authentication. Only a random
loopback gateway key belongs in WorkBuddy configuration; GitHub and Copilot
credentials remain in Kobashi.
WorkBuddy and WorkBuddy AI compatibility is independent of the release number.
Do not use an exact version, an allowed range, or a minimum/maximum version
to decide whether to configure or launch either edition. Use version and build
metadata only to locate the active runtime, detect a switch during an operation,
and identify a running copy or provide diagnostics. Windows requires a healthy
activation record and the matching edition's runtime under its safe, single
directory component. On macOS verify the bundle identity and executable.
An old profile or a leftover runtime alone never authorizes new writes.
Respect explicit restrictions from bundled custom-model metadata when present.
Missing optional metadata alone is not a reason to reject a valid installation.
An explicit config-dir override opts in to one profile only. Preserve recovery
evidence while the installer is switching files. Recheck discovery under the
locks and before launch. Changes to a version number alone must never remove
or replace the user's configuration or retire the overlay.
Windows uninstall-registry discovery may add an exact WorkBuddy or WorkBuddy AI
`InstallLocation` on another local drive only after applying that same active
version/runtime contract. Reject relative, UNC and device paths. The root,
activation record, `versions`, active version directory, launcher and runtime
must all be ordinary non-reparse entries. Fixed reviewed paths retain priority.

Keep the WorkBuddy-facing wire native Responses even when a permitted Google
Gemini/Neon model is Chat-only upstream. The internal Responses↔Chat façade must
preserve instructions, tools/results, images, reasoning opaque data and Gemini
thought signatures; use the account/epoch-scoped bounded history only to restore
metadata that WorkBuddy cannot replay. Do not expose a bare Chat custom model or
silently broaden this exception to unverified Chat-only vendors. A truncated Chat
stream must not synthesize `response.completed`. At the final WorkBuddy boundary,
remove only a non-numeric Copilot `cache_write_tokens_details` extension that the
client's strict usage schema rejects, retain standard usage totals/cache reads,
and supply missing `output_text.annotations: []`. Preserve the real upstream
vendor in model metadata; Kobashi ownership comes from the name suffix and semantic
owner field, not by replacing vendor identity. MAI/Microsoft uses an exact,
version-pinned HTTPS icon URL with recorded provenance; never use a mutable
`@latest` asset or attach account credentials to that request.
WorkBuddy's title service can inherit the selected conversation model while
requesting reasoning effort `none`. When the selected model advertises reasoning
but no `none`, map only that impossible value at the WorkBuddy boundary to its
lowest advertised effort. Keep other unsupported efforts as errors. Strict model
catalog refreshes may use short bounded retries for transient 408/5xx or interrupted
responses, but an expired catalog must never authorize inference after refresh
failure and permission denials must not be retried.
WorkBuddy's Responses adapter emits legal EasyInputMessage shorthand with no
top-level `type`; accept it only when `content` exists with string/array shape and
role is system/developer/user/assistant. Do not treat arbitrary untyped objects as
messages. The WorkBuddy color launcher occupies `(1,1,30,30)` inside the existing
32×32 tile so its one-pixel border, shared hover interpolation and blue glow remain
visible on Cocoa and Win32; the menu continues to use the separate template asset.
WorkBuddy renders custom labels as `name:id` and has no supported hide-ID field.
Owned entries therefore use the same stable friendly string for both client `id`
and `name`; the real Copilot ID lives in Kobashi's semantic model field and the
ownership journal route map. Keep the display alias colon-free, deterministic and
collision-safe, keep `relatedModels` on that alias, and map to the real ID only at
the gateway boundary. Responses/Chat response model fields must be mapped back to
the exact client ID used by the request. Continue accepting the prior raw IDs for
old conversations, while keeping reasoning envelopes/signature history bound to
the real upstream ID. A v1/v2→v3 migration must inherit each profile's encrypted
key, keep one stable route map across both editions, update only managed non-empty
allow-list IDs and preserve external edits.

Coordinate `models.json` updates with WorkBuddy's
`.models.json.workbuddy.lock`, retain array/object shape, unrelated models and
unknown fields, and never create an `availableModels` allow-list when it is absent
or empty. A pre-existing non-empty allow-list may gain or lose only exact
Kobashi-owned IDs. WorkBuddy may encrypt `apiKey` in place; ownership checks must
tolerate that field's envelope while treating changes to other applied fields as
an external-edit conflict. On conflict, preserve the entry and ownership journal
instead of overwriting or deleting it. Enterprise custom-model policy remains a
WorkBuddy entitlement and must not be bypassed. The model file is hot-loaded;
Kobashi never stops or restarts WorkBuddy to apply it.
When both editions are updated, acquire their locks in a deterministic order and
treat both model files plus the v3 journal as one logical transaction. A later
target or journal failure must restore the exact bytes written earlier in that
transaction. Keep the native Responses wire and reject incompatible model
file structures without rewriting them. Never downgrade to bare Chat.
Report the client versions actually exercised separately from version-independent
discovery. Cover future major, patch, build and downgrade scenarios on both targets.
Default and explicit target directories plus `models.json` must not be symlinks,
junctions or other redirected paths. Validate with `Lstat` and resolved-path
comparison before locking and again while locked; a journal's lexical path match
alone is not ownership evidence.

## Build and validation

```bash
go test -race ./...
go vet ./...
go run ./cmd/build -test-mac       # isolated Cocoa tests, on macOS
go run ./cmd/build -target darwin  # Apple Silicon → dist/Kobashi_Mac.zip
go run ./cmd/build -target windows # x64 GUI PE inside dist/Kobashi_Windows.zip
go run ./cmd/build -target darwin -arch arm64 # explicit Apple Silicon target
```

Go 1.26 and macOS 12+ are required for the native app; Cocoa builds require a
macOS host with Xcode Command Line Tools. Windows targets Windows 10/11 x64.
Version comes from `package.json` only and must be a stable
`MAJOR.MINOR.PATCH` value. Do not create alpha, beta, rc or other prerelease
versions or tags. Historical prerelease records remain factual history, but every
future build and release uses a stable version number. `cmd/build` stages sources
and compiler caches in a unique local temporary directory outside OneDrive, injects version
through linker flags, and removes the workspace on success or failure. It compares
source hashes before publication and rejects a build if source changed meanwhile.
Do not bypass staging.

Only finished `Kobashi_Mac.zip` and `Kobashi_Windows.zip` go in `dist`;
provenance goes in ignored `output`. `Kobashi_Windows.zip` contains exactly one
top-level `Kobashi.exe`. Keep compiler output, `.app` bundles, unpacked Windows
binaries and other intermediate files outside the synced checkout.
`KOBASHI_BUILD_TMPDIR` may select another local scratch directory outside OneDrive
and the checkout.
The paired packaging run replaces both canonical files already in `dist`; a
single-target run replaces its matching ZIP and preserves the other target. Do
not retain versioned installers, checksum manifests, `.old` files or prior-package
backups there. Atomic publication may use temporary backups in staging, but
remove them after success.

A GitHub Release uploads exactly these two ZIP assets. Do not upload a separate
checksum manifest. GitHub's displayed SHA-256 asset digests are the public
download checksums. Every tag-backed GitHub Release also shows automatic
`Source code (zip)` and `Source code (tar.gz)` links. Those links are generated
by GitHub and cannot be removed or renamed, so they are not counted as Kobashi
installer assets.

macOS uses `ditto`, followed by extraction, verification of every executable's
mode (755), Apple Silicon architecture, full bundle signature and a no-side-effect
runtime `--self-test`. Windows builds validate the unpacked x64 GUI PE and
resources before creating `Kobashi_Windows.zip`; Windows-host builds also execute
the unpacked `Kobashi.exe --self-test`. Packaging then verifies the ZIP contains
exactly that one top-level executable and that extraction preserves its bytes.
Only host-matching architectures are executed.

Keep inline PDF bytes on the native Messages and Responses document paths.
For a vision-capable Chat route, decode the bytes with `internal/pdfinput`,
preserve page order, and include ordinary images when enforcing the model's
image limit. Never open a client-supplied local path or fetch a document URL to
implement this conversion. macOS stages the arm64 Core Graphics renderer at
`Contents/Helpers/kobashi-pdf` and verifies its mode, architecture and signature
inside the extracted app. Windows uses the bundled script with the system
Windows PowerShell and Windows.Data.Pdf. Suppress PowerShell progress records so
stdout contains only the page count, and allow up to 60 seconds for Windows
first-use WinRT initialization. On each matching host, packaging checks
the two-page fixture with the native decoder. For renderer changes, use the
shared fixture to check the printed first page, scanned second page and their
colored features in the rendered coordinates.

Run the Go tests and appropriate isolated native checks for implementation changes.
Use the Windows native tests on a Windows host and the Cocoa checks on a Mac host.
Record unavailable host checks as pending. Report cross-build/static verification
separately from actual execution and visual/interaction checks on each target.
Do not report a full migration, parity verification or release solely from a
successful compilation. Documentation-only maintenance needs consistency and link
checks, not a new binary build or claims of fresh runtime validation.

For visual work, compare against `assets/ui.html` using the isolated renderers in
`macos/tests/visual-check.cjs`, not just an approximate recollection. Keep synthetic
state, viewport, theme, animation phase and sRGB color space consistent. This test
uses WebKit only as the historical reference renderer; the app remains native.
When that renderer is unavailable on the current host, record the missing Mac
comparison and perform the available native checks without claiming full visual
parity. Dock composition must preserve the source artwork's aspect ratio and
established padding/optical offset; `scripts/verify-native-icon-parity.sh` compares
the old Pillow/sips reference with the native build tool.

Extract installation archives outside the repository: `open -a Kobashi` matches
by bundle ID and can launch an unpacked build copy instead of the installed app.

## Keep the feature ledger current

[docs/FEATURE_UPDATES.md](docs/FEATURE_UPDATES.md) is the shared capability ledger for
Kobashi and downstream TokenX catch-up work. Read it before implementing a change.
It records capability baselines and history; project maintenance rules live here.

For every feature, user-visible fix, compatibility change, UI/layout adjustment,
or packaging/lifecycle update, update the ledger in the same change:

- Add a dated entry describing the trigger and resulting behavior, with relevant
  stable `KB-*` feature IDs, source files, validation actually performed, limits
  and conditions for taking effect.
- Update the current capability baseline when behavior changes. Explicitly record
  removals and replacements so downstream work does not copy obsolete behavior.
- State coverage for Apple Silicon and Windows, including targets that
  already had the intended behavior and any pending host-specific checks/builds.
- Distinguish source changes, tested behavior, built artifacts and released
  versions. Test files existing does not mean they were run. Do not call an
  unbuilt/unreleased change shipped.
- State what TokenX should compare or implement; do not assume its current state
  unless its source was checked. Keep existing history and stable feature IDs.

Documentation-only maintenance can update an existing entry instead of creating
a new feature. Do not record secrets, account identifiers or private local paths.
