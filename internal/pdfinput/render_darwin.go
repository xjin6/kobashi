package pdfinput

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

const rendererTimeout = 30 * time.Second

func (renderer Renderer) command(ctx context.Context, dir string, limits Limits) (*exec.Cmd, error) {
	path := renderer.MacHelper
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		// The Go service lives at Contents/Resources/bin/kobashi-arm64.
		path = filepath.Join(filepath.Dir(exe), "..", "..", "Helpers", "kobashi-pdf")
	}
	cmd := exec.CommandContext(ctx, path, strconv.Itoa(limits.MaxPages), strconv.Itoa(limits.MaxPageBytes), strconv.Itoa(limits.MaxTotalBytes), limits.MIME, strconv.Itoa(PageEdge))
	cmd.Dir = dir
	cmd.Env = []string{"TMPDIR=" + dir}
	return cmd, nil
}
