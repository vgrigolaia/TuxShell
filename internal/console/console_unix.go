//go:build !windows

package console

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

type unixConsole struct {
	*os.File
	cmd *exec.Cmd
}

// Start runs cmd in a new terminal.
func Start(cmd *exec.Cmd, cols, rows int) (Console, error) {
	ptmx, err := pty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return nil, err
	}
	return &unixConsole{File: ptmx, cmd: cmd}, nil
}

func winsize(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(max(cols, 1)), Rows: uint16(max(rows, 1))}
}

func (c *unixConsole) Resize(cols, rows int) error { return pty.Setsize(c.File, winsize(cols, rows)) }

func (c *unixConsole) PID() int { return c.cmd.Process.Pid }

func (c *unixConsole) Wait() int {
	err := c.cmd.Wait()
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func (c *unixConsole) HangUp() error { return c.cmd.Process.Signal(syscall.SIGHUP) }

func (c *unixConsole) Foreground() []string { return foregroundArgs(c.File) }
