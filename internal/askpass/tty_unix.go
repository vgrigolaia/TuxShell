//go:build !windows

package askpass

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// hideOrFail: without a way to hide it, a password is still asked for, as before.
const hideOrFail = false

// restrict makes the socket usable by this user only.
func restrict(path string) error { return os.Chmod(path, 0o600) }

// openTTY opens the controlling terminal for reading and writing.
func openTTY() (in, out *os.File, err error) {
	if out, err = os.OpenFile("/dev/tty", os.O_WRONLY, 0); err != nil {
		return nil, nil, err
	}
	if in, err = os.OpenFile("/dev/tty", os.O_RDWR, 0); err != nil {
		out.Close()
		return nil, nil, err
	}
	return in, out, nil
}

// gone reports whether no process has this id.
func gone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// lineInput prepares the terminal for typing a line, hidden unless echo is set, and returns a function that restores it.
func lineInput(fd int, echo bool) (func(), error) {
	if echo {
		return func() {}, nil
	}
	old, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return nil, err
	}
	t := *old
	t.Lflag &^= unix.ECHO
	t.Lflag |= unix.ICANON
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &t); err != nil {
		return nil, err
	}
	return func() { _ = unix.IoctlSetTermios(fd, ioctlSetTermios, old) }, nil
}
