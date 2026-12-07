//go:build windows

package desktop

import (
	"unsafe"

	"github.com/xjin6/kobashi/internal/winicon"
)

func appIcon(size int) uintptr {
	data, err := winicon.PNG(size)
	if err != nil || len(data) == 0 {
		return 0
	}
	return proc("CreateIconFromResourceEx", uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, 0x30000, uintptr(size), uintptr(size), 0)
}

func (w *Window) updateIcons() {
	dpi := uintptr(w.dpi)
	if w.Handle != 0 {
		if n := proc("GetDpiForWindow", w.Handle); n != 0 {
			dpi = n
		}
	}
	metric := func(index, fallback int) int {
		if f := user.NewProc("GetSystemMetricsForDpi"); f.Find() == nil {
			if n, _, _ := f.Call(uintptr(index), dpi); n > 0 {
				return int(n)
			}
		}
		return fallback * int(dpi) / 96
	}
	large, small := appIcon(metric(11, 32)), appIcon(metric(49, 16))
	if large == 0 || small == 0 {
		if large != 0 {
			proc("DestroyIcon", large)
		}
		if small != 0 {
			proc("DestroyIcon", small)
		}
		return
	}
	previous, previousSmall := w.icon, w.smallIcon
	w.icon, w.smallIcon = large, small
	if w.Handle != 0 {
		proc("SendMessageW", w.Handle, 0x80, 1, large)
		proc("SendMessageW", w.Handle, 0x80, 0, small)
		proc("SetClassLongPtrW", w.Handle, ^uintptr(13), large)
		proc("SetClassLongPtrW", w.Handle, ^uintptr(33), small)
		if w.tray {
			n := notifyIcon{HWnd: w.Handle, ID: 1, Flags: 2, Icon: small}
			n.Size = uint32(unsafe.Sizeof(n))
			shell.NewProc("Shell_NotifyIconW").Call(1, uintptr(unsafe.Pointer(&n)))
		}
	}
	if previous != 0 {
		proc("DestroyIcon", previous)
	}
	if previousSmall != 0 {
		proc("DestroyIcon", previousSmall)
	}
}
