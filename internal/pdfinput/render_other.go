//go:build !windows && !darwin

package pdfinput

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

const rendererTimeout = 30 * time.Second

func (Renderer) command(context.Context, string, Limits) (*exec.Cmd, error) {
	return nil, errors.New("native PDF rendering requires macOS or Windows")
}
