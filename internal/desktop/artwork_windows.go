//go:build windows

package desktop

import (
	"image"
	"image/color"
	"math"
)

type artworkKey struct {
	name string
	size int
}

func (w *Window) artworkAt(name string, size int) *image.NRGBA {
	key := artworkKey{name, size}
	if cached := w.scaledArtwork[key]; cached != nil {
		return cached
	}
	if w.scaledArtwork == nil {
		w.scaledArtwork = map[artworkKey]*image.NRGBA{}
	}
	source := w.artwork[name]
	result := image.NewNRGBA(image.Rect(0, 0, size, size))
	if source == nil || size <= 0 {
		return result
	}
	bounds := source.Bounds()
	// Area sampling in premultiplied alpha keeps small logos antialiased and
	// avoids dark fringes from transparent source pixels. The cache is bounded
	// by the handful of native icon sizes used at the current display DPIs.
	sx, sy := float64(bounds.Dx())/float64(size), float64(bounds.Dy())/float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			left, top, right, bottom := float64(x)*sx, float64(y)*sy, float64(x+1)*sx, float64(y+1)*sy
			var red, green, blue, alpha float64
			for row := int(top); row < int(math.Ceil(bottom)); row++ {
				for col := int(left); col < int(math.Ceil(right)); col++ {
					weight := (min(right, float64(col+1)) - max(left, float64(col))) * (min(bottom, float64(row+1)) - max(top, float64(row)))
					r, g, b, a := source.At(bounds.Min.X+col, bounds.Min.Y+row).RGBA()
					red += float64(r) * weight
					green += float64(g) * weight
					blue += float64(b) * weight
					alpha += float64(a) * weight
				}
			}
			if alpha > 0 {
				result.SetNRGBA(x, y, color.NRGBA{uint8(math.Round(red / alpha * 255)), uint8(math.Round(green / alpha * 255)), uint8(math.Round(blue / alpha * 255)), uint8(math.Round(alpha / (sx * sy) / 257))})
			}
		}
	}
	w.scaledArtwork[key] = result
	return result
}
