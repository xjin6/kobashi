// Package pdfinput converts an inline PDF into ordered page images for vision
// models whose Chat endpoint cannot accept a document content part.
package pdfinput

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	MaxFileBytes  = 16 << 20
	MaxPages      = 12
	MaxPageBytes  = 4 << 20
	MaxTotalBytes = 16 << 20
	PageEdge      = 1600
)

type Limits struct {
	MaxPages, MaxPageBytes, MaxTotalBytes int
	MIME                                  string
}

type Page struct {
	Data []byte
	MIME string
}

func renderedPageCount(output string) (int, error) {
	count := 0
	for _, line := range strings.Split(output, "\n") {
		value, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			continue
		}
		if value < 1 || value > MaxPages || count != 0 {
			return 0, errors.New("PDF renderer returned an invalid page count")
		}
		count = value
	}
	if count == 0 {
		return 0, errors.New("PDF renderer returned an invalid page count")
	}
	return count, nil
}

var workers = make(chan struct{}, 2)

// Renderer uses the installed system decoder. A test may supply the path to a
// separately compiled copy of the bundled macOS helper.
type Renderer struct{ MacHelper string }

func (renderer Renderer) Render(parent context.Context, data []byte, limits Limits) ([]Page, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if len(data) > MaxFileBytes || !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, errors.New("invalid or oversized inline PDF")
	}
	if limits.MaxPages < 1 || limits.MaxPages > MaxPages ||
		limits.MaxPageBytes < 1 || limits.MaxPageBytes > MaxPageBytes ||
		limits.MaxTotalBytes < 1 || limits.MaxTotalBytes > MaxTotalBytes ||
		(limits.MIME != "image/jpeg" && limits.MIME != "image/png") {
		return nil, errors.New("invalid PDF rendering limits")
	}
	ctx, cancel := context.WithTimeout(parent, rendererTimeout)
	defer cancel()
	select {
	case workers <- struct{}{}:
		defer func() { <-workers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "kobashi-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err = os.WriteFile(filepath.Join(dir, "input.pdf"), data, 0600); err != nil {
		return nil, err
	}
	cmd, err := renderer.command(ctx, dir, limits)
	if err != nil {
		return nil, err
	}
	var result bytes.Buffer
	cmd.Stdout = &result
	cmd.WaitDelay = time.Second
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var failure *exec.ExitError
		if errors.As(err, &failure) {
			switch failure.ExitCode() {
			case 3:
				return nil, errors.New("the PDF is encrypted, damaged, or contains no readable pages")
			case 4:
				return nil, fmt.Errorf("PDF exceeds the remaining page limit (%d); attach a smaller page range", limits.MaxPages)
			case 5:
				return nil, errors.New("rendered PDF exceeds the model or request image-size budget; attach a smaller page range")
			}
		}
		return nil, errors.New("the local PDF renderer could not render this document")
	}
	count, err := renderedPageCount(result.String())
	if err != nil || count > limits.MaxPages {
		return nil, errors.New("PDF renderer returned an invalid page count")
	}
	pages := make([]Page, 0, count)
	remaining := limits.MaxTotalBytes
	for i := 1; i <= count; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, fmt.Sprintf("page-%02d", i))
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > int64(min(remaining, limits.MaxPageBytes)) {
			return nil, errors.New("invalid or oversized rendered PDF page")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || "image/"+format != limits.MIME || config.Width < 1 || config.Height < 1 || max(config.Width, config.Height) > PageEdge {
			return nil, errors.New("PDF renderer returned an invalid page image")
		}
		pages = append(pages, Page{Data: b, MIME: limits.MIME})
		remaining -= len(b)
	}
	return pages, nil
}
