package assets

import (
	"bytes"
	"crypto/sha256"
	"fmt"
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

func TestPinnedLobeHubWorkBuddyAndMicrosoftArtwork(t *testing.T) {
	for name, data := range map[string]struct {
		data []byte
		hash string
	}{
		"workbuddy":      {WorkBuddy, "457e38549501909975f71430cfba26953e3eed1b4a0e8e44075b6262ccb61ce8"},
		"workbuddy-menu": {WorkBuddyMenu, "f13dba04a7e75d4a891787f510ea562db030727c39bcdd6d1d2c035e6626b3e0"},
	} {
		if got := fmt.Sprintf("%x", sha256.Sum256(data.data)); got != data.hash {
			t.Fatalf("%s artwork digest changed: %s", name, got)
		}
		image, err := png.Decode(bytes.NewReader(data.data))
		if err != nil {
			t.Fatal(name, err)
		}
		if image.Bounds().Dx() != 640 || image.Bounds().Dy() != 640 {
			t.Fatal("unexpected artwork dimensions", name, image.Bounds())
		}
	}

	image, err := png.Decode(bytes.NewReader(WorkBuddy))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, edge := image.At(1, 320).RGBA()
	_, _, _, center := image.At(320, 320).RGBA()
	if edge < 0xf000 || center < 0xf000 {
		t.Fatal("full-bleed WorkBuddy artwork lost visible coverage", edge, center)
	}
}
