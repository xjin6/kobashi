package desktop

// The CSS in assets/ui.html is the retained 2.4.3 visual contract. These
// platform-independent calculations reproduce its compositing and animation;
// Windows paints their pixels with native GDI and retains native controls.
import (
	"image"
	"image/color"
	"math"
	"sync"
)

type visualColor struct {
	RGB uint32
	A   float64
}
type visualRect struct{ X, Y, W, H float64 }
type dashboardColors struct {
	Base, Foreground, Muted, Accent, Secondary, Danger, Toggle, ToggleBorder, On, Dot, DotGray, BadgeText                                                 uint32
	Card, Panel, PanelBorder, Button, ButtonBorder, ButtonHover, HoverBorder, Code, CodeBorder, Tile, TileBorder, Badge, BadgeBorder, OnShadow, DotShadow visualColor
}

func dashboardTheme(dark bool) dashboardColors {
	if dark {
		return dashboardColors{
			Base: 0x0a0c10, Foreground: 0xe6edf3, Muted: 0x8b949e, Accent: 0x58a6ff, Secondary: 0xa371f7, Danger: 0xf85149, Toggle: 0x21262d, ToggleBorder: 0x30363d, On: 0x1f6feb, Dot: 0x58a6ff, DotGray: 0x484f58, BadgeText: 0x58a6ff,
			Card: visualColor{0x161b22, .85}, Panel: visualColor{0x21262d, .85}, PanelBorder: visualColor{0x30363d, .5}, Button: visualColor{0x21262d, .8}, ButtonBorder: visualColor{0x30363d, .8}, ButtonHover: visualColor{0x30363d, .8}, HoverBorder: visualColor{0x58a6ff, .3}, Code: visualColor{0x0d1117, .8}, CodeBorder: visualColor{0x30363d, .6}, Tile: visualColor{0x3c424a, .55}, TileBorder: visualColor{0x525860, .5}, Badge: visualColor{0x58a6ff, .1}, BadgeBorder: visualColor{0x58a6ff, .2}, OnShadow: visualColor{0x1f6feb, .25}, DotShadow: visualColor{0x58a6ff, .35},
		}
	}
	return dashboardColors{
		Base: 0xf0f4f0, Foreground: 0x1a2e1a, Muted: 0x5a6e5a, Accent: 0x15803d, Secondary: 0x0891b2, Danger: 0xdc2626, Toggle: 0xd1d5db, ToggleBorder: 0x9ca3af, On: 0x238636, Dot: 0x3fb950, DotGray: 0x9ca3af, BadgeText: 0x16a34a,
		Card: visualColor{0xffffff, .9}, Panel: visualColor{0xf0fdf4, .6}, PanelBorder: visualColor{0x2e8b57, .12}, Button: visualColor{0xffffff, .9}, ButtonBorder: visualColor{0x2e8b57, .25}, ButtonHover: visualColor{0xf0fdf4, .9}, HoverBorder: visualColor{0x22c55e, .5}, Code: visualColor{0xf0fdf4, .8}, CodeBorder: visualColor{0x2e8b57, .15}, Tile: visualColor{0xffffff, .9}, TileBorder: visualColor{0x2e8b57, .15}, Badge: visualColor{0x22c55e, .1}, BadgeBorder: visualColor{0x22c55e, .25}, OnShadow: visualColor{0x238636, .3}, DotShadow: visualColor{0x3fb950, .4},
	}
}
func visualMix(a, b uint32, t float64) uint32 {
	t = max(0, min(1, t))
	var rgb uint32
	for shift := uint(0); shift < 24; shift += 8 {
		rgb |= uint32(math.Round(float64((a>>shift)&255)*(1-t)+float64((b>>shift)&255)*t)) << shift
	}
	return rgb
}
func visualNRGBA(rgb uint32, a float64) color.NRGBA {
	return color.NRGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), uint8(math.Round(max(0, min(1, a)) * 255))}
}
func visualRGB(c color.NRGBA) uint32 { return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B) }
func visualOver(dst, src color.NRGBA) color.NRGBA {
	a := float64(src.A) / 255
	b := float64(dst.A) / 255
	out := a + b*(1-a)
	if out == 0 {
		return color.NRGBA{}
	}
	channel := func(x, y uint8) uint8 { return uint8(math.Round((float64(y)*a + float64(x)*b*(1-a)) / out)) }
	return color.NRGBA{channel(dst.R, src.R), channel(dst.G, src.G), channel(dst.B, src.B), uint8(math.Round(out * 255))}
}

