package assets

import (
	"bytes"
	"image/png"
	"testing"
)

func TestCodexMenuTemplateKeepsOutlineAndTerminalMarks(t *testing.T) {
	image, err := png.Decode(bytes.NewReader(CodexMenu))
	if err != nil {
		t.Fatal(err)
	}
	if image.Bounds().Dx() != 300 || image.Bounds().Dy() != 300 {
		t.Fatal("unexpected Codex menu template dimensions", image.Bounds())
	}
	alpha := func(x, y int) uint32 {
		_, _, _, a := image.At(x, y).RGBA()
		return a
	}
	for _, point := range [][2]int{{150, 15}, {10, 150}, {110, 150}, {190, 180}} {
		if alpha(point[0], point[1]) < 0x8000 {
			t.Fatal("Codex menu outline or terminal mark is missing", point)
		}
	}
	for _, point := range [][2]int{{150, 150}, {150, 100}} {
		if alpha(point[0], point[1]) > 0x1000 {
			t.Fatal("Codex menu cloud interior is not hollow", point)
		}
	}
}
