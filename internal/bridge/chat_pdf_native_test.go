//go:build darwin || (windows && kobashi_native_pdf)

package bridge

import (
	"bytes"
	"encoding/base64"
	"image"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/xjin6/kobashi/internal/pdfinput"
)

// On Windows run serially in a separate test process, after the decoder tests:
// go test -p 1 -parallel 1 -count=1 -tags=kobashi_native_pdf -run '^TestNativePDFGateway$' ./internal/bridge
func TestNativePDFGateway(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The ordinary Windows bridge suite deliberately uses synthetic pages.
		previous := renderChatPDF
		t.Cleanup(func() { renderChatPDF = previous })
		renderChatPDF = (pdfinput.Renderer{}).Render
	}
	doc, err := os.ReadFile("testdata/document-two-pages.pdf")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Copilot-Vision-Request") != "true" || r.URL.Path != "/chat/completions" {
			t.Fatal("wrong vision negotiation or route")
		}
		body, err := readObject(r.Body, 24<<20)
		if err != nil {
			t.Fatal(err)
		}
		turns := arr(body["messages"])
		if len(turns) != 1 {
			t.Fatal("expected one user message")
		}
		parts := arr(obj(turns[0])["content"])
		if len(parts) != 2 {
			t.Fatalf("expected both pages, got %d parts", len(parts))
		}
		for i, part := range parts {
			_, payload, ok := strings.Cut(str(nested(part, "image_url", "url")), ",")
			if !ok || obj(part)["type"] != "image_url" {
				t.Fatalf("page %d missing", i+1)
			}
			raw, err := base64.StdEncoding.DecodeString(payload)
			if err != nil {
				t.Fatal(err)
			}
			img, _, err := image.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			b := img.Bounds()
			if b.Dx() != pdfinput.PageEdge || b.Dy() != pdfinput.PageEdge*4/5 {
				t.Fatal("unexpected page size", b)
			}
			// The printed first page has a red rectangle, the scanned second
			// page a green circle. Both sit below a dark title on white paper.
			red, green, blue, _ := img.At(b.Dx()/2, b.Dy()*62/100).RGBA()
			if (i == 0 && (red < 2*green || red < 2*blue)) || (i == 1 && (green < 2*red || green < blue+blue/2)) {
				t.Fatalf("page %d color/order mismatch (%d,%d,%d)", i+1, red, green, blue)
			}
			dark := 0
			for y := b.Dy() / 10; y < b.Dy()/4; y += 3 {
				for x := b.Dx() / 20; x < b.Dx()*3/4; x += 3 {
					r, g, b, _ := img.At(x, y).RGBA()
					if r < 30000 && g < 30000 && b < 30000 {
						dark++
					}
				}
			}
			if dark < 10 {
				t.Fatalf("page %d top title not rendered", i+1)
			}
			r, g, bl, _ := img.At(b.Dx()/10, b.Dy()*62/100).RGBA()
			if min(r, g, bl) < 55000 {
				t.Fatalf("page %d color outside diagram", i+1)
			}
		}
		return response(200, object{"choices": []any{object{"message": object{"content": "ok"}, "finish_reason": "stop"}}}), nil
	})
	pdf := object{"inlineData": object{"mimeType": "application/pdf", "data": base64.StdEncoding.EncodeToString(doc)}}
	result := antigravityCall(t, a, "POST", "/v1beta/models/gemini-4-neon:generateContent", object{"contents": []any{object{"role": "user", "parts": []any{pdf}}}})
	if result.Code != 200 || calls != 1 {
		t.Fatal("unexpected gateway result", result.Code, calls, result.Body.String())
	}
}
