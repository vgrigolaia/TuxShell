package terminal

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/sshcmd"
)

// TestRealSharedConnection opens tabs to two saved hosts with one address on a throwaway sshd: closing the first tab
// must leave the second connected, and closing that one must close the connection. Opt-in with TUXSHELL_IT_SSHD=1.
func TestRealSharedConnection(t *testing.T) {
	if os.Getenv("TUXSHELL_IT_SSHD") == "" {
		t.Skip("set TUXSHELL_IT_SSHD=1 to run against a real sshd")
	}
	dir, err := os.MkdirTemp("", "tx") // short: socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	path := ""
	t.Cleanup(func() {
		if cmd, err := sshcmd.CloseShared(path); err == nil {
			_ = cmd.Run() // in case the test failed
		}
		_ = os.RemoveAll(dir)
	})
	for _, k := range []string{"client", "host"} {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", filepath.Join(dir, k)).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	conf := "Port " + port + "\nListenAddress 127.0.0.1\nHostKey " + dir + "/host\nAuthorizedKeysFile " + dir +
		"/client.pub\nPasswordAuthentication no\nUsePAM no\nStrictModes no\nPidFile none\n"
	if err := os.WriteFile(dir+"/conf", []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	sshd := exec.Command("/usr/sbin/sshd", "-D", "-f", dir+"/conf", "-E", dir+"/log")
	if err := sshd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sshd.Process.Kill(); _ = sshd.Wait() })
	for range 50 {
		if c, err := net.Dial("tcp", "127.0.0.1:"+port); err == nil {
			_ = c.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	rec := &recorder{exits: make(chan ExitEvent, 4)}
	svc := NewService(rec.emit, nil, nil)
	SetRelease(svc, sshcmd.SharedPath, func(path string) {
		if cmd, err := sshcmd.CloseShared(path); err == nil {
			_ = cmd.Run()
		}
	})
	tab := func(hostID int64) string {
		cmd := exec.Command("ssh", "-F", "/dev/null", "-p", port, "-i", dir+"/client", "-o", "UserKnownHostsFile=/dev/null",
			"-o", "StrictHostKeyChecking=no", "-o", "ControlMaster=auto", "-o", "ControlPath="+dir+"/cm-%C",
			"-o", "ControlPersist=60", "-tt", "127.0.0.1", "sleep 60")
		path = sshcmd.SharedPath(cmd)
		id, err := svc.start(cmd, 80, 24, visit{hostID: hostID}, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := tab(1)
	for range 50 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(path); err != nil {
		log, _ := os.ReadFile(dir + "/log")
		t.Fatalf("no shared connection: %v\n%s", err, log)
	}
	second := tab(2)
	time.Sleep(500 * time.Millisecond)
	if err := svc.Close(first); err != nil {
		t.Fatal(err)
	}
	if ev := rec.waitExit(t); ev.ID != first {
		t.Fatalf("session %s ended, want %s", ev.ID, first)
	}
	select {
	case ev := <-rec.exits:
		t.Fatalf("closing one host's tab ended the other's session: %+v", ev)
	case <-time.After(time.Second):
	}
	if err := svc.Close(second); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	for range 30 {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the connection stayed open after the last tab closed")
}
