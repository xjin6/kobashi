//go:build windows

package desktop

import (
	"image"
	"image/color"
	"math"
	"time"
	"unsafe"
)

func (w *Window) visualBounds(id int) visualRect {
	for _, c := range w.controls {
		if c.id == id {
			return visualRect{float64(c.x), float64(c.y), float64(c.w), float64(c.h)}
		}
	}
	return visualRect{}
}
func (w *Window) visualTheme() dashboardColors {
	c := windowsSolidTheme(w.dark)
	if !w.highContrast {
		return c
	}
	p := w.palette
	c.Base, c.Foreground, c.Muted, c.Accent, c.Secondary, c.Danger = p.background, p.text, p.text, p.accent, p.accent, p.text
	c.Toggle, c.ToggleBorder, c.On, c.Dot, c.DotGray, c.BadgeText = p.button, p.text, p.on, p.text, p.text, p.text
	c.Card = visualColor{p.background, 1}
	c.Panel = visualColor{p.background, 1}
	c.PanelBorder = visualColor{p.text, 1}
	c.Button = visualColor{p.button, 1}
	c.ButtonBorder = visualColor{p.text, 1}
	c.ButtonHover = visualColor{p.button, 1}
	c.HoverBorder = visualColor{p.accent, 1}
	c.Code = visualColor{p.input, 1}
	c.CodeBorder = visualColor{p.text, 1}
	c.Tile = visualColor{p.button, 1}
	c.TileBorder = visualColor{p.text, 1}
	c.Badge = visualColor{p.background, 1}
	c.BadgeBorder = visualColor{p.text, 1}
	c.OnShadow, c.DotShadow = visualColor{}, visualColor{}
	return c
}

func windowsSolidTheme(dark bool) dashboardColors {
	c := dashboardTheme(dark)
	if !dark {
		// The translucent reference surface lifted the light danger colour.
		// Use the opaque Windows equivalent so row errors retain 4.5:1 contrast.
		c.Danger = 0xb91c1c
	}
	// v3.1.1 painted these translucent layers over its already card-composited
	// shell. Windows no longer uses blur or transparency, so preserve the same
	// optical hierarchy by resolving each layer to its final opaque colour.
	base := visualMix(c.Base, c.Card.RGB, c.Card.A)
	panel := visualMix(base, c.Panel.RGB, c.Panel.A)
	tile := visualMix(panel, c.Tile.RGB, c.Tile.A)
	// Pin the one-level alpha/rounding differences to the reviewed Cocoa
	// optical fills, which reproduce the v3.1.1 screenshots on both themes.
	if dark {
		panel, tile = 0x1f242b, 0x2f343d
	} else {
		panel, tile = 0xf5fdf7, 0xfefffe
	}
	c.Base = base
	c.Card = visualColor{base, 1}
	c.Panel = visualColor{panel, 1}
	c.Button = visualColor{visualMix(base, c.Button.RGB, c.Button.A), 1}
	c.ButtonHover = visualColor{visualMix(base, c.ButtonHover.RGB, c.ButtonHover.A), 1}
	c.Code = visualColor{visualMix(base, c.Code.RGB, c.Code.A), 1}
	c.Tile = visualColor{tile, 1}
	return c
}

