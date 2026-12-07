// Package winicon provides the Windows shell artwork used by both the PE
// resources and the live taskbar/tray. It has no effect on macOS Dock artwork.
package winicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Render draws the existing kobashi.svg stroke with its original 298:380
// aspect ratio, fitted to a full-size Windows rounded tile. Supersampling
// gives even the 16/20/24-pixel shell icons proper fractional edge coverage.
func Render(size int) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 4
	segment := func(x, y, ax, ay, bx, by float64) float64 {
		dx, dy := bx-ax, by-ay
		t := max(0, min(1, ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
		return math.Hypot(x-ax-t*dx, y-ay-t*dy)
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px, py := (float64(x)+(float64(sx)+.5)/samples)/float64(size), (float64(y)+(float64(sy)+.5)/samples)/float64(size)
					qx, qy := math.Abs(px-.5)-.28, math.Abs(py-.5)-.28
					if math.Hypot(max(qx, 0), max(qy, 0))+min(max(qx, qy), 0)-.22 > 0 {
						continue
					}
					red, green, blue := 255.0, 255.0, 255.0
					// The mark is 68% of tile height, preserving the source stroke
					// geometry and a small optical shift toward its open side.
					xv, yv := (px-.48)*380/.68+249, (py-.5)*380/.68+256
					if min(segment(xv, yv, 144, 256, 368, 96), segment(xv, yv, 144, 256, 368, 416)) <= 30 {
						t := max(0, min(1, ((xv-100)*298+(yv-66)*380)/(298*298+380*380)))
						red, green, blue = 88+(163-88)*t, 166+(113-166)*t, 255+(247-255)*t
					}
					r += red
					g += green
					b += blue
					a++
				}
			}
			if a > 0 {
				im.SetNRGBA(x, y, color.NRGBA{uint8(math.Round(r / a)), uint8(math.Round(g / a)), uint8(math.Round(b / a)), uint8(math.Round(a * 255 / (samples * samples)))})
			}
		}
	}
	return im
}

func PNG(size int) ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, Render(size))
	return out.Bytes(), err
}

func ICO() ([]byte, error) {
	sizes := []int{16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256}
	out := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], uint16(len(sizes)))
	for i, size := range sizes {
		data, err := PNG(size)
		if err != nil {
			return nil, err
		}
		entry := out[6+i*16 : 6+(i+1)*16]
		entry[0], entry[1] = byte(size), byte(size)
		binary.LittleEndian.PutUint16(entry[4:], 1)
		binary.LittleEndian.PutUint16(entry[6:], 32)
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(data)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(out)))
		out = append(out, data...)
	}
	return out, nil
}
