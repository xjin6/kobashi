//go:build windows

package desktop

import "testing"

func TestMenuArtworkUsesCodexOutlineAndGrokOpticalSize(t *testing.T) {
	if menuArtworkSize("menu-grok") != 18 || menuArtworkSize("menu-codex") != 16 || menuArtworkSize("codex-menu") != 16 {
		t.Fatal("unexpected provider menu optical sizing")
	}
	for _, row := range trayBridges {
		if row.id == idCodex && row.artwork != "codex-menu" {
			t.Fatal("Codex menu did not select its hollow template", row)
		}
		if row.id == idGrok && row.artwork != "menu-grok" {
			t.Fatal("Grok menu did not retain the official glyph", row)
		}
		if row.id == idWorkBuddy && row.artwork != "workbuddy-menu" {
			t.Fatal("WorkBuddy menu did not retain its official icon mask", row)
		}
	}
}

func TestMenuArtworkRasterKeepsCodexHoleAndEnlargesGrok(t *testing.T) {
	w := &Window{}
	if err := w.loadArtwork(); err != nil {
		t.Fatal(err)
	}
	codex := w.artworkAt("codex-menu", 16)
	if codex.NRGBAAt(8, 8).A > 64 {
		t.Fatal("Codex menu center was filled during raster scaling")
	}
	ink := 0
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if codex.NRGBAAt(x, y).A > 64 {
				ink++
			}
		}
	}
	if ink < 40 || ink > 160 {
		t.Fatal("Codex menu outline or terminal marks have unexpected weight", ink)
	}
	grok := w.artworkAt("menu-grok", menuArtworkSize("menu-grok"))
	if grok.Bounds().Dx() != 18 || grok.Bounds().Dy() != 18 {
		t.Fatal("Grok menu artwork did not receive its optical size", grok.Bounds())
	}
	workbuddy := w.artworkAt("workbuddy-menu", menuArtworkSize("workbuddy-menu"))
	if workbuddy.Bounds().Dx() != 16 || workbuddy.Bounds().Dy() != 16 || workbuddy.NRGBAAt(8, 8).A < 64 {
		t.Fatal("WorkBuddy menu artwork lost its official visible mask", workbuddy.Bounds())
	}
}
