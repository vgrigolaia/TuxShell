// Package console runs a program in a terminal of its own: a PTY on Linux and macOS, a pseudo console (ConPTY) on Windows.
package console

import "io"

// Console is a running program and its terminal. Start makes one. Read returns an error once the program ended and all
// its output was read.
type Console interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	PID() int
	// Wait returns the exit code (-1 when it isn't known). Called once, after Read ended.
	Wait() int
	// HangUp asks the program to end, as closing its terminal does.
	HangUp() error
	// Foreground is the command line of the program using the terminal, or nil.
	Foreground() []string
}
