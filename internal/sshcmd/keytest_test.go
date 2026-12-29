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

// A jump host that only ~/.ssh/config names never gets the test's -v: ssh gets a ProxyCommand instead.
func TestKeyTestWithJumpHostFromConfig(t *testing.T) {
	real, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("no ssh")
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "config")
	if err := os.WriteFile(config, []byte("Host none\n ProxyJump none\nHost db\n ProxyJump me@jump.example:2200\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\nexec '"+real+"' -F '"+config+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	args := func(r Resolver, target string) string {
		t.Helper()
		rem, err := r.KeyTestRemote(0, "", target, "/k")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(rem.Command(context.Background(), "true").Args, " ")
	}
	r := Resolver{ControlDir: t.TempDir()}
	for _, target := range []string{"none", "other"} {
		if got := args(r, target); strings.Contains(got, "ProxyCommand") {
			t.Errorf("%s has no jump host: %q", target, got)
		}
	}
	// Without an open connection it logs in to the jump host itself.
	if got := args(r, "db"); !strings.Contains(got, `"-p" "2200" "-l" "me" "-W" "[%h]:%p" "--" "jump.example"`) {
		t.Errorf("no login to the jump host: %q", got)
	}
	// With one it goes through that.
	h, err := ParseTarget("db")
	if err != nil {
		t.Fatal(err)
	}
	cp := strings.ReplaceAll(controlPath(filepath.Join(dir, "ssh"), append(sessionOptions(r.ControlDir), Args(h)...)), "%%", "%")
	if cp == "" {
		t.Skip("ssh -G gave no ControlPath")
	}
	if err := os.WriteFile(cp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := args(r, "db"); !strings.Contains(got, "ControlPath="+cp) || strings.Contains(got, "jump.example") {
		t.Errorf("not through the open connection: %q", got)
	}
}
