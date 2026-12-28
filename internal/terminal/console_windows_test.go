package terminal

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cmdExe(args ...string) *exec.Cmd {
	return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), args...)
}

// all reads the console until it ends.
func all(t *testing.T, c console) string {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(c)
		done <- string(b)
	}()
	select {
	case s := <-done:
		return s
	case <-time.After(20 * time.Second):
		t.Fatal("the console never ended")
		return ""
	}
}

func TestConsoleOutputAndExitCode(t *testing.T) {
	cmd := cmdExe("/c", "echo %GREETING%& exit 7")
	cmd.Env = append(os.Environ(), "GREETING=gamarjoba")
	c, err := startConsole(cmd, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if out := all(t, c); !strings.Contains(out, "gamarjoba") {
		t.Errorf("output %q", out)
	}
	if code := c.wait(); code != 7 {
		t.Errorf("exit code %d, want 7", code)
	}
	if err := c.Close(); err != nil {
		t.Error(err)
	}
}

func TestConsoleInputAndResize(t *testing.T) {
	c, err := startConsole(cmdExe("/q"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.resize(100, 30); err != nil {
		t.Error(err)
	}
	if _, err := c.Write([]byte("set /a 6*7000\r\nexit 3\r\n")); err != nil {
		t.Fatal(err)
	}
	if out := all(t, c); !strings.Contains(out, "42000") {
		t.Errorf("output %q", out)
	}
	if code := c.wait(); code != 3 {
		t.Errorf("exit code %d, want 3", code)
	}
	_ = c.Close()
}

func TestConsoleHangUp(t *testing.T) {
	c, err := startConsole(cmdExe("/q"), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.hangUp(); err != nil {
		t.Fatal(err)
	}
	all(t, c)
	c.wait()
	_ = c.Close()
	if err := c.resize(90, 20); err != nil {
		t.Errorf("resize after the end: %v", err)
	}
}

// A bare name would be looked up in the current folder first.
func TestConsoleNeedsFullPath(t *testing.T) {
	if _, err := startConsole(&exec.Cmd{Path: "cmd.exe", Args: []string{"cmd.exe"}}, 80, 24); err == nil {
		t.Error("started a program without its full path")
	}
}
