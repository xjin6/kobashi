package desktop

// EffectiveCanvasDPI preserves the complete native dashboard on small displays.
// The normal logical size is 400×656; only a display that cannot fit that canvas
// at its requested scale lowers it. Both width and height, including decoration,
// are accounted for, so Quit/launch controls never become unreachable offscreen.
const dashboardHeight = 656

func effectiveCanvasDPI(requested, width, height, borderX, borderY int) int {
	if requested <= 0 {
		requested = 96
	}
	width = max(1, width-borderX)
	height = max(1, height-borderY)
	return max(1, min(requested, min(width*96/400, height*96/dashboardHeight)))
}
