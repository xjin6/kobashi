package winicon

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestWindowsIconFramesHaveShellSizesAndAntialiasedFullTile(t *testing.T) {
	data, err := ICO()
	if err != nil {
		t.Fatal(err)
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	found := map[int]bool{}
	for i := 0; i < count; i++ {
		entry := data[6+16*i : 6+16*(i+1)]
		size := int(entry[0])
		if size == 0 {
			size = 256
		}
		length, offset := int(binary.LittleEndian.Uint32(entry[8:])), int(binary.LittleEndian.Uint32(entry[12:]))
		im, err := png.Decode(bytes.NewReader(data[offset : offset+length]))
		if err != nil {
			t.Fatal(err)
		}
		if im.Bounds().Dx() != size || im.Bounds().Dy() != size {
			t.Fatal("wrong frame dimensions", size)
		}
		partial, opaque := 0, 0
		left, top, right, bottom := size, size, -1, -1
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				_, _, _, a := im.At(x, y).RGBA()
				if a > 0 {
					left = min(left, x)
					top = min(top, y)
					right = max(right, x)
					bottom = max(bottom, y)
				}
				if a > 0 && a < 65535 {
					partial++
				}
				if a == 65535 {
					opaque++
				}
			}
		}
		if partial == 0 || opaque < size*size/2 {
			t.Fatal("icon lacks alpha edge coverage or full tile", size)
		}
		if float64(right-left+1) < .9*float64(size) || float64(bottom-top+1) < .9*float64(size) {
			t.Fatal("icon artwork is undersized", size)
		}
		found[size] = true
	}
	for _, size := range []int{16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256} {
		if !found[size] {
			t.Error("missing shell DPI frame", size)
		}
	}
}
