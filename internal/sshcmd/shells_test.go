package sshcmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/askpass"
	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/sshtest"
)

// The test binary doubles as the askpass helper, like the TuxShell binary.
func TestMain(m *testing.M) {
	if askpass.IsHelper() {
		os.Exit(askpass.Helper(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// savedPassword answers logins as internal/login does with a saved password.
type savedPassword struct{ env []string }

func (savedPassword) Target(int64) string { return "" }
func (a savedPassword) BeginQuiet(int64, string) ([]string, func(int), func()) {
	return a.env, func(int) {}, func() {}
}

// testShells is a host reached by the real ssh with a password, whose commands run in this computer's sh, and a count
// of its logins.
func testShells(t *testing.T) (Remote, *Shells, *atomic.Int32) {
	t.Helper()
	ssh, err := exec.LookPath(platform.SSHTool("ssh"))
	if err != nil {
		t.Skip("no ssh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to play the server")
	}
	const password = "correct horse 7" // gitleaks:allow
	logins := new(atomic.Int32)
	port := sshtest.Serve(t, password, func(command string, ch io.ReadWriteCloser, stderr io.Writer) int {
		logins.Add(1)
		_, _ = io.WriteString(ch, "Welcome!\n") // what a server's login files may print
		cmd := exec.Command(sh, "-c", command)
		in, _ := cmd.StdinPipe()
		cmd.Stdout, cmd.Stderr = ch, stderr
		if cmd.Start() != nil {
			return 127
		}
		go func() { _, _ = io.Copy(in, ch); in.Close() }()
		_ = cmd.Wait()
		return cmd.ProcessState.ExitCode()
	})
	dir := t.TempDir()
	base := "/tmp"
	if os.PathSeparator == '\\' {
		base = ""
	}
	sockets, err := os.MkdirTemp(base, "ts-") // short enough for a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	srv, err := askpass.Listen(sockets, func(r askpass.Request) askpass.Reply {
		if strings.Contains(r.Prompt, "password") {
			return askpass.Reply{Action: askpass.ActionAnswer, Answer: password}
		}
		return askpass.Reply{Action: askpass.ActionCancel}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	exe, _ := os.Executable()
	s := &Shells{Auth: savedPassword{askpass.Env(exe, srv.Path(), "t")}}
	args := append(batchOptions(""), "-F", "none", "-p", port, "-o", "PubkeyAuthentication=no", "-o", "IdentityAgent=none",
		"-o", "UserKnownHostsFile="+filepath.ToSlash(filepath.Join(dir, "known_hosts")), "-o", "GlobalKnownHostsFile=none",
		"-o", "StrictHostKeyChecking=no", "--", "root@127.0.0.1")
	r := Remote{ssh: ssh, args: args, shells: s, key: "k", hostID: 1}
	t.Cleanup(func() { s.Close("k") })
	return r, s, logins
}

func TestShellsOneLogin(t *testing.T) {
	r, s, logins := testShells(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	run := func(script string, in io.Reader) (string, string, error) {
		var out, errs bytes.Buffer
		err := r.Run(ctx, script, in, &out, &errs)
		return out.String(), errs.String(), err
	}

	if out, _, err := run("printf 'a b\n'\nprintf \"it's\"", nil); err != nil || out != "a b\nit's" {
		t.Fatalf("output %q, %v", out, err)
	}
	// Bytes of any kind survive both ways, whatever sizes they are read in.
	big := bytes.Repeat([]byte("0\n\x00\r\n12 tuxshell-\xff"), 40000)
	if out, _, err := run("exec cat", bytes.NewReader(big)); err != nil || out != string(big) {
		t.Fatalf("cat returned %d bytes, %v; want %d", len(out), err, len(big))
	}
	if out, _, err := run("exec cat", strings.NewReader("")); err != nil || out != "" {
		t.Fatalf("empty input: %q, %v", out, err)
	}
	var exit interface{ ExitCode() int }
	if _, errs, err := run("echo nope >&2; exit 17", nil); !errors.As(err, &exit) || exit.ExitCode() != 17 || errs != "nope\n" {
		t.Fatalf("exit: %v, stderr %q", err, errs)
	}
	// A script that ends before it read everything doesn't confuse the next one.
	if _, _, err := run("exit 3", bytes.NewReader(big)); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("early exit: %v", err)
	}
	if out, _, err := run("echo after", nil); err != nil || out != "after\n" {
		t.Fatalf("after an early exit: %q, %v", out, err)
	}
	if n := logins.Load(); n != 1 {
		t.Errorf("%d logins, want 1", n)
	}

	// A broken source must not look like the end of the file.
	broken := io.MultiReader(strings.NewReader("half"), errReader{})
	if _, _, err := run("cat >/dev/null", broken); !errors.Is(err, errBroken) {
		t.Errorf("broken input: %v", err)
	}
	// Closing the host's last tab leaves nothing connected.
	if _, _, err := run("true", nil); err != nil {
		t.Fatal(err)
	}
	s.Close("k")
	if len(s.open)+len(s.idle) != 0 {
		t.Errorf("still open: %d, idle: %d", len(s.open), len(s.idle))
	}
}

func TestShellsCancel(t *testing.T) {
	r, s, logins := testShells(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(1500*time.Millisecond, cancel)
	start := time.Now()
	if err := r.Run(ctx, "sleep 30", nil, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("cancelling took %v", d)
	}
	if len(s.open) != 0 {
		t.Error("a cancelled login stayed open")
	}
	if err := r.Run(context.Background(), "true", nil, nil, nil); err != nil || logins.Load() != 2 {
		t.Errorf("next one: %v, %d logins", err, logins.Load())
	}
}

// Without a password nothing hangs or asks: it fails like ssh does.
func TestShellsNoLogin(t *testing.T) {
	r, s, _ := testShells(t)
	s.Auth = nil
	var errs bytes.Buffer
	err := r.Run(context.Background(), "true", nil, nil, &errs)
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 255 || !strings.Contains(errs.String(), "Permission denied") {
		t.Errorf("err = %v, stderr %q", err, errs.String())
	}
}

var errBroken = errors.New("broken")

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errBroken }
