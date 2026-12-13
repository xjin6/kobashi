package pdfinput

import (
	"bytes"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the actual inbox Windows PowerShell / .NET Framework WinRT
// projection. Go cross-compilation alone cannot run these checks.
func TestWindowsPDFRendererUsesDesktopWinRT(t *testing.T) {
	if rendererTimeout < time.Minute || !strings.Contains(windowsScript, "$ProgressPreference = 'SilentlyContinue'") {
		t.Fatal("Windows renderer lost its first-use timeout or quiet progress contract")
	}
	fixture, err := os.ReadFile(filepath.Join("..", "bridge", "testdata", "document-two-pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		mime      string
		pageBytes int
		tooLarge  bool
	}{
		{"JPEG", "image/jpeg", MaxPageBytes, false},
		{"PNG", "image/png", MaxPageBytes, false},
		{"over-limit-before-publication", "image/png", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "附件 with spaces")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "input.pdf"), fixture, 0600); err != nil {
				t.Fatal(err)
			}
			limits := Limits{MaxPages: 2, MaxPageBytes: tc.pageBytes, MaxTotalBytes: MaxTotalBytes, MIME: tc.mime}
			cmd, err := (Renderer{}).command(t.Context(), dir, limits)
			if err != nil {
				t.Fatal(err)
			}
			output, err := cmd.CombinedOutput()
			if tc.tooLarge {
				var failure *exec.ExitError
				if !errors.As(err, &failure) || failure.ExitCode() != 5 {
					t.Fatalf("expected byte budget exit 5, got %v: %s", err, output)
				}
				if _, err := os.Stat(filepath.Join(dir, "page-01")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("over-budget output was published: %v", err)
				}
				return
			}
			count, countErr := renderedPageCount(string(output))
			if err != nil || countErr != nil || count != 2 {
				t.Fatalf("renderer: %v, output: %q", err, output)
			}
			for i, file := range []string{"page-01", "page-02"} {
				data, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil {
					t.Fatal(err)
				}
				img, format, err := image.Decode(bytes.NewReader(data))
				if err != nil || "image/"+format != tc.mime {
					t.Fatalf("%s decode: %s, %v", file, format, err)
				}
				b := img.Bounds()
				if b.Dx() != PageEdge || b.Dy() != PageEdge*4/5 {
					t.Fatalf("%s dimensions %v", file, b)
				}
				// The upright first page has a red rectangle, the scanned second
				// page a green circle. Both include the point (50%, 62%).
				r, g, blue, _ := img.At(b.Dx()/2, b.Dy()*62/100).RGBA()
				if (i == 0 && (r < 2*g || r < 2*blue)) || (i == 1 && (g < 2*r || g < blue+blue/2)) {
					t.Fatalf("%s page order or document colors changed: (%d,%d,%d)", file, r, g, blue)
				}
			}
		})
	}
}
