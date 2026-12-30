//go:build !windows

package serial

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/vgrigolaia/tuxshell/internal/console"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// line is a pair of terminals that plays a cable: the device's end and the path of ours.
func line(t *testing.T) (*os.File, string) {
	t.Helper()
	device, ours, err := pty.Open()
	if err != nil {
		t.Skip("no terminals here:", err)
	}
	t.Cleanup(func() { device.Close(); ours.Close() })
	return device, ours.Name()
}

func open(t *testing.T, path string) console.Console {
	t.Helper()
	s := hosts.DefaultSerial()
	s.Port = path
	con, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = con.HangUp() })
	hello := make([]byte, 200)
	n, err := con.Read(hello)
	if want := "Connected to " + path + " · 9600 8N1."; err != nil || !strings.HasPrefix(string(hello[:n]), want) {
		t.Fatalf("starts with %q, %v", hello[:n], err)
	}
	return con
}

func TestSerialSession(t *testing.T) {
	device, path := line(t)
	con := open(t, path)

	// Both directions, and nothing changed on the way (no echo, no line ending changes).
	if _, err := con.Write([]byte("show version\r")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 13)
	if _, err := io.ReadFull(device, got); err != nil || string(got) != "show version\r" {
		t.Fatalf("device got %q, %v", got, err)
	}
	if _, err := device.WriteString("Switch>\r\n"); err != nil {
		t.Fatal(err)
	}
	got = make([]byte, 9)
	if _, err := io.ReadFull(con, got); err != nil || string(got) != "Switch>\r\n" {
		t.Fatalf("we got %q, %v", got, err)
	}

	// Closing the tab ends a waiting read, and the port can be opened again at once.
	ended := make(chan error, 1)
	go func() { _, err := con.Read(make([]byte, 10)); ended <- err }()
	time.Sleep(50 * time.Millisecond)
	if err := con.HangUp(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Error("Read after HangUp gave no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("HangUp didn't end Read")
	}
	if code := con.Wait(); code != 0 {
		t.Errorf("exit code %d after closing", code)
	}
	if _, err := con.Write([]byte("x")); err == nil {
		t.Error("wrote to a closed port")
	}
	open(t, path)
}

// A long paste reaches the device whole, and doesn't keep the tab from closing when the device stopped reading.
func TestSerialLongWrite(t *testing.T) {
	device, path := line(t)
	con := open(t, path)
	want := bytes.Repeat([]byte("interface vlan 10\r"), 2000)
	sent := make(chan error, 1)
	go func() { _, err := con.Write(want); sent <- err }()
	got := make([]byte, len(want))
	if _, err := io.ReadFull(device, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the device didn't get what was pasted (%v)", err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}

	go func() { _, err := con.Write(bytes.Repeat(want, 10)); sent <- err }()
	ended := make(chan error, 1)
	go func() { _, err := con.Read(make([]byte, 10)); ended <- err }()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	_ = con.HangUp()
	if d := time.Since(start); d > time.Second {
		t.Errorf("HangUp took %v", d)
	}
	wait := func(what string, done chan error) {
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("the %s gave no error", what)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("HangUp didn't end the %s", what)
		}
	}
	wait("read", ended)
	// On Linux dropping the output wakes a write to a real port, but not to a pretend one.
	device.Close()
	wait("write", sent)
}

func TestSerialUnplugged(t *testing.T) {
	device, path := line(t)
	con := open(t, path)
	device.Close()
	out, _ := io.ReadAll(con)
	if !strings.Contains(string(out), path+" is gone") {
		t.Errorf("terminal says %q", out)
	}
	if code := con.Wait(); code != 255 {
		t.Errorf("exit code %d, want 255", code)
	}
}

func TestSerialErrors(t *testing.T) {
	plain := t.TempDir() + "/file"
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/dev/tuxshell-none": "isn't there",
		"COM3":               "isn't a port of this computer",
		plain:                "can't be opened",
	} {
		s := hosts.DefaultSerial()
		s.Port = path
		if _, err := Open(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Open(%s) = %v, want %q", path, err, want)
		}
	}
}

func TestOnlyUSB(t *testing.T) {
	built, a, b := Port{Path: "/dev/ttyS0"}, Port{Path: "/dev/ttyUSB0", USB: true}, Port{Path: "/dev/ttyUSB1", USB: true}
	if _, err := onlyUSB([]Port{built}); err == nil {
		t.Error("chose a built-in port")
	}
	if p, err := onlyUSB([]Port{built, a}); err != nil || p != a.Path {
		t.Errorf("one adapter: %q, %v", p, err)
	}
	if _, err := onlyUSB([]Port{a, b}); err == nil || !strings.Contains(err.Error(), "ttyUSB1") {
		t.Errorf("two adapters: %v", err)
	}
}
