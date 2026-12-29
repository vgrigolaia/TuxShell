package keepassxc

import (
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// startFake listens on a pipe named like KeePassXC names it: "/<name>_<user>".
func startFake(t *testing.T, f *fakeKeePassXC) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(pipes + "/" + socketName + "_tuxshell-test")
	if err != nil {
		t.Fatal(err)
	}
	listen := func() (windows.Handle, error) {
		return windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
			windows.PIPE_UNLIMITED_INSTANCES, 1<<16, 1<<16, 0, nil)
	}
	h, err := listen()
	if err != nil {
		t.Fatal(err)
	}
	var stopping atomic.Bool
	var running sync.WaitGroup
	running.Go(func() {
		for {
			if err := windows.ConnectNamedPipe(h, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) || stopping.Load() {
				_ = windows.CloseHandle(h)
				return
			}
			conn := os.NewFile(uintptr(h), "fake KeePassXC")
			running.Go(func() { f.handle(t, conn) })
			if h, err = listen(); err != nil {
				return
			}
		}
	})
	t.Cleanup(func() { // the next test must not find it
		stopping.Store(true)
		// Closing h wouldn't end the wait for a client; a client does.
		for range 500 {
			c, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
			if err == nil {
				running.Wait()
				_ = windows.CloseHandle(c)
				return
			}
			time.Sleep(10 * time.Millisecond) // it is between two clients
		}
		t.Error("the fake KeePassXC didn't stop")
	})
}
