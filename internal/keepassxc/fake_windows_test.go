package keepassxc

import (
	"errors"
	"os"
	"testing"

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
	go func() { // until the test program ends
		for {
			if err := windows.ConnectNamedPipe(h, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
				return
			}
			go f.handle(t, os.NewFile(uintptr(h), "fake KeePassXC"))
			if h, err = listen(); err != nil {
				return
			}
		}
	}()
}