func dashboardBackground(dark bool) *image.NRGBA {
	const width, height = 400, dashboardHeight
	theme := dashboardTheme(dark)
	layers := []struct {
		x, y, stop, alpha float64
		rgb               uint32
	}{{.5, .8, .5, .12, 0x8867ff}, {.8, .2, .5, .12, 0x3fb950}, {.2, .5, .6, .15, 0x58a6ff}}
	if !dark {
		layers = []struct {
			x, y, stop, alpha float64
			rgb               uint32
		}{{.5, .8, .5, .06, 0x4ade80}, {.8, .2, .5, .08, 0x10b981}, {.2, .5, .6, .1, 0x22c55e}}
	}
	raw := make([][3]float64, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			rgb := [3]float64{float64(theme.Base >> 16), float64((theme.Base >> 8) & 255), float64(theme.Base & 255)}
			for _, l := range layers {
				rx, ry := math.Max(l.x, 1-l.x)*width*math.Sqrt2, math.Max(l.y, 1-l.y)*height*math.Sqrt2
				d := math.Hypot((float64(x)+.5-l.x*width)/rx, (float64(y)+.5-l.y*height)/ry)
				alpha := l.alpha * max(0, 1-d/l.stop)
				for k, shift := range []uint{16, 8, 0} {
					rgb[k] = rgb[k]*(1-alpha) + float64((l.rgb>>shift)&255)*alpha
				}
			}
			raw[y*width+x] = rgb
		}
	}
	// backdrop-filter: blur(20px), evaluated once per theme at logical pixels.
	kernel := make([]float64, 121)
	sum := 0.0
	for i := range kernel {
		k := float64(i - 60)
		kernel[i] = math.Exp(-k * k / (2 * 20 * 20))
		sum += kernel[i]
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	horizontal := make([][3]float64, len(raw))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			for k, w := range kernel {
				v := raw[y*width+max(0, min(width-1, x+k-60))]
				for c := range v {
					horizontal[y*width+x][c] += v[c] * w
				}
			}
		}
	}
	output := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			rgb := [3]float64{}
			for k, w := range kernel {
				v := horizontal[max(0, min(height-1, y+k-60))*width+x]
				for c := range v {
					rgb[c] += v[c] * w
				}
			}
			for c, shift := range []uint{16, 8, 0} {
				rgb[c] = rgb[c]*(1-theme.Card.A) + float64((theme.Card.RGB>>shift)&255)*theme.Card.A
			}
			output.SetNRGBA(x, y, color.NRGBA{uint8(math.Round(rgb[0])), uint8(math.Round(rgb[1])), uint8(math.Round(rgb[2])), 255})
		}
	}
	return output
}

func dashboardPanelTop(index int, usage bool) float64 {
	y := 213.0 + 80*float64(index)
	if usage {
		y += 5
	}
	return y
}
func dashboardFooter(view string, usage bool) (host, canvas visualRect) {
	y, h, pad := 608.0, 82.0, 18.0
	if view == "connected" {
		y, h, pad = 601, 84, 20
		if usage {
			y += 5
		}
	}
	return visualRect{32, y, 336, h}, visualRect{32, y + pad, 336, 64}
}
func dashboardPulse(seconds float64) float64 {
	t := math.Mod(seconds, 2)
	if t < 0 {
		t += 2
	}
	if t <= 1 {
		return 1 - .5*dashboardBezier(t, .42, 0, .58, 1)
	}
	return .5 + .5*dashboardBezier(t-1, .42, 0, .58, 1)
}
func dashboardEase(t float64) float64 {
	return dashboardBezier(t, .25, .1, .25, 1)
}
func dashboardBezier(t, x1, y1, x2, y2 float64) float64 {
	// CSS ease: cubic-bezier(.25,.1,.25,1), inverted in x.
	t = max(0, min(1, t))
	lo, hi := 0.0, 1.0
	for i := 0; i < 24; i++ {
		u := (lo + hi) / 2
		x := 3*(1-u)*(1-u)*u*x1 + 3*(1-u)*u*u*x2 + u*u*u
		if x < t {
			lo = u
		} else {
			hi = u
		}
	}
	u := (lo + hi) / 2
	return 3*(1-u)*(1-u)*u*y1 + 3*(1-u)*u*u*y2 + u*u*u
}

var dashboardBayer = [64]int{0, 32, 8, 40, 2, 34, 10, 42, 48, 16, 56, 24, 50, 18, 58, 26, 12, 44, 4, 36, 14, 46, 6, 38, 60, 28, 52, 20, 62, 30, 54, 22, 3, 35, 11, 43, 1, 33, 9, 41, 51, 19, 59, 27, 49, 17, 57, 25, 15, 47, 7, 39, 13, 45, 5, 37, 63, 31, 55, 23, 61, 29, 53, 21}

type dashboardDot struct {
	X, Y  int
	RGB   uint32
	Alpha float64
}

