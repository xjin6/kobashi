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
