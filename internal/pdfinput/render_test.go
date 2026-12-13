package pdfinput

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPDFCancellationRemovesScratch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	doc, err := os.ReadFile(filepath.Join("..", "bridge", "testdata", "document-two-pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = (Renderer{}).Render(ctx, doc, Limits{MaxPages: 2, MaxPageBytes: MaxPageBytes, MaxTotalBytes: MaxTotalBytes, MIME: "image/png"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("cancelled PDF left transient files", err, entries)
	}
}

func TestRenderedPageCountIgnoresWindowsProgressEnvelope(t *testing.T) {
	for _, output := range []string{"2\n", "#< CLIXML\r\n2\r\n<Objs>progress</Objs>\r\n"} {
		if count, err := renderedPageCount(output); err != nil || count != 2 {
			t.Fatalf("page count %q: %d, %v", output, count, err)
		}
	}
	for _, output := range []string{"", "0\n", "2\n3\n", "13\n"} {
		if _, err := renderedPageCount(output); err == nil {
			t.Fatalf("invalid page count was accepted: %q", output)
		}
	}
}
