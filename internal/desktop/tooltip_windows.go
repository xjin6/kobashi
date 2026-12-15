//go:build windows

package desktop

import (
	"syscall"
	"unsafe"
)

var initCommonControls = syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx")

// A standard common-controls tooltip covers the painted label and the two
// native controls. It does not add another click target to the bridge row.
type rowTooltip struct {
	handle  uintptr
	dpi     int
	hint    string
	content *uint16
}

type tooltipInfo struct {
	size, flags     uint32
	window, id      uintptr
	area            rect
	instance        uintptr
	text            *uint16
	param, reserved uintptr
}

func (w *Window) setProviderTooltip(index int, hint string) {
	if index < 0 || index >= len(w.providerTips) {
		return
	}
	tip := &w.providerTips[index]
	if hint == tip.hint && w.dpi == tip.dpi {
		return
	}
	if tip.handle != 0 {
		proc("DestroyWindow", tip.handle)
		*tip = rowTooltip{}
	}
	if hint == "" || w.Handle == 0 {
		return
	}
	// ICC_BAR_CLASSES registers the tooltip class on clean Windows sessions.
	init := [2]uint32{8, 4}
	initCommonControls.Call(uintptr(unsafe.Pointer(&init)))
	// WS_EX_TOPMOST, WS_POPUP | TTS_ALWAYSTIP | TTS_NOPREFIX
	handle := proc("CreateWindowExW", 8, uintptr(unsafe.Pointer(wide("tooltips_class32"))), 0, 0x80000003, 0, 0, 0, 0, w.Handle, 0, 0, 0)
	if handle == 0 {
		return
	}
	*tip = rowTooltip{handle, w.dpi, hint, wide(hint)}
	const (
		setMaxTipWidth = 0x400 + 24
		addToolW       = 0x400 + 50
		subclass       = 0x10
		idIsWindow     = 1
	)
	proc("SendMessageW", handle, setMaxTipWidth, 0, uintptr(320*w.dpi/96))
	info := tooltipInfo{window: w.Handle, text: tip.content}
	info.size = uint32(unsafe.Sizeof(info))
	scale := func(v int) int32 { return int32(v * w.dpi / 96) }
	top := int(dashboardPanelTop(index, true))
	info.area = rect{scale(32), scale(top), scale(368), scale(top + 52)}
	info.id, info.flags = 1, subclass
	proc("SendMessageW", handle, addToolW, 0, uintptr(unsafe.Pointer(&info)))
	switches := [...]int{idClaude, idCodex, idGrok, idAntigravity, idWorkBuddy}
	for _, id := range []int{switches[index], dashboardBridges[index].openID} {
		info.id, info.flags = w.control(id), subclass|idIsWindow
		proc("SendMessageW", handle, addToolW, 0, uintptr(unsafe.Pointer(&info)))
	}
}
