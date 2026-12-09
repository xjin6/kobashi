# Native visual parity

The v2.4.3 `assets/ui.html` is the visual specification. Native beta.1 preserved
the screens and actions but approximated several dimensions, colors and effects;
it did not establish visual equivalence. Beta.2 corrects those differences.

For the unreleased 3.1.2 compact composition, the native screen uses a 400×456
viewport. The retained HTML remains the historical style baseline;
`visual-reference.swift` composes Antigravity and WorkBuddy, then applies the
reviewed compact geometry: a fixed 336×93 account card, one continuous five-row
platform panel with 52-point rows and 31 points of bottom breathing room. The former
Dither Crossing and both of its feather layers are absent. The main-window
subtitle and metadata footer are absent; version, date and developer metadata live
in About. Historical beta.2 and 3.1.1 image-error measurements below describe the
former 400×576 and 400×736 compositions, not the current compact screen. This Mac
comparison is rerun after each visual change.

The 2026-12-09 WorkBuddy follow-up pins LobeHub 2.13.0's full-canvas green
`dark/workbuddy-color.png` as bundled `assets/workbuddy.png` inside the 32×32
launcher's one-pixel ring (`1,1,30,30`), and pins the upstream monochrome
`dark/workbuddy.png` separately as bundled `assets/workbuddy-menu.png` for
template menus. This keeps the
shared hover border and blue glow visible instead of painting over them. The
reference renderer and both native renderers use the same split instead of
deriving a menu mask from the color icon. On the updated 20-pair run, connected
dark/light MAE was **0.519 / 0.676** of 255 and the dedicated WorkBuddy-hover
pair was **0.516 / 0.679**; every pair remained above **98.26%** of pixels within
8 levels. These numbers describe raster similarity only, not functional correctness.

The previous no-Dither 400×438 compact 20-pair run produced connected dark/light MAE of
**3.108 / 3.944** and **95.89% / 94.74%** of pixels within 8 levels. Both screenshot
renderers deliberately force the solid accessibility fallback so their backdrop
is deterministic; the real Cocoa material and its Reduce Transparency fallback
are covered by the lifecycle harness instead. The remaining raster difference is
native font/control/background compositing versus WebKit. Manual review confirmed
the same 400×438 geometry, five rows, account card, status placement and empty
bottom margin; the metric is not treated as proof of interaction behavior. The
400×456 packaging workflow reruns the same 20-pair comparison rather than carrying
these pre-inset numbers forward as current evidence.
The 400×456 comparison and the full Cocoa lifecycle suite passed on the macOS 26
Apple Silicon runner in workflow run 48263666760; this establishes the updated
geometry/reference check without re-labeling the older 400×438 numeric metrics.
Windows intentionally no longer participates in the material comparison: its
production canvas and primary surfaces are fully opaque theme colors with no
Mica, DWM frame extension, AlphaBlend, radial backdrop or simulated blur.

## Reproducible evidence

```bash
node macos/tests/visual-check.cjs
python3 scripts/compare-native-ui.py output/visual-parity
bash scripts/verify-native-icon-parity.sh
node scripts/theme-icon-assets.cjs --check
```

The isolated WebKit renderer loads only the retained HTML and synthetic data. The
Cocoa renderer exercises the production views with a synthetic delegate. Neither
starts the bridge, reads credentials, or changes client settings. WebKit, Node and
Pillow are development tools here and are not packaged in the native app.

Use the same 400×456 viewport, 800×912 raster, synthetic account/usage/bridge
state, build label, theme and animation time for each pair. PNG ICC profiles must
be converted to sRGB before comparison: AppKit can capture in the monitor's color
space while WebKit captures sRGB. Comparing the encoded RGB samples without that
conversion produces false color differences.

The comparison helper saves labelled side-by-side previews, raw difference images
and per-image pixel metrics. Review the images as well as the numbers; low average
error cannot prove that a button works or that a small but important defect is
absent. Windows uses the same documented dimensions, colors, drawing functions and
assets, but its final font rendering and OS interaction still require Windows
execution. A cross-build is not a Windows screenshot test.

The final beta.2 check covered 18 paired light/dark states. On the connected page,
mean absolute RGB-channel error (0–255, after sRGB normalization) fell from
15.544/16.030 in beta.1 to 0.517/0.656 in beta.2 (dark/light). This does not mean
the renderers are pixel-identical; text edges and blur kernels retain small native
rasterization differences. Cocoa mouse, keyboard-focus, state, feedback, animation
and lifecycle harnesses also passed separately from the screenshot comparison.

## Specific corrections

| Area | Retained specification |
| --- | --- |
| Background | macOS retains the reviewed radial/material composition; Windows uses one opaque theme canvas and opaque primary surfaces, without blur or glass simulation |
| Header | 28×28 original vector mark, 20 px bold gradient title and theme button at y=19; no main-window subtitle |
| Account card | y=60; fixed 336×93 with independent badge and disconnect border colors |
| Platform list | One continuous panel at y=165; five 52-point rows, weak theme-aware dividers and no scrollbar |
| Launcher | Original 32×32 tile, independent launch action, blue hover glow and theme-specific border |
| Switch | Original 44×24 target; 18 px knob, 0.3 s motion/color transition and active glow |
| Status | Active/Paused plus launcher Opening/Open failed/Restart required in the affected row; active glow and pulse |
| Quota | Bold used value, normal total, gradient fill and original tiny-value rule |
| Metadata | Removed from the main window; semantic version, date, developer and optional Core difference are in About |
| Bottom | No Dither, feather or footer; the platform panel ends at y=425 with 31 points of clear shell below, matching the 32-point side inset optically |
| Material | macOS uses the under-window visual effect with 86–94% tints and an accessibility solid fallback; Windows deliberately has no material/transparency path |
| Theme icons | Exact sun/moon SVG paths extracted from the HTML, rendered as shared alpha assets |
| Dock icon | 804×1024 source fitted to 518×660, original optical offset and white rounded backing |

Animations must stop when hidden or when motion is reduced. All-paused stops the
status pulse ticker; any switch transition already in progress can finish before
its timer stops. Press scaling applies to the original `.btn` controls, not to every
native button. Keyboard focus remains visible, while mouse activation does not
add an unrelated persistent focus outline.

The Dock comparison reproduces the old Pillow thumbnail/composition followed by
`sips`. The native build now creates the same 1024 master geometry before resizing;
the old native square stretch was a bug, not a platform-dependent style choice.

## Size comparisons

Compare the same scope: a compressed ZIP is a download, an extracted `.app` is a
bundle, and a Windows EXE is already an executable. The current Apple Silicon Mac
app includes one arm64 core and its matching Cocoa launcher without removing any
bridge features. Historical Universal/Intel measurements remain historical.
Each build records architecture, compressed/file bytes, extracted bytes and
which runtime self-tests were actually executed.
