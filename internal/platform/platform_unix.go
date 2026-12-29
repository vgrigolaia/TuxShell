//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"syscall"
)

// Shell is the program for local tabs and its arguments: shell when it's set, else $SHELL.
func Shell(shell string) (string, []string) {
	if shell == "" {
		shell = os.Getenv("SHELL")
	}
	if shell == "" {
		shell = "/bin/sh"
	}
	return shell, []string{"-l"}
}

// SSHTool is the program to run for one of OpenSSH's (ssh, ssh-keygen): the one on PATH.
func SSHTool(name string) string { return name }

// NoWindow only matters on Windows; it returns cmd.
func NoWindow(cmd *exec.Cmd) *exec.Cmd { return cmd }

// Detach runs cmd in a session of its own, without a terminal to ask on.
func Detach(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

// Terminate asks a process to end.
func Terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