func dashboardDither(dark, paused bool, seconds float64) []dashboardDot {
	theme := dashboardTheme(dark)
	dots := []dashboardDot{}
	for x := 1; x < 336; x += 4 {
		u := float64(x) / 336
		hue := float64(int(u*47)) / 47
		left, right, k := theme.Muted, theme.Accent, hue*2
		if hue >= .5 {
			left, right, k = theme.Accent, theme.Secondary, (hue-.5)*2
		}
		rgb := visualMix(left, right, k*k*(3-2*k))
		crest := 0.0
		if !paused {
			head := math.Mod(seconds*.16, 1.9) - .45
			crest = math.Exp(-math.Pow((u-head)*3.4, 2)) * .55
		}
		for y := 1; y < 64; y += 4 {
			d := (.10+u*.80)*(.35+.65*(float64(y)/64)) + crest
			if d <= .02 {
				continue
			}
			d = min(1, d)
			if d > (float64(dashboardBayer[((y/4)&7)*8+((x/4)&7)])+.5)/64 {
				dots = append(dots, dashboardDot{x, y, rgb, math.Round(float64(int(d*12))/12*1000) / 1000})
			}
		}
	}
	return dots
}
func dashboardFeather(theme dashboardColors, host visualRect, x, y float64) visualColor {
	u, v := (x-host.X)/host.W, (y-host.Y)/host.H
	vertical, horizontal := 0.0, 0.0
	if v < .26 {
		vertical = 1 - v/.26
	} else if v > .74 {
		vertical = (v - .74) / .26
	}
	if u < .10 {
		horizontal = 1 - u/.10
	} else if u > .94 {
		horizontal = (u - .94) / .06
	}
	a, b := theme.Card.A*max(0, min(1, vertical)), theme.Card.A*max(0, min(1, horizontal))
	return visualColor{theme.Card.RGB, a + b*(1-a)}
}

// Antialiased, alpha-composited rounded rectangles and CSS box-shadow masks.
// Rectangles use logical coordinates; rasterization happens at actual DPI.
func visualDistance(x, y float64, r visualRect, radius float64) float64 {
	radius = min(radius, min(r.W, r.H)/2)
	qx := math.Abs(x-r.X-r.W/2) - (r.W/2 - radius)
	qy := math.Abs(y-r.Y-r.H/2) - (r.H/2 - radius)
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - radius
}
func visualPaint(img *image.NRGBA, scale float64, bounds visualRect, pixel func(float64, float64) color.NRGBA) {
	x0, y0 := max(0, int(math.Floor(bounds.X*scale))), max(0, int(math.Floor(bounds.Y*scale)))
	x1, y1 := min(img.Bounds().Dx(), int(math.Ceil((bounds.X+bounds.W)*scale))), min(img.Bounds().Dy(), int(math.Ceil((bounds.Y+bounds.H)*scale)))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			src := pixel((float64(x)+.5)/scale, (float64(y)+.5)/scale)
			if src.A != 0 {
				img.SetNRGBA(x, y, visualOver(img.NRGBAAt(x, y), src))
			}
		}
	}
}
func visualRound(img *image.NRGBA, scale float64, r visualRect, radius float64, fill, border visualColor) {
	visualRoundOpacity(img, scale, r, radius, fill, border, 1)
}
func visualRoundOpacity(img *image.NRGBA, scale float64, r visualRect, radius float64, fill, border visualColor, opacity float64) {
	inner := visualRect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}
	visualPaint(img, scale, r, func(x, y float64) color.NRGBA {
		outer := max(0, min(1, .5-visualDistance(x, y, r, radius)*scale))
		inside := max(0, min(1, .5-visualDistance(x, y, inner, max(0, radius-1))*scale))
		pixel := visualOver(visualNRGBA(fill.RGB, fill.A*outer), visualNRGBA(border.RGB, border.A*max(0, outer-inside)))
		pixel.A = uint8(math.Round(float64(pixel.A) * opacity))
		return pixel
	})
}
func visualGroup(img *image.NRGBA, scale float64, bounds visualRect, opacity float64, draw func()) {
	if opacity >= 1 {
		draw()
		return
	}
	x0, y0 := max(0, int(math.Floor(bounds.X*scale))), max(0, int(math.Floor(bounds.Y*scale)))
	x1, y1 := min(img.Bounds().Dx(), int(math.Ceil((bounds.X+bounds.W)*scale))), min(img.Bounds().Dy(), int(math.Ceil((bounds.Y+bounds.H)*scale)))
	before := make([]color.NRGBA, max(0, x1-x0)*max(0, y1-y0))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			before[(y-y0)*(x1-x0)+x-x0] = img.NRGBAAt(x, y)
		}
	}
	draw()
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			a, b := before[(y-y0)*(x1-x0)+x-x0], img.NRGBAAt(x, y)
			alpha := float64(a.A)*(1-opacity) + float64(b.A)*opacity
			pixel := color.NRGBA{}
			if alpha > 0 {
				mix := func(left, right uint8) uint8 {
					return uint8(math.Round((float64(left)*float64(a.A)*(1-opacity) + float64(right)*float64(b.A)*opacity) / alpha))
				}
				pixel = color.NRGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), uint8(math.Round(alpha))}
			}
			img.SetNRGBA(x, y, pixel)
		}
	}
}

