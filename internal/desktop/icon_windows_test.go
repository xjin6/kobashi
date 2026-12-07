//go:build windows

package desktop

import (
	"testing"
	"unsafe"
)

func TestWindowsShellIconsUseRequestedRasterSize(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 40, 48, 64} {
		icon := appIcon(size)
		if icon == 0 {
			t.Fatal("could not create native icon", size)
		}
		var info struct {
			Icon        uint32
			X, Y        uint32
			Mask, Color uintptr
		}
		if proc("GetIconInfo", icon, uintptr(unsafe.Pointer(&info))) == 0 {
			proc("DestroyIcon", icon)
			t.Fatal("GetIconInfo", size)
		}
		var bitmap struct {
			Type, Width, Height, WidthBytes int32
			Planes, Bits                    uint16
			Pixels                          uintptr
		}
		n, _, _ := gdi.NewProc("GetObjectW").Call(info.Color, unsafe.Sizeof(bitmap), uintptr(unsafe.Pointer(&bitmap)))
		gdi.NewProc("DeleteObject").Call(info.Mask)
		gdi.NewProc("DeleteObject").Call(info.Color)
		proc("DestroyIcon", icon)
		if n == 0 || int(bitmap.Width) != size || int(bitmap.Height) != size || bitmap.Bits != 32 {
			t.Fatal("wrong native shell raster", size, bitmap)
		}
	}
}
