package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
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
	if runtime.GOOS == "windows" {
		// The pdfinput package exercises the real Windows PowerShell / WinRT
		// decoder. Bridge tests use deterministic in-memory pages so parallel
		// package execution does not launch competing first-use PowerShell hosts.
		fixtures := map[string][]pdfinput.Page{}
		for _, mime := range []string{"image/jpeg", "image/png"} {
			pages := []pdfinput.Page{}
			for _, fill := range []color.NRGBA{{R: 210, G: 30, B: 25, A: 255}, {R: 20, G: 130, B: 65, A: 255}} {
				canvas := image.NewNRGBA(image.Rect(0, 0, pdfinput.PageEdge, pdfinput.PageEdge*4/5))
				draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: fill}, image.Point{}, draw.Src)
				var encoded bytes.Buffer
				if mime == "image/jpeg" {
					if err := jpeg.Encode(&encoded, canvas, &jpeg.Options{Quality: 90}); err != nil {
						panic(err)
					}
				} else if err := png.Encode(&encoded, canvas); err != nil {
					panic(err)
				}
				pages = append(pages, pdfinput.Page{Data: encoded.Bytes(), MIME: mime})
			}
			fixtures[mime] = pages
		}
		renderChatPDF = func(ctx context.Context, data []byte, limits pdfinput.Limits) ([]pdfinput.Page, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if len(data) > pdfinput.MaxFileBytes || !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
				return nil, errors.New("invalid or oversized inline PDF")
			}
			pages := fixtures[limits.MIME]
			if len(pages) == 0 || limits.MaxPages < len(pages) {
				return nil, errors.New("PDF exceeds the remaining page limit")
			}
			out := make([]pdfinput.Page, len(pages))
			remaining := limits.MaxTotalBytes
			for i, page := range pages {
				if len(page.Data) > limits.MaxPageBytes || len(page.Data) > remaining {
					return nil, errors.New("rendered PDF exceeds the image-size budget")
				}
				out[i] = pdfinput.Page{Data: append([]byte(nil), page.Data...), MIME: page.MIME}
				remaining -= len(page.Data)
			}
			return out, nil
		}
		os.Exit(m.Run())
	}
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
