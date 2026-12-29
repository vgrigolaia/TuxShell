package keepassxc

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/vgrigolaia/tuxshell/internal/platform"
)

const pipes = `\\.\pipe\`

// connect opens KeePassXC's named pipe, or returns nil. Its name ends with the user's name, but any user of this computer
// may create a pipe with that name, so only one of a program that runs as us counts.
func connect(ctx context.Context) stream {
	for _, name := range pipeNames() {
		if c := openPipe(ctx, pipes+name); c != nil {
			return c
		}
	}
	return nil
}

// pipeNames lists KeePassXC's pipes, every user's. (The list is used rather than %USERNAME%, which KeePassXC writes
// differently when it has letters outside the system's code page.)
func pipeNames() []string {
	pattern, err := windows.UTF16PtrFromString(pipes + "*")
	if err != nil {
		return nil
	}
	var names []string
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(pattern, &d)
	if err != nil {
		return nil
	}
	defer func() { _ = windows.FindClose(h) }()
	for ; err == nil; err = windows.FindNextFile(h, &d) {
		if name := windows.UTF16ToString(d.FileName[:]); strings.HasPrefix(strings.TrimLeft(name, `/\`), socketName) {
			names = append(names, name)
		}
	}
	return names
}

func openPipe(ctx context.Context, path string) stream {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	for {
		// Whoever has the pipe may learn who we are, but not act as us.
		h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err == nil {
			var pid uint32
			if windows.GetNamedPipeServerProcessId(h, &pid) != nil || !platform.OurProcess(pid) {
				_ = windows.CloseHandle(h)
				return nil
			}
			return os.NewFile(uintptr(h), path)
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
}
