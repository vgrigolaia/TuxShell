package login

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/vgrigolaia/tuxshell/internal/console"
)

// passwordServer is an SSH server on this computer that takes one password and answers any command with LOGGED_IN.
func passwordServer(t *testing.T, password string) (port string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	conf := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, got []byte) (*ssh.Permissions, error) {
		if string(got) != password {
			return nil, os.ErrPermission
		}
		return nil, nil
	}}
	conf.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSSH(c, conf)
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

func serveSSH(c net.Conn, conf *ssh.ServerConfig) {
	defer c.Close()
	_, chans, reqs, err := ssh.NewServerConn(c, conf)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		for r := range creqs {
			_ = r.Reply(true, nil)
			if r.Type == "exec" || r.Type == "shell" {
				_, _ = ch.Write([]byte("LOGGED_IN\r\n"))
				_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				_ = ch.Close()
			}
		}
	}
}

// The system's own ssh logs in with a saved password: the host key question goes through the helper to the terminal,
// the password goes to ssh and is never shown.
func TestRealSSHSavedPassword(t *testing.T) {
	sshExe, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("no ssh")
	}
	const password = "correct horse 7" // gitleaks:allow
	port := passwordServer(t, password)
	f := setup(t)
	if f.svc.exe, err = os.Executable(); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SavePassword(f.host.ID, password, ""); err != nil {
		t.Fatal(err)
	}
	env, started, end := f.svc.Begin("s1", f.host.ID, f.svc.Target(f.host.ID))
	defer end()
	cmd := exec.Command(sshExe, "-F", "none", "-p", port, "-o", "PubkeyAuthentication=no", "-o", "IdentityAgent=none",
		"-o", "UserKnownHostsFile="+filepath.ToSlash(filepath.Join(t.TempDir(), "known_hosts")), "-o", "GlobalKnownHostsFile=none",
		"-o", "StrictHostKeyChecking=ask", "-tt", "root@127.0.0.1", "hello")
	cmd.Env = append(os.Environ(), env...)
	con, err := console.Start(cmd, 200, 24)
	if err != nil {
		t.Fatal(err)
	}
	started(con.PID())
	stop := time.AfterFunc(30*time.Second, func() { _ = con.HangUp() })
	defer stop.Stop()

	var out strings.Builder
	buf := make([]byte, 4096)
	answered := false
	for {
		n, err := con.Read(buf)
		out.Write(buf[:n])
		if !answered && strings.Contains(out.String(), "(yes/no") {
			answered = true
			_, _ = con.Write([]byte("yes\r"))
		}
		if err != nil {
			break
		}
	}
	code := con.Wait()
	_ = con.Close()
	got := out.String()
	if code != 0 || !answered || !strings.Contains(got, "LOGGED_IN") {
		t.Fatalf("exit code %d, output:\n%q", code, got)
	}
	if strings.Contains(got, password) {
		t.Fatal("the password was shown")
	}
	if len(f.asked) != 0 {
		t.Error("asked for a password that was saved")
	}
}
