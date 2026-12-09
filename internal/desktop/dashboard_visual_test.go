package desktop

import (
	"image"
	"math"
	"testing"
)

func TestVisualGeometryUsesCompactConnectedFlow(t *testing.T) {
	for _, usage := range []bool{true, false} {
		for i := 0; i < 5; i++ {
			if dashboardPanelTop(i, usage) != 165+52*float64(i) {
				t.Fatal("panel flow changed")
			}
		}
	}
}
func TestNativePulseMatchesCSSKeyframeTiming(t *testing.T) {
	for _, tc := range []struct{ time, want float64 }{{0, 1}, {.5, .75}, {1, .5}, {1.25, .56458095}, {1.5, .75}, {2, 1}, {3, .5}} {
		if got := dashboardPulse(tc.time); math.Abs(got-tc.want) > .000002 {
			t.Fatalf("pulse at %v: %.9f != %.9f", tc.time, got, tc.want)
		}
	}
	if math.Abs(dashboardEase(.5)-.8024034) > .000001 {
		t.Fatal("hover/toggle/page easing differs from CSS ease")
	}
}
func TestSmallDotShadowUsesFiniteGaussianMask(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	visualShadow(im, 1, visualRect{20, 20, 8, 8}, 4, 8, 0, visualColor{0xffffff, 1})
	alpha := float64(im.NRGBAAt(23, 23).A) / 255
	if alpha < .35 || alpha > .45 {
		t.Fatalf("8px dot / 8px blur centre should contain the Gaussian mass of a finite circle, got %.3f", alpha)
	}
	for i := 0; i < 100; i++ {
		gaussianShadowMask(shadowMaskKey{20 + i, 8, 4, 2, 96})
	}
	nativeShadowCache.Lock()
	defer nativeShadowCache.Unlock()
	if len(nativeShadowCache.masks) > 64 || len(nativeShadowCache.order) > 64 {
		t.Fatal("animation geometry can grow shadow cache forever")
	}
}

func TestBusyOpacityCompositesOnlyTheControlGroup(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 80, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 80; x++ {
			im.SetNRGBA(x, y, visualNRGBA(0x20252c, 1))
		}
	}
	visualGroup(im, 1, visualRect{10, 10, 44, 24}, .65, func() {
		visualRound(im, 1, visualRect{10, 10, 44, 24}, 12, visualColor{0x1f6feb, 1}, visualColor{})
		visualRound(im, 1, visualRect{33, 13, 18, 18}, 9, visualColor{0xffffff, 1}, visualColor{})
	})
	if got := visualRGB(im.NRGBAAt(42, 22)); got != visualMix(0x20252c, 0xffffff, .65) {
		t.Fatalf("knob opacity did not apply once to the group: %06x", got)
	}
	if visualRGB(im.NRGBAAt(5, 22)) != 0x20252c {
		t.Fatal("busy opacity dimmed the surrounding card")
	}
}