func deviceSpinnerTheta(x, y, pageOffset, phase float64) float64 {
	angle := math.Mod(phase/.7, 1) * 2 * math.Pi
	theta := math.Atan2(y-362-pageOffset, x-39) - angle
	for theta < 0 {
		theta += 2 * math.Pi
	}
	return theta
}
func (w *Window) hoverAmount(id int) float64 {
	for _, c := range w.controls {
		if c.id == id {
			if w.noTransitions || w.reducedMotion {
				if c.hover {
					return 1
				}
				return 0
			}
			progress := dashboardEase(time.Since(c.hoverAt).Seconds() / .2)
			if c.hover {
				return c.hoverFrom + (1-c.hoverFrom)*progress
			}
			return c.hoverFrom * (1 - progress)
		}
	}
	return 0
}
func (w *Window) pressAmount(id int) float64 {
	for _, c := range w.controls {
		if c.id == id {
			if w.noTransitions || w.reducedMotion {
				if c.pressed {
					return 1
				}
				return 0
			}
			progress := dashboardEase(time.Since(c.pressAt).Seconds() / .2)
			if c.pressed {
				return c.pressFrom + (1-c.pressFrom)*progress
			}
			return c.pressFrom * (1 - progress)
		}
	}
	return 0
}
func (w *Window) pressedBounds(id int) visualRect {
	r := w.visualBounds(id)
	s := 1 - .03*w.pressAmount(id)
	return visualRect{r.X + r.W*(1-s)/2, r.Y + r.H*(1-s)/2, r.W * s, r.H * s}
}
func (w *Window) pageOpacity() float64 {
	if w.noTransitions || w.reducedMotion || w.pageAt.IsZero() {
		return 1
	}
	return dashboardEase(time.Since(w.pageAt).Seconds() / .4)
}
func (w *Window) pageOffset() int { return int(math.Round(8 * (1 - w.pageOpacity()))) }
func (w *Window) usageFill() float64 {
	if w.noTransitions || w.reducedMotion || w.usageAt.IsZero() {
		return w.usageTarget
	}
	progress := dashboardBezier(time.Since(w.usageAt).Seconds()/.6, .4, 0, .2, 1)
	return w.usageFrom + (w.usageTarget-w.usageFrom)*progress
}
func (w *Window) rebuildSurface() {
	if w.surface != nil {
		return
	}
	if w.staticSurface != nil && !w.visualMoving() {
		img := image.NewNRGBA(w.staticSurface.Bounds())
		copy(img.Pix, w.staticSurface.Pix)
		_, _, usage := w.usage()
		w.paintDynamicSurface(img, float64(w.dpi)/96, w.visualTheme(), usage)
		w.surface = img
		return
	}
	scale := float64(w.dpi) / 96
	img := image.NewNRGBA(image.Rect(0, 0, 400*w.dpi/96, dashboardHeight*w.dpi/96))
	theme := w.visualTheme()
	background := theme.Base
	if w.highContrast {
		background = w.palette.background
	}
	bg := visualNRGBA(background, 1)
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	round := func(r visualRect, radius float64, fill, border visualColor) {
		visualRound(img, scale, r, radius, fill, border)
	}
	button := func(id int, radius float64, fill, border visualColor) {
		bounds := w.visualBounds(id)
		if id == idConnect || id == idLogin {
			bounds = w.pressedBounds(id)
		}
		hover := w.hoverAmount(id)
		if hover > 0 && proc("IsWindowEnabled", w.control(id)) != 0 {
			fill = visualColor{visualMix(fill.RGB, theme.ButtonHover.RGB, hover), fill.A + (theme.ButtonHover.A-fill.A)*hover}
			border = visualColor{visualMix(border.RGB, theme.HoverBorder.RGB, hover), border.A + (theme.HoverBorder.A-border.A)*hover}
			if !w.highContrast && id != idCopy {
				visualShadow(img, scale, bounds, radius, 20, 0, visualColor{theme.Accent, .1 * hover})
			}
		}
		if id == idCopy {
			if _, copied := copyButtonFeedback(w.copiedUntil, time.Now()); copied {
				border = visualColor{theme.Dot, 1}
			}
		}
		opacity := 1.0
		if proc("IsWindowEnabled", w.control(id)) == 0 {
			opacity = .45
		}
		visualRoundOpacity(img, scale, bounds, radius, fill, border, opacity)
	}
	themeHover := w.hoverAmount(idTheme)
	round(w.visualBounds(idTheme), 8, theme.Button, visualColor{visualMix(theme.CodeBorder.RGB, theme.HoverBorder.RGB, themeHover), theme.CodeBorder.A + (theme.HoverBorder.A-theme.CodeBorder.A)*themeHover})

	_, _, usage := w.usage()
	base := img
	if w.view == "connected" || w.view == "device" {
		img = image.NewNRGBA(base.Bounds())
	}
	pageOffset := float64(w.pageOffset())
	switch w.view {
	case "connected":
		round(visualRect{32, 60 + pageOffset, 336, 93}, 12, theme.Panel, theme.PanelBorder)
		badge := w.visualBounds(7)
		badge.Y = 76.5 + pageOffset
		badge.H = 26
		round(badge, 20, theme.Badge, theme.BadgeBorder)
		hover := w.hoverAmount(idDisconnect)
		disconnectOpacity := 1.0
		if proc("IsWindowEnabled", w.control(idDisconnect)) == 0 {
			disconnectOpacity = .45
		}
		disconnectFill, disconnectBorder := disconnectAlphas(hover, w.highContrast)
		visualRoundOpacity(img, scale, w.pressedBounds(idDisconnect), 8, visualColor{theme.Danger, disconnectFill}, visualColor{theme.Danger, disconnectBorder}, disconnectOpacity)
		round(visualRect{32, 165 + pageOffset, 336, 260}, 12, theme.Panel, theme.PanelBorder)
		divider := visualColor{theme.PanelBorder.RGB, theme.PanelBorder.A * .45}
		if w.highContrast {
			divider.A = 1
		}
		for i := 1; i < len(dashboardBridges); i++ {
			y := 165 + 52*float64(i) + pageOffset
			visualPaint(img, scale, visualRect{33, y, 334, 1}, func(x, y float64) color.NRGBA {
				return visualNRGBA(divider.RGB, divider.A)
			})
		}
		for i, id := range []int{idClaude, idCodex, idGrok, idAntigravity, idWorkBuddy} {
			openID := []int{idOpenClaude, idOpenCodex, idOpenGrok, idOpenAntigravity, idOpenWorkBuddy}[i]
			icon := w.visualBounds(openID)
			hover := w.hoverAmount(openID)
			if proc("IsWindowEnabled", w.control(openID)) == 0 {
				hover = 0
			}
			border := visualColor{visualMix(theme.TileBorder.RGB, theme.HoverBorder.RGB, hover), theme.TileBorder.A + (theme.HoverBorder.A-theme.TileBorder.A)*hover}
			if w.launches[openID].label == "Open failed" {
				border = visualColor{theme.Danger, 1}
			}
			iconOpacity := 1.0
			if w.busy && w.pendingLaunchID == openID {
				iconOpacity = .65
			}
			visualGroup(img, scale, visualRect{icon.X - 30, icon.Y - 30, icon.W + 60, icon.H + 60}, iconOpacity, func() {
				if !w.highContrast {
					visualShadow(img, scale, icon, 8, 20, 0, visualColor{0x58a6ff, .16 * hover})
				}
				round(icon, 8, theme.Tile, border)
			})
			field := []string{"claudeEnabled", "codexEnabled", "grokEnabled", "antigravityEnabled", "workbuddyEnabled"}[i]
			on := provider(w.status, field).active()
			amount := w.toggleAmount(i, on)
			track := w.visualBounds(id)
			toggleOpacity := 1.0
			if proc("IsWindowEnabled", w.control(id)) == 0 {
				toggleOpacity = .65
			}
			visualGroup(img, scale, visualRect{track.X - 18, track.Y - 18, track.W + 36, track.H + 36}, toggleOpacity, func() {
				shadow := theme.OnShadow
				shadow.A *= amount
				visualShadow(img, scale, track, 12, 12, 0, shadow)
				round(track, 12, visualColor{visualMix(theme.Toggle, theme.On, amount), 1}, visualColor{visualMix(theme.ToggleBorder, theme.On, amount), 1})
				knob := visualRect{track.X + 3 + 20*amount, track.Y + 3, 18, 18}
				if !w.highContrast {
					visualShadow(img, scale, knob, 9, 3, 1, visualColor{0, .3})
				}
				knobRGB := uint32(0xffffff)
				if w.highContrast {
					knobRGB = w.palette.knob
				}
				round(knob, 9, visualColor{knobRGB, 1}, visualColor{})
			})
		}
		if used, total, ok := w.usage(); ok {
			r := visualRect{51, 136 + pageOffset, 298, 5}
			round(r, 3, visualColor{theme.Toggle, 1}, visualColor{})
			pct := max(0, min(1, used/total))
			width := w.usageFill() * 298
			if pct < .005 {
				width = max(3, width)
			}
			fill := visualRect{51, 136 + pageOffset, width, 5}
			visualPaint(img, scale, fill, func(x, y float64) color.NRGBA {
				coverage := max(0, min(1, .5-visualDistance(x, y, fill, 3)*scale))
				return visualNRGBA(visualMix(theme.Accent, theme.Secondary, (x-fill.X)/max(1, fill.W)), coverage)
			})
		}
	case "idle", "token":
		button(idConnect, 10, theme.Button, theme.ButtonBorder)
		if w.view == "token" {
			input := visualRect{60, 290 - float64(w.tokenErrorShift), 280, 39}
			border := theme.CodeBorder
			if proc("GetFocus") == w.control(idToken) {
				border = theme.HoverBorder
				if !w.highContrast {
					visualShadow(img, scale, input, 10, 20, 0, visualColor{theme.Accent, .1})
				}
			}
			if w.tokenInvalid {
				border = visualColor{theme.Danger, .3}
			}
			round(input, 10, theme.Code, border)
			button(idLogin, 10, theme.Button, theme.ButtonBorder)
			if w.tokenErrorHeight > 0 {
				top := 390 - float64(w.tokenErrorShift)
				alpha := .08
				if !w.dark {
					alpha = .06
				}
				round(visualRect{60, top, 280, float64(w.tokenErrorHeight)}, 9, visualColor{theme.Danger, alpha}, visualColor{theme.Danger, .3})
				visualPaint(img, scale, visualRect{72, top + 11, 13, 13}, func(x, y float64) color.NRGBA {
					cx, cy := 78.5, top+17.5
					d := math.Abs(math.Hypot(x-cx, y-cy)-5.9) - .6
					d = min(d, visualDistance(x, y, visualRect{cx - .61, cy - 3, 1.22, 4}, .61))
					d = min(d, math.Hypot(x-cx, y-cy-3)-.85)
					return visualNRGBA(theme.Danger, max(0, min(1, .5-d*scale)))
				})
			}
		}
	case "device":
		round(visualRect{32, 150 + pageOffset, 336, 168}, 12, theme.Code, theme.CodeBorder)
		button(idCopy, 6, theme.Button, theme.CodeBorder)
		if _, copied := copyButtonFeedback(w.copiedUntil, time.Now()); copied {
			box := w.visualBounds(idCopy)
			mark := visualRect{box.X + 13, box.Y + (box.H-12)/2, 12, 12}
			// The original check SVG is a 1.5-unit, round-joined stroke in 16×16.
			visualPaint(img, scale, mark, func(x, y float64) color.NRGBA {
				x, y = (x-mark.X)*16/12, (y-mark.Y)*16/12
				segment := func(ax, ay, bx, by float64) float64 {
					dx, dy := bx-ax, by-ay
					t := max(0, min(1, ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
					return math.Hypot(x-ax-t*dx, y-ay-t*dy)
				}
				d := min(segment(2.75, 8.75, 6, 12), segment(6, 12, 13.25, 4.75)) - .75
				return visualNRGBA(theme.Dot, max(0, min(1, .5-d*12/16*scale)))
			})
		}
	case "settings":
		round(visualRect{32, 100, 336, 88}, 12, theme.Panel, theme.PanelBorder)
		round(visualRect{32, 200, 336, 88}, 12, theme.Panel, theme.PanelBorder)
		button(idDone, 8, visualColor{theme.On, 1}, visualColor{theme.On, 1})
	}
	if img != base {
		alpha := w.pageOpacity()
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.NRGBAAt(x, y)
				if c.A != 0 {
					c.A = uint8(math.Round(float64(c.A) * alpha))
					base.SetNRGBA(x, y, visualOver(base.NRGBAAt(x, y), c))
				}
			}
		}
		img = base
	}
	if w.keyboardFocus && proc("SendMessageW", w.Handle, 0x129, 0, 0)&1 == 0 {
		for _, id := range []int{idClaude, idCodex, idGrok, idAntigravity, idWorkBuddy, idOpenClaude, idOpenCodex, idOpenGrok, idOpenAntigravity, idOpenWorkBuddy} {
			if proc("GetFocus") != w.control(id) || proc("IsWindowEnabled", w.control(id)) == 0 {
				continue
			}
			r := w.visualBounds(id)
			radius := 8.0
			if id == idClaude || id == idCodex || id == idGrok || id == idAntigravity || id == idWorkBuddy {
				radius = 12
			}
			outer := visualRect{r.X - 5, r.Y - 5, r.W + 10, r.H + 10}
			inner := visualRect{r.X - 3, r.Y - 3, r.W + 6, r.H + 6}
			visualPaint(img, scale, outer, func(x, y float64) color.NRGBA {
				a := max(0, min(1, .5-visualDistance(x, y, outer, radius+5)*scale))
				b := max(0, min(1, .5-visualDistance(x, y, inner, radius+3)*scale))
				return visualNRGBA(theme.Accent, max(0, a-b))
			})
		}
	}
	if !w.visualMoving() {
		w.staticSurface = image.NewNRGBA(img.Bounds())
		copy(w.staticSurface.Pix, img.Pix)
	}
	w.paintDynamicSurface(img, scale, theme, usage)
	w.surface = img
}

