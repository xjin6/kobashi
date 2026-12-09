//go:build windows

package desktop

import (
	"strings"
	"unsafe"
)

func aboutText(version, releaseDate string) string {
	version = strings.TrimSpace(version)
	releaseDate = strings.TrimSpace(releaseDate)
	title := "Kobashi"
	if version != "" {
		title += " v" + version
	}
	if releaseDate != "" {
		title += "\r\nReleased " + releaseDate
	}
	return title + "\r\n\r\nNative local AI bridge\r\nDeveloper: xjin6\r\nProject: https://github.com/xjin6/kobashi"
}

func (w *Window) showAbout() {
	version, date := text(w.status["version"]), text(w.status["releaseDate"])
	if version == "" {
		version = w.aboutVersion
	}
	if date == "" {
		date = w.aboutReleaseDate
	}
	message := aboutText(version, date)
	proc("MessageBoxW", w.Handle, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(wide("About Kobashi"))), 0x40)
}