type shadowMaskKey struct{ Width, Height, Radius, Blur, DPI int }
type nativeShadowMask struct {
	width, height int
	alpha         []float32
}

var nativeShadowCache = struct {
	sync.Mutex
	masks map[shadowMaskKey]*nativeShadowMask
	order []shadowMaskKey
}{masks: map[shadowMaskKey]*nativeShadowMask{}}

func gaussianShadowMask(key shadowMaskKey) *nativeShadowMask {
	nativeShadowCache.Lock()
	cached := nativeShadowCache.masks[key]
	nativeShadowCache.Unlock()
	if cached != nil {
		return cached
	}
	sigma := max(.5, float64(key.Blur)/2)
	pad := int(math.Ceil(sigma * 3))
	width, height := key.Width+pad*2, key.Height+pad*2
	raw, pass := make([]float32, width*height), make([]float32, width*height)
	r := visualRect{float64(pad), float64(pad), float64(key.Width), float64(key.Height)}
	for y := pad; y < pad+key.Height; y++ {
		for x := pad; x < pad+key.Width; x++ {
			raw[y*width+x] = float32(max(0, min(1, .5-visualDistance(float64(x)+.5, float64(y)+.5, r, float64(key.Radius)))))
		}
	}
	kernel := make([]float64, pad*2+1)
	sum := 0.0
	for i := range kernel {
		d := float64(i - pad)
		kernel[i] = math.Exp(-d * d / (2 * sigma * sigma))
		sum += kernel[i]
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			v := 0.0
			for k, w := range kernel {
				column := x + k - pad
				if column >= 0 && column < width {
					v += float64(raw[y*width+column]) * w
				}
			}
			pass[y*width+x] = float32(v)
		}
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			v := 0.0
			for k, w := range kernel {
				row := y + k - pad
				if row >= 0 && row < height {
					v += float64(pass[row*width+x]) * w
				}
			}
			raw[y*width+x] = float32(v)
		}
	}
	mask := &nativeShadowMask{width, height, raw}
	nativeShadowCache.Lock()
	defer nativeShadowCache.Unlock()
	if existing := nativeShadowCache.masks[key]; existing != nil {
		return existing
	}
	// Geometry is quantized to device pixels. Opacity, colour, press phase and
	// location never enter the key, and the FIFO cap prevents long-lived growth.
	if len(nativeShadowCache.order) >= 64 {
		delete(nativeShadowCache.masks, nativeShadowCache.order[0])
		nativeShadowCache.order = nativeShadowCache.order[1:]
	}
	nativeShadowCache.order = append(nativeShadowCache.order, key)
	nativeShadowCache.masks[key] = mask
	return mask
}
func visualShadow(img *image.NRGBA, scale float64, r visualRect, radius, blur, dy float64, c visualColor) {
	if c.A <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	key := shadowMaskKey{max(1, int(math.Round(r.W*scale))), max(1, int(math.Round(r.H*scale))), max(0, int(math.Round(radius*scale))), max(1, int(math.Round(blur*scale))), int(math.Round(scale * 96))}
	mask := gaussianShadowMask(key)
	width, height := float64(mask.width)/scale, float64(mask.height)/scale
	bounds := visualRect{r.X + (r.W-width)/2, r.Y + dy + (r.H-height)/2, width, height}
	sample := func(x, y int) float64 {
		if x < 0 || y < 0 || x >= mask.width || y >= mask.height {
			return 0
		}
		return float64(mask.alpha[y*mask.width+x])
	}
	visualPaint(img, scale, bounds, func(x, y float64) color.NRGBA {
		u, v := (x-bounds.X)*scale-.5, (y-bounds.Y)*scale-.5
		x0, y0 := int(math.Floor(u)), int(math.Floor(v))
		fx, fy := u-float64(x0), v-float64(y0)
		alpha := (sample(x0, y0)*(1-fx)+sample(x0+1, y0)*fx)*(1-fy) + (sample(x0, y0+1)*(1-fx)+sample(x0+1, y0+1)*fx)*fy
		return visualNRGBA(c.RGB, c.A*alpha)
	})
}