func disconnectAlphas(hover float64, highContrast bool) (fill, border float64) {
	hover = max(0, min(1, hover))
	if highContrast {
		return 0, 1
	}
	return .06 * hover, .20 + .35*hover
}
func (w *Window) toggleAmount(index int, on bool) float64 {
	target := 0.0
	if on {
		target = 1
	}
	transition := w.toggleTransitions[index]
	if w.noTransitions || w.reducedMotion || transition.at.IsZero() {
		return target
	}
	progress := dashboardEase(time.Since(transition.at).Seconds() / .3)
	return transition.from + (target-transition.from)*progress
}
func (p painter) backgroundSurface(x, y, width, height int) {
	p.w.rebuildSurface()
	startX, startY := x*p.w.dpi/96, y*p.w.dpi/96
	pixelW, pixelH := width*p.w.dpi/96, height*p.w.dpi/96
	data := make([]byte, pixelW*pixelH*4)
	for row := 0; row < pixelH; row++ {
		for column := 0; column < pixelW; column++ {
			c := p.w.surface.NRGBAAt(startX+column, startY+row)
			i := (row*pixelW + column) * 4
			data[i], data[i+1], data[i+2] = c.B, c.G, c.R
		}
	}
	header := struct {
		Size                   uint32
		Width, Height          int32
		Planes, Bits           uint16
		Compression, ImageSize uint32
		X, Y                   int32
		Used, Important        uint32
	}{Size: 40, Width: int32(pixelW), Height: -int32(pixelH), Planes: 1, Bits: 32}
	gdi.NewProc("StretchDIBits").Call(p.dc, 0, 0, uintptr(pixelW), uintptr(pixelH), 0, 0, uintptr(pixelW), uintptr(pixelH), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&header)), 0, 0xcc0020)
}

