package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/xjin6/kobashi/internal/pdfinput"
)

// go test runs outside the .app. Compile the exact bundled decoder only if a
// test exercises PDF input. A released executable never consults this hook.
func TestMain(m *testing.M) {
	if runtime.GOOS != "darwin" {
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "kobashi-test-pdf-")
	if err != nil {
		panic(err)
	}
	path := filepath.Join(dir, "kobashi-pdf")
	var build sync.Once
	var buildError error
	renderChatPDF = func(ctx context.Context, data []byte, limits pdfinput.Limits) ([]pdfinput.Page, error) {
		build.Do(func() {
			cmd := exec.Command("xcrun", "swiftc", "-O", "-target", "arm64-apple-macos12", "../../macos/pdf_renderer.swift", "-o", path)
			cmd.Stderr = os.Stderr
			buildError = cmd.Run()
		})
		if buildError != nil {
			return nil, buildError
		}
		return (pdfinput.Renderer{MacHelper: path}).Render(ctx, data, limits)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestChatPDFRendersTextAndScannedPagesInOrder(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("requires a supported native PDF decoder")
	}
	doc, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	url := "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(doc)
	for _, mime := range []string{"image/jpeg", "image/png"} {
		t.Run(mime, func(t *testing.T) {
			model := object{"capabilities": object{"supports": object{"vision": true}, "limits": object{"vision": object{"max_prompt_images": 2, "supported_media_types": []string{mime}}}}}
			var budget chatPDFBudget
			parts, err := expandChatPDF(t.Context(), url, model, &budget)
			if err != nil || len(parts) != 2 {
				t.Fatalf("render: %v, got %d pages", err, len(parts))
			}
			for i, p := range parts {
				link := str(nested(p, "image_url", "url"))
				encoded, ok := strings.CutPrefix(link, "data:"+mime+";base64,")
				if !ok {
					t.Fatal("wrong content type")
				}
				b, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					t.Fatal(err)
				}
				img, _, err := image.Decode(bytes.NewReader(b))
				if err != nil {
					t.Fatal(err)
				}
				if img.Bounds().Dx() != 1600 || img.Bounds().Dy() != 1280 {
					t.Fatal("page bounds", img.Bounds())
				}
				r, g, _, _ := img.At(800, 760).RGBA()
				if (i == 0 && r <= g*3) || (i == 1 && g <= r*3) {
					t.Fatalf("page %d: diagram missing or order/orientation changed: %d,%d", i+1, r, g)
				}
			}
			if _, err := expandChatPDF(t.Context(), url, model, &budget); err == nil {
				t.Error("multi-document page budget ignored")
			}
			obj(nested(model, "capabilities", "limits", "vision"))["max_prompt_images"] = 1
			if _, err := expandChatPDF(t.Context(), url, model, &chatPDFBudget{}); err == nil {
				t.Error("two-page PDF silently truncated")
			}
		})
	}
}
