package pdfinput

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const rendererTimeout = 60 * time.Second

//go:embed render.ps1
var windowsScript string

func (Renderer) command(ctx context.Context, dir string, limits Limits) (*exec.Cmd, error) {
	var buf [32768]uint16
	kernel := syscall.NewLazyDLL("kernel32.dll")
	n, _, _ := kernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n >= uintptr(len(buf)) {
		return nil, errors.New("Windows system directory unavailable")
	}
	sysdir := syscall.UTF16ToString(buf[:n])
	path := filepath.Join(sysdir, "WindowsPowerShell", "v1.0", "powershell.exe")
	units := utf16.Encode([]rune(windowsScript))
	b := make([]byte, 2*len(units))
	for i, u := range units {
		binary.LittleEndian.PutUint16(b[i*2:], u)
	}
	cmd := exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-MTA", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	cmd.Dir = dir
	cmd.Env = []string{"SystemRoot=" + filepath.Dir(sysdir), "TEMP=" + dir, "TMP=" + dir,
		"KOBASHI_PDF_PAGES=" + strconv.Itoa(limits.MaxPages), "KOBASHI_PDF_PAGE_BYTES=" + strconv.Itoa(limits.MaxPageBytes),
		"KOBASHI_PDF_TOTAL=" + strconv.Itoa(limits.MaxTotalBytes), "KOBASHI_PDF_EDGE=" + strconv.Itoa(PageEdge), "KOBASHI_PDF_MIME=" + limits.MIME}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd, nil
}
