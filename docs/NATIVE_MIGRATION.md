# Native migration

The native implementation targets the behavior of **Kobashi v2.4.3**, source
baseline `52b60cc`. The existing JavaScript implementation remains a development
reference during migration; it is not part of the native application's runtime.

The current native source and public release is **3.1.3**. Release status and
artifact verification are recorded in the feature ledger.
Go 1.26 requires macOS 12 or newer on Apple Silicon. Windows remains Windows
10/11 x64. Kobashi 3.0.0 is the final Intel-compatible release. Older macOS
systems can continue using the released Node-based v2.4.3; native feature parity
does not imply identical minimum operating-system support.

## Architecture

- `internal/bridge`: shared Go core for account state, upstream transport,
  Codex/Claude/Grok protocols, model capabilities and configuration ownership.
- `internal/imagemcp`: standalone stdio image tool, using only the loopback image
  gateway. It neither reads account credentials nor starts the desktop bridge.
- `macos`: Apple Silicon Cocoa controls rendered by Swift, with a Go service child owned by its
  parent input pipe. No WebKit or JavaScript runtime.
- `internal/desktop`: Win32 controls and Windows lifecycle, linked into the Go
  executable. No browser or WebView dependency.
- `cmd/build`: staged, reproducible-source packaging of macOS and Windows
  artifacts. Build intermediates remain outside the source and cloud folders.

The cross-target change policy lives in [AGENTS.md](../AGENTS.md): UI and core
functionality are maintained together for Windows x64 and macOS Apple Silicon,
even when artifacts must be built on different hosts. The intended appearance,
navigation, bridge controls and product semantics come from the current UI;
native system fonts and focus rings may render differently.

The beta.1 UI approximated several original CSS values and therefore did not meet
visual parity. Beta.2 uses an isolated WebKit renderer of the retained HTML as the
reference for native dimensions, compositing and effects. The native application
does not use that renderer. `scripts/compare-native-ui.py` normalizes image ICC
profiles to sRGB before generating pixel differences and side-by-side previews;
numeric image similarity alone is not an interaction or platform correctness test.

Beta.3 separates process-listening readiness from saved-session readiness. Native
windows stay on a neutral starting screen while `ready=false`, then choose the
connected or signed-out screen from the first known local state. Status reads never
wait for remote quota refresh. Cocoa static labels use a single `NSView` drawing
path so AppKit cannot overlay a selectable field editor on custom text. Requested
Quit completes without modal child-exit alerts; unexpected exits remain visible
inside the window and detailed cleanup failures remain in the native log.

Mac packaging produces one Apple Silicon app and `Kobashi-macOS.zip`. Intel and
Universal packages described below are historical.
Dock icon generation preserves the source's 804×1024 proportions, thumbnailing to
518×660 inside the original 1024 composition instead of stretching it to a square.

## Baseline and review

PR #5 (`6b9ddf3`) supplied an initial Go and native-control reference. Its old
behavior is not the migration's specification. In particular, its startup defaults,
Codex account recovery, two-card layout and service-tier fallback must not replace
the current product's behavior. Reusable portions are reviewed and updated against
the feature ledger and current source.

`scripts/refresh-native-parity.cjs` evaluates stored fixture inputs against the
preserved JavaScript functions. Its output includes source hashes. These fixtures
are development tests, not a production Node dependency. New capabilities also need
mock HTTP and filesystem tests; the older fixture set alone is insufficient.

The checked-in oracle sets currently contain 127 baseline cases, 85 Codex/Fast
cases and 88 Claude/Grok/WebSearch cases. `scripts/codex-parity-fixtures.js`
generates the Codex set; `node scripts/service-parity-fixtures.cjs --check`
recomputes and checks the service set without changing files (`--write` is an
explicit regeneration). These checks use synthetic inputs and pure reference
modules, never a running bridge or a real upstream account.

| Capability | Native implementation / acceptance area |
| --- | --- |
| KB-001 | GitHub device/token login, actual usage counters, TLS and proxy behavior |
| KB-002 | Account-scoped model discovery, startup probes, Ultra and catalog lifecycle |
| KB-003 | Request repair, exact retries, SSE identity and interruption |
| KB-004 | Native account preservation, explicit legacy preference, surgical config restore |
| KB-005 | Claude protocol routes, model aliases, effort and Desktop managed config |
| KB-006 | Copilot-hosted WebSearch and result citations |
| KB-007 | Grok gateway, persisted toggle/revision, native macOS profile and identity-verified isolated Windows Grok Build profile |
| KB-008 | Five desktop launch actions, window reuse and constrained local control |
| KB-009 | Compact five-row panel, 400×456 fully opaque Cocoa/Win32 content, usage, icon hover, row-local failures and About metadata |
| KB-010 | Native windows, close/reopen, graceful quit, isolated builds and package checks |
| KB-011 | Verified exact Fast sibling routes, hidden Fast endpoints and response aliases |
| KB-012 | Image discovery/gateway, local MCP, cancellation, limits and original bytes |
| KB-014 | Antigravity Enterprise Gateway, Copilot Gemini models, native login preservation, GenAI/Chat compatibility, hosted Web Search and client tools |
| KB-015 | Domestic WorkBuddy plus international WorkBuddy AI additive models, native Responses, personal Remote coexistence and multi-profile owned restore |

