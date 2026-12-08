//go:build windows

package desktop

import "testing"

func TestHighContrastSceneRetainsSystemColors(t *testing.T) {
	w := &Window{dpi: 96, view: "connected", highContrast: true, noTransitions: true, palette: themePalette(false, true), status: map[string]any{"claudeEnabled": true, "codexEnabled": true, "grokEnabled": true, "workbuddyEnabled": true}, settings: map[string]any{}}
	w.rebuildSurface()
	for _, point := range [][2]int{{200, 50}, {200, 150}, {200, 240}, {200, 320}, {200, 400}, {200, 500}, {200, 580}} {
		if got := visualRGB(w.surface.NRGBAAt(point[0], point[1])); got != w.palette.background {
			t.Errorf("high contrast scene used CSS colors at %v: %06x instead of %06x", point, got, w.palette.background)
		}
	}
	if got := visualRGB(w.surface.NRGBAAt(32, 247)); got != w.palette.text {
		t.Errorf("system foreground border lost: %06x != %06x", got, w.palette.text)
	}
}
