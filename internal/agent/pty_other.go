//go:build !linux

package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"

	"helm/internal/ws"
)

// Only Linux has the real terminal for now; macOS and Windows keep the line-based one.
func ptyAvailable() bool { return false }

func startPTY(cmd *exec.Cmd, cols, rows uint16) (*os.File, error) {
	return nil, errors.New("no pseudo-terminal on this system")
}

func ptyResize(master *os.File, cols, rows uint16) error { return nil }

func (a *Agent) openPTYTerminal(ctx context.Context, c *ws.Conn) error {
	return errors.New("no pseudo-terminal on this system")
}
