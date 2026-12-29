package tunnels

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/askpass"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/sshcmd"
	"github.com/vgrigolaia/tuxshell/internal/sshtest"
)

// The test binary doubles as the askpass helper, like the TuxShell binary.
func TestMain(m *testing.M) {
	if askpass.IsHelper() {
		os.Exit(askpass.Helper(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// savedPassword answers logins as internal/login does with a saved password; with env nil the host has none.
type savedPassword struct {
	env   []string
	ended chan struct{}
}

func (savedPassword) Target(int64) string { return "" }
func (a savedPassword) BeginQuiet(int64, string) ([]string, func(int), func()) {
	return a.env, func(int) {}, func() { a.ended <- struct{}{} }
}

// realSSH runs the system's ssh against a test server.
type realSSH struct {
	fakeSSH
	ssh  string
	args []string
}

func (r *realSSH) TunnelCommand(_ int64, f sshcmd.Forward) (*exec.Cmd, error) {
	return exec.Command(r.ssh, append([]string{"-N", "-T", "-o", "BatchMode=yes", "-o", "ExitOnForwardFailure=yes", f[0], f[1]}, r.args...)...), nil
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// Where ssh can't share a terminal's connection, a tunnel logs in with the saved password.
func TestRealSSHSavedPasswordTunnel(t *testing.T) {
	ssh, err := exec.LookPath(platform.SSHTool("ssh"))
	if err != nil {
		t.Skip("no ssh")
	}
	const password = "correct horse 7" // gitleaks:allow
	sshPort := sshtest.Serve(t, password, func(string, io.ReadWriteCloser, io.Writer) int { return 1 })
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); c.Close() }()
		}
	}()

	base := "/tmp" // short enough for a socket
	if os.PathSeparator == '\\' {
		base = ""
	}
	sockets, err := os.MkdirTemp(base, "ts-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockets)
	srv, err := askpass.Listen(sockets, func(r askpass.Request) askpass.Reply {
		if strings.Contains(r.Prompt, "password") {
			return askpass.Reply{Action: askpass.ActionAnswer, Answer: password}
		}
		return askpass.Reply{Action: askpass.ActionCancel}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	exe, _ := os.Executable()

	startWait = 4 * time.Second
	local := freePort(t)
	store := &memStore{list: map[int64]hosts.Tunnel{1: {ID: 1, HostID: 7, Kind: "local", BindPort: local, TargetHost: "127.0.0.1", TargetPort: echo.Addr().(*net.TCPAddr).Port}}}
	s := NewService(store, &realSSH{ssh: ssh, args: []string{"-F", "none", "-p", sshPort, "-o", "PubkeyAuthentication=no", "-o", "IdentityAgent=none",
		"-o", "UserKnownHostsFile=" + filepath.ToSlash(filepath.Join(t.TempDir(), "known_hosts")), "-o", "GlobalKnownHostsFile=none",
		"-o", "StrictHostKeyChecking=no", "--", "root@127.0.0.1"}}, func() {})

	ended := make(chan struct{}, 1)
	waitEnded := func() {
		t.Helper()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatal("the password session didn't end")
		}
	}
	UseSavedPasswords(s, savedPassword{ended: ended})
	if err := s.Start(1); err == nil || !strings.Contains(err.Error(), "Save the host's password") {
		t.Fatalf("without a password: %v", err)
	}
	waitEnded()

	UseSavedPasswords(s, savedPassword{env: askpass.Env(exe, srv.Path(), "t"), ended: ended})
	if err := s.Start(1); err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(local))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(c, "hello")
	got := make([]byte, 5)
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "hello" {
		t.Fatalf("through the tunnel: %q, %v", got, err)
	}

	// The port is taken now, which isn't a refused login.
	store.list[2] = hosts.Tunnel{ID: 2, HostID: 7, Kind: "dynamic", BindPort: local}
	if err := s.Start(2); err == nil || !strings.Contains(err.Error(), "local port") {
		t.Errorf("port in use: %v", err)
	}
	if runtime.GOOS != "windows" { // there ssh isn't started for it
		waitEnded()
	}

	s.Stop(1)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the password session outlived the tunnel")
	}
}

func TestExplainPort(t *testing.T) {
	msg := "bind [127.0.0.1]:80: Permission denied\r\nchannel_setup_fwd_listener_tcpip: cannot listen to port: 80\r\n"
	if refused(msg) || !strings.Contains(explain(msg, nil), "doesn't allow") {
		t.Errorf("explain = %q", explain(msg, nil))
	}
}
