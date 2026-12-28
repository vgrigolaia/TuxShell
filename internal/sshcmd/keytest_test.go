//go:build !windows

package sshcmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func TestBatchCommandsNeverUseTheTerminal(t *testing.T) {
	cmd := Remote{ssh: "/bin/true"}.Command(context.Background(), "x")
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Fatal("batch ssh shares TuxShell's terminal session")
	}
	if !slices.Contains(cmd.Env, "SSH_ASKPASS_REQUIRE=never") {
		t.Fatal("batch ssh may run an askpass program")
	}
}

func TestKeyTestThroughOpenConnection(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh")
	}
	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := t.TempDir()
	h, err := store.Save(hosts.Host{Name: "db", Hostname: "10.0.0.5", Port: 22, User: "me", ProxyJump: "me@jump.example"})
	if err != nil {
		t.Fatal(err)
	}
	r := Resolver{Store: store, ControlDir: dir}

	// No terminal open: no new login to the jump host is tried.
	if _, err := r.KeyTestRemote(h.ID, "", "", "/k"); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("want not connected, got %v", err)
	}

	// With the session's master socket there, the test goes through it.
	hh, _ := r.host(h.ID, nil)
	ssh, _ := sshPath()
	cp := strings.ReplaceAll(controlPath(ssh, append(sessionOptions(dir), Args(hh)...)), "%%", "%")
	if cp == "" {
		t.Skip("ssh -G gave no ControlPath")
	}
	if err := os.WriteFile(cp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rem, err := r.KeyTestRemote(h.ID, "", "", "/k")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(rem.Command(context.Background(), "true").Args, " ")
	for _, part := range []string{"ProxyCommand=", "-W '[%h]:%p' -- '10.0.0.5'", "ControlPath=" + cp, "ControlPath=none", "-i /k", "-- 10.0.0.5 true"} {
		if !strings.Contains(joined, part) {
			t.Errorf("args %q missing %q", joined, part)
		}
	}
	if strings.Contains(joined, " -J ") {
		t.Errorf("args still log in to the jump host: %q", joined)
	}
}
