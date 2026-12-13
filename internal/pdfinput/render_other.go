//go:build !windows && !darwin

package pdfinput

import (
	"context"
	"errors"
	"os/exec"
)

func (Renderer) command(context.Context, string, Limits) (*exec.Cmd, error) {
	return nil, errors.New("native PDF rendering requires macOS or Windows")
}
