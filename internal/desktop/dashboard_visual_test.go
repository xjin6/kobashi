package desktop

import (
	"encoding/json"
	"image"
	"image/color"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDitherMatchesOriginalJavaScriptCanvas(t *testing.T) {
	data, err := os.ReadFile("testdata/dither-v243.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Dark, Paused bool
		Seconds      float64
		Dots         []dashboardDot
	}
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, f := range fixtures {
		got := dashboardDither(f.Dark, f.Paused, f.Seconds)
		if len(got) != len(f.Dots) {
			t.Fatalf("dot count differs at dark=%t paused=%t t=%v: %d != %d", f.Dark, f.Paused, f.Seconds, len(got), len(f.Dots))
		}
		for i, d := range got {
			want := f.Dots[i]
			if d.X != want.X || d.Y != want.Y || d.RGB != want.RGB || math.Abs(d.Alpha-want.Alpha) > 1e-9 {
				t.Fatalf("original canvas mismatch at %d: got %+v want %+v", i, d, want)
			}
		}
	}
}
func TestVisualGeometryKeepsOriginalUsageHeightAndFooterFlow(t *testing.T) {
	for _, usage := range []bool{true, false} {
		offset := 0.0
		if usage {
			offset = 5
		}
		for i := 0; i < 3; i++ {
			if dashboardPanelTop(i, usage) != 213+80*float64(i)+offset {
				t.Fatal("panel flow changed")
			}
		}
		host, canvas := dashboardFooter("connected", usage)
		if host != (visualRect{32, 441 + offset, 336, 84}) || canvas != (visualRect{32, 461 + offset, 336, 64}) {
			t.Fatal(host, canvas)
		}
	}
	for _, view := range []string{"idle", "token", "device"} {
		host, canvas := dashboardFooter(view, false)
		if host != (visualRect{32, 448, 336, 82}) || canvas != (visualRect{32, 466, 336, 64}) {
			t.Fatal(view, host, canvas)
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
func TestFooterFeatherIsCSSAlphaOverOnWholeHost(t *testing.T) {
	theme := dashboardTheme(true)
	host, canvas := dashboardFooter("connected", true)
	top := dashboardFeather(theme, host, 200, canvas.Y)
	if math.Abs(top.A-(1-20.0/84/.26)*.85) > .000001 {
		t.Fatal("feather incorrectly starts at canvas rather than host padding", top)
	}
	corner := dashboardFeather(theme, host, 32, host.Y)
	if math.Abs(corner.A-(.85+.85*(1-.85))) > .000001 {
		t.Fatal("two edge overlays were multiplied instead of composited", corner)
	}
}
func TestDashboardBackgroundAgainstWebKitBaseline(t *testing.T) {
	dir := os.Getenv("KOBASHI_UI_REFERENCE_DIR")
	if dir == "" {
		t.Skip("set KOBASHI_UI_REFERENCE_DIR for the captured WebKit baseline")
	}
	for _, theme := range []string{"dark", "light"} {
		file, err := os.Open(filepath.Join(dir, "reference-idle-"+theme+".png"))
		if err != nil {
			t.Fatal(err)
		}
		baseline, _, err := image.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		native := dashboardBackground(theme == "dark")
		factor := baseline.Bounds().Dx() / 400
		points := [][2]int{{5, 5}, {200, 5}, {394, 5}, {5, 150}, {394, 150}, {5, 400}, {394, 400}, {200, 110}, {200, 180}, {200, 430}, {200, 568}}
		for _, p := range points {
			got := native.NRGBAAt(p[0], p[1])
			want := color.NRGBAModel.Convert(baseline.At(p[0]*factor, p[1]*factor)).(color.NRGBA)
			for _, pair := range [][2]uint8{{got.R, want.R}, {got.G, want.G}, {got.B, want.B}} {
				if math.Abs(float64(pair[0])-float64(pair[1])) > 2 {
					t.Errorf("%s background at %v: native %v WebKit %v", theme, p, got, want)
					break
				}
			}
		}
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
