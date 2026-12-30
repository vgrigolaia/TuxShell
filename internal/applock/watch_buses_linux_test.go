package applock

import (
	"bufio"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// bus starts a private D-Bus and returns its address and a way to stop it.
func bus(t *testing.T) (string, func()) {
	t.Helper()
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip("no dbus-daemon here:", err)
	}
	stop := func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	t.Cleanup(stop)
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Skip("dbus-daemon doesn't start here:", err)
	}
	return strings.TrimSpace(addr), stop
}

// Quitting closes both buses, and losing one of them keeps the other: neither may crash TuxShell.
func TestWatchScreen(t *testing.T) {
	session, stopSession := bus(t)
	system, _ := bus(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", session)
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", system)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	locked := make(chan struct{}, 100)
	ended := make(chan struct{})
	go func() {
		watchScreen(ctx, func() { locked <- struct{}{} })
		close(ended)
	}()

	send := func(addr, name string) {
		t.Helper()
		conn, err := dbus.Connect(addr)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		// Again and again: the watcher may still be connecting.
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			if err := conn.Emit("/test", name, true); err != nil {
				t.Fatal(err)
			}
			select {
			case <-locked:
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		t.Fatalf("%s didn't lock", name)
	}
	send(session, "org.gnome.ScreenSaver.ActiveChanged")
	send(system, "org.freedesktop.login1.Manager.PrepareForSleep")

	stopSession()
	time.Sleep(100 * time.Millisecond)
	for len(locked) > 0 {
		<-locked
	}
	send(system, "org.freedesktop.login1.Manager.PrepareForSleep")

	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("still watching after quitting")
	}
}
