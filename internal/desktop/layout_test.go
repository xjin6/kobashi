package desktop

import "testing"

func TestDashboardFitsDisplayWorkArea(t *testing.T) {
	for _, tc := range []struct{ dpi, w, h, bx, by, want int }{
		{96, 1920, 1040, 16, 40, 96},
		{144, 1920, 1040, 24, 60, 144},
		{192, 1920, 1040, 32, 80, 192},
		{144, 1024, 680, 24, 60, 130},
		{96, 380, 800, 16, 40, 87},
	} {
		dpi := effectiveCanvasDPI(tc.dpi, tc.w, tc.h, tc.bx, tc.by)
		if dpi != tc.want || 400*dpi/96+tc.bx > tc.w || dashboardHeight*dpi/96+tc.by > tc.h {
			t.Fatalf("%+v produced clipped scale %d", tc, dpi)
		}
	}
}
