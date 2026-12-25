package terminal

import (
	"errors"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/applock"
)

// While the app lock is on and locked, no session starts and nothing is typed into one.
func TestLockedRefusesSessions(t *testing.T) {
	dir := t.TempDir()
	lock := applock.NewService(dir, dir, nil)
	if err := lock.Enable("hunter22", applock.DefaultOptions); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Disable("hunter22") })
	lock.Lock()
	svc := NewService(func(string, any) {}, nil, func() string { return "/bin/sh" })
	if _, err := svc.StartShell(80, 24); !errors.Is(err, applock.ErrLocked) {
		t.Fatalf("StartShell while locked: %v", err)
	}
	if err := svc.Write("any", "ls\n"); !errors.Is(err, applock.ErrLocked) {
		t.Fatalf("Write while locked: %v", err)
	}
	if err := lock.Unlock("hunter22"); err != nil {
		t.Fatal(err)
	}
	if err := applock.Guard(); err != nil {
		t.Fatal(err)
	}
}
