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
	return openWith(t, path, func(s *hosts.Serial) { s.LineDelay = 0 })
}

func openWith(t *testing.T, path string, change func(*hosts.Serial)) console.Console {
	t.Helper()
	s := hosts.DefaultSerial()
	s.Port = path
	change(&s)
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
	if _, err := con.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(device, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the device didn't get what was pasted (%v)", err)
	}

	if _, err := con.Write(bytes.Repeat(want, 10)); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { _, err := con.Read(make([]byte, 10)); ended <- err }()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	_ = con.HangUp()
	if d := time.Since(start); d > time.Second {
		t.Errorf("HangUp took %v", d)
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Error("Read after HangUp gave no error")
		}
	case <-time.After(5 * time.Second):
		t.Error("HangUp didn't end Read")
	}
	// On Linux dropping the output wakes a write to a real port, but not to a pretend one.
	device.Close()
	select {
	case <-con.(*port).sent:
	case <-time.After(5 * time.Second):
		t.Error("HangUp didn't end the write")
	}
}

// With a pause set, pasted lines arrive one at a time, typing isn't slowed down, and Ctrl+C drops the rest.
func TestSerialSlowPaste(t *testing.T) {
	device, path := line(t)
	const pause = 40 * time.Millisecond
	con := openWith(t, path, func(s *hosts.Serial) { s.LineDelay = int(pause / time.Millisecond) })
	read := func(want string) {
		t.Helper()
		got := make([]byte, len(want))
		if _, err := io.ReadFull(device, got); err != nil || string(got) != want {
			t.Fatalf("device got %q, %v; want %q", got, err, want)
		}
	}
	write := func(s string) {
		t.Helper()
		start := time.Now()
		if _, err := con.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > pause {
			t.Errorf("Write waited %v", d)
		}
	}

	start := time.Now()
	write("one\rtwo\r\nthree\r")
	read("one\r")
	read("two\r\n")
	if d := time.Since(start); d < pause {
		t.Errorf("the second line came after %v", d)
	}
	read("three\r")
	if d := time.Since(start); d < 2*pause {
		t.Errorf("three lines took %v", d)
	}

	write(strings.Repeat("vlan 10\r", 1000))
	read("vlan 10\r")
	write("\x03")
	write("exit\r")
	var got []byte
	for buf := make([]byte, 100); !bytes.HasSuffix(got, []byte("exit\r")); {
		n, err := device.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, buf[:n]...)
	}
	if n := bytes.Count(got, []byte("vlan")); n > 20 || !bytes.HasSuffix(got, []byte("\x03exit\r")) {
		t.Errorf("after Ctrl+C %d more lines came: %q", n, got[max(0, len(got)-40):])
	}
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