func (w *Window) visualMoving() bool {
	if w.noTransitions || w.reducedMotion {
		return false
	}
	if !w.pageAt.IsZero() && time.Since(w.pageAt) < 400*time.Millisecond {
		return true
	}
	if !w.usageAt.IsZero() && time.Since(w.usageAt) < 600*time.Millisecond {
		return true
	}
	for _, c := range w.controls {
		if (!c.hoverAt.IsZero() && time.Since(c.hoverAt) < 200*time.Millisecond) || (!c.pressAt.IsZero() && time.Since(c.pressAt) < 200*time.Millisecond) {
			return true
		}
	}
	for _, tr := range w.toggleTransitions {
		if !tr.at.IsZero() && time.Since(tr.at) < 300*time.Millisecond {
			return true
		}
	}
	return false
}
func (w *Window) paintDynamicSurface(img *image.NRGBA, scale float64, theme dashboardColors, usage bool) {
	pageOffset := float64(w.pageOffset())
	if w.view == "connected" {
		for i := range dashboardBridges {
			dot := visualRect{89, dashboardPanelTop(i, usage) + pageOffset + 31, 8, 8}
			alpha := w.pageOpacity()
			rgb := theme.DotGray
			_, kind := w.bridgeRowState(i)
			if kind == "active" || kind == "opening" {
				if !w.highContrast {
					alpha *= dashboardPulse(w.phase)
				}
				rgb = theme.Dot
				if kind == "opening" {
					rgb = theme.Accent
				}
				shadow := theme.DotShadow
				shadow.A *= alpha
				visualShadow(img, scale, dot, 4, 8, 0, shadow)
			} else if kind == "error" {
				rgb = theme.Danger
			}
			visualRound(img, scale, dot, 4, visualColor{rgb, alpha}, visualColor{})
		}
	}
	if w.view == "device" {
		spinner := visualRect{32, 355 + pageOffset, 14, 14}
		visualPaint(img, scale, spinner, func(x, y float64) color.NRGBA {
			d := math.Hypot(x-39, y-362-pageOffset)
			cover := max(0, min(1, .5-math.Abs(d-6)*scale))
			theta := deviceSpinnerTheta(x, y, pageOffset, w.phase)
			rgb, a := theme.ButtonBorder.RGB, theme.ButtonBorder.A
			if theta > math.Pi && theta < 1.5*math.Pi {
				rgb, a = theme.Accent, 1
			}
			return visualNRGBA(rgb, a*cover)
		})
	}

	// Original SVG mark, including round caps and its 144,96→368,416 gradient.
	visualPaint(img, scale, visualRect{28, 20, 28, 28}, func(x, y float64) color.NRGBA {
		distance := func(ax, ay, bx, by float64) float64 {
			dx, dy := bx-ax, by-ay
			t := max(0, min(1, ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
			return math.Hypot(x-ax-t*dx, y-ay-t*dy)
		}
		d := min(distance(35.875, 34, 48.125, 25.25), distance(35.875, 34, 48.125, 42.75))
		alpha := max(0, min(1, .5+(1.640625-d)*scale))
		t := ((x-35.875)*12.25 + (y-25.25)*17.5) / (12.25*12.25 + 17.5*17.5)
		return visualNRGBA(visualMix(theme.Accent, theme.Secondary, t), alpha)
	})
}
