package terminal

import "io"

// console is a running program and the terminal it runs in. startConsole makes one: a PTY on Linux and macOS, a pseudo
// console (ConPTY) on Windows. Read returns an error once the program ended and all its output was read.
type console interface {
	io.ReadWriteCloser
	resize(cols, rows int) error
	pid() int
	// wait returns the exit code (-1 when it isn't known). Called once, after Read ended.
	wait() int
	// hangUp asks the program to end, as closing its terminal does.
	hangUp() error
	// foreground is the command line of the program using the terminal, or nil.
	foreground() []string
}