## Validation boundaries

Use temporary homes, unused loopback ports, synthetic credentials and mock upstreams
for automated checks. `--home` isolates client configuration and user-environment
changes; `--port-offset` gives the five listeners separate ports. A normal native
launch uses the production ports and must only be performed after the user quits
the currently installed application.

Record source parity, tests actually run, built artifact sizes, macOS visual checks
and Windows execution separately. Cross-compilation proves that the Windows program
builds; it does not demonstrate its on-screen behavior. No installation or public
release is implied by an experimental branch or a successful build.

The initial migration passed the full Go race suite, `go vet`, all three oracle
sets, isolated Cocoa interaction/lifecycle checks, and an installed-Codex probe
using a temporary account home and mock upstream. The latter also verifies that
the compiled Go image MCP starts and reaches `ready`. The original v3.0.0 Windows
release was cross-built and statically checked only.

The 2026-12-07 Windows follow-up was built on Windows amd64 and passed the full Go
race suite, `go vet`, native package self-test, and isolated Win32 drawing, DPI,
window/tray lifecycle and bridge-menu tests. Drawing regressions also activate
the same Common Controls v6 manifest as the packaged EXE. Interactive synthetic
state checks cover theme changes, gray-but-clickable bridge menu items, dashboard
state synchronization and Quit. Real-account client/launcher end-to-end acceptance
remains separate. Cocoa/WebKit comparison was not rerun on the Windows host, and
the Mac packages were not rebuilt. See the feature ledger for the local candidate,
source entry points, benchmark scope and artifact checksum; it is not a new public
release.

## Candidate artifacts

The Antigravity source addition implements the shared bridge and both supported
native UIs. Windows native checks and an
official agy 1.5.25 CLI in an isolated home cover model discovery, streaming and
real file/image tool round trips against mock Copilot responses. Native Google
credentials and the installed personal profile are untouched. Kobashi launches a
second Electron `--user-data-dir` with a separate HOME and `.gemini` for Enterprise
Gateway; both Desktop profiles were run together on Windows. The previous
conversation-API and CLI checks did not verify an answer from Desktop's main
composer. On Windows, Desktop 2.38.0 using the beta.4 gateway receives a
visible assistant reply from real Copilot Gemini 4 Neon Medium with all 18
built-in tools declared. A missing root `properties` map on the zero-argument
tool had caused HTTP 400. See the latest KB-014 entry for the controlled
comparison, platform validation and artifact.
Beta.5 makes GenAI the managed-profile default and adapts the `googleSearch`
utility request issued by Antigravity's client-side `search_web` through a
Copilot Responses hosted-search route. The selected Neon model still performs
the main turn and final answer; only its separate search utility uses the helper.
The Windows Desktop acceptance shows the native `Explored` search step, a
clickable `go.dev` source and the cited Neon answer.
Mac Go compile-only checks do not replace Cocoa execution or Mac packaging. See
the latest KB-014 ledger entry for the current candidate artifact and remaining
host-specific validation. The measurements below are historical migration builds.

The beta.3 packages share an identical 117-file native source manifest:

| Candidate | Download/file bytes | Extracted application bytes |
| --- | ---: | ---: |
| macOS ARM64 | 3,537,379 | 8,430,473 |
| macOS Intel | 3,904,238 | 9,114,357 |
| macOS Universal | 7,255,237 | 17,357,963 |
| Windows x64 EXE | 8,819,712 | Same EXE |

Both single-architecture Mac applications are below 10 MB without feature removal.
Every Mac archive was independently extracted and checked for architecture,
permissions, resources and full ad-hoc signature. ARM64 self-test and image MCP
handshake were executed. Intel and Windows were statically verified only. See the
feature ledger for hashes and the visual-parity document for comparison methods.

### Previous beta.2 measurement

The beta.2 ARM64/Intel/Universal/Windows candidates were 3,523,390 / 3,890,098 /
7,227,498 / 8,815,104 bytes respectively. Their extracted Mac applications were
8,394,825 / 9,066,293 / 17,268,923 bytes. They remain historical local candidates,
not released versions.

### Previous beta.1 measurement

The 3.0.0-beta.1 local build produced a 7,181,375-byte universal macOS ZIP and an
8,713,216-byte Windows x64 EXE. Their 96-file source manifests match exactly.
The extracted macOS application is 17,098,263 bytes, includes two native Go cores
and a universal Cocoa launcher, and passes permission, architecture and ad-hoc
signature checks. The arm64 core's self-test and image MCP handshake were run.
Windows was cross-compiled and its PE resources were checked; it was not executed.
These are local candidate artifacts, not an installed or public release.
