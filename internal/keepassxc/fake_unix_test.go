//go:build !windows

package keepassxc

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func startFake(t *testing.T, f *fakeKeePassXC) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the fake listens where KeePassXC does on Linux")
	}
	dir, err := os.MkdirTemp("", "kpxc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	sock := filepath.Join(dir, "app", "org.keepassxc.KeePassXC", socketName)
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.handle(t, c)
		}
	}()
}
