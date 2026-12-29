package sshcmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func TestControlDirPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	rt := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", rt)
	dir, err := ControlDir()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("dir %s mode = %v, %v", dir, info.Mode().Perm(), err)
	}
	if len(dir)+len("/cm-")+40 >= maxSocketPath {
		t.Fatalf("socket path would be too long: %s", dir)
	}
}

func TestControlDirRejectsSymlink(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "tuxshell")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := ensurePrivateDir(link); err == nil {
		t.Fatal("a symlinked control dir was accepted")
	}
}

func TestSessionAndBatchArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	bin := t.TempDir()
	fake := filepath.Join(bin, "ssh")
	os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", bin)

	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h, _ := store.Save(hosts.Host{Name: "web", Hostname: "web.internal", Port: 22})
	r := Resolver{Store: store, ControlDir: "/run/user/1000/tuxshell"}

	cmd, err := r.HostCommand(h.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{fake, "-o", "ControlMaster=auto", "-o", "ControlPath=/run/user/1000/tuxshell/cm-%C", "-o", "ControlPersist=60", "-p", "22", "--", "web.internal"}
	if !slices.Equal(cmd.Args, want) {
		t.Fatalf("session args = %q", cmd.Args)
	}

	rem, err := r.HostRemote(h.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	got := rem.Command(context.Background(), "echo hi").Args
	joined := strings.Join(got, " ")
	for _, part := range []string{"-T", "BatchMode=yes", "ControlMaster=no", "ControlPath=/run/user/1000/tuxshell/cm-%C", "-l admin", "-- web.internal echo hi"} {
		if !strings.Contains(joined, part) {
			t.Errorf("batch args %q missing %q", joined, part)
		}
	}
	tun, err := r.TunnelCommand(h.ID, LocalForward(15432, "db.internal", 5432))
	if err != nil {
		t.Fatal(err)
	}
	tj := strings.Join(tun.Args, " ")
	for _, part := range []string{"-N -T", "BatchMode=yes", "ExitOnForwardFailure=yes", "ControlPath=none", "-L 127.0.0.1:15432:db.internal:5432 -p 22 -- web.internal"} {
		if !strings.Contains(tj, part) {
			t.Errorf("tunnel args %q missing %q", tj, part)
		}
	}
	ctl, err := r.ControlCommand(h.ID, "forward", DynamicForward(1080))
	if err != nil {
		t.Fatal(err)
	}
	if cj := strings.Join(ctl.Args[1:], " "); cj != "-o ControlPath=/run/user/1000/tuxshell/cm-%C -O forward -D 127.0.0.1:1080 -p 22 -- web.internal" {
		t.Errorf("control args = %q", cj)
	}
	if _, err := r.ControlCommand(h.ID, "exit", DynamicForward(1080)); err == nil {
		t.Error("ControlCommand accepted -O exit")
	}

	// The script is a single trailing argument, never split.
	if got[len(got)-1] != "echo hi" {
		t.Errorf("script arg = %q", got[len(got)-1])
	}
	if _, err := r.HostRemote(h.ID, "-oProxyCommand=x"); err == nil {
		t.Fatal("option-like user accepted for file access")
	}
}

func TestSharedPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("needs ssh")
	}
	t.Setenv("HOME", t.TempDir())
	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := t.TempDir()
	r := Resolver{Store: store, ControlDir: dir}
	path := func(h hosts.Host) string {
		t.Helper()
		h, err := store.Save(h)
		if err != nil {
			t.Fatal(err)
		}
		cmd, err := r.HostCommand(h.ID)
		if err != nil {
			t.Fatal(err)
		}
		p := SharedPath(cmd)
		if !strings.HasPrefix(p, dir+"/cm-") || strings.Contains(p, "%") {
			t.Fatalf("path %q", p)
		}
		// The file panel and shared tunnels use the same one.
		c, err := r.ControlCommand(h.ID, "cancel", DynamicForward(1080))
		if err != nil {
			t.Fatal(err)
		}
		if got := SharedPath(c); got != p {
			t.Fatalf("forward uses %q, session %q", got, p)
		}
		return p
	}
	web := path(hosts.Host{Name: "web", Hostname: "10.0.0.1", User: "deploy"})
	if got := path(hosts.Host{Name: "web copy", Hostname: "10.0.0.1", User: "deploy", IdentityFile: "/k"}); got != web {
		t.Error("the same address and user should share a connection")
	}
	if got := path(hosts.Host{Name: "web as root", Hostname: "10.0.0.1", User: "root"}); got == web {
		t.Error("another user has its own connection")
	}
	if got := path(hosts.Host{Name: "web by jump", Hostname: "10.0.0.1", User: "deploy", ProxyJump: "10.0.0.2"}); got == web {
		t.Error("through a jump host it is another connection")
	}
	cmd, err := Resolver{Store: store}.TargetCommand("root@10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if got := SharedPath(cmd); got != "" {
		t.Errorf("no sharing, but path %q", got)
	}
	exit, err := CloseShared("/run/a%b/cm-1")
	if err != nil || !slices.Contains(exit.Args, "ControlPath=/run/a%%b/cm-1") {
		t.Errorf("%v, %v", exit, err)
	}
}

func TestInstanceDirs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	base := t.TempDir()
	a, unlockA, err := InstanceDir(base)
	if err != nil {
		t.Fatal(err)
	}
	b, unlockB, err := InstanceDir(base)
	if err != nil {
		t.Fatal(err)
	}
	defer unlockB()
	if a == b || filepath.Dir(a) != base {
		t.Fatalf("instance dirs %q and %q", a, b)
	}
	// A run that ended leaves its folder unlocked; the next start removes it.
	unlockA()
	other := filepath.Join(base, "edit-123")
	os.Mkdir(other, 0o700)
	c, unlockC, err := InstanceDir(base)
	if err != nil {
		t.Fatal(err)
	}
	defer unlockC()
	for dir, want := range map[string]bool{a: false, b: true, c: true, other: true} {
		if _, err := os.Stat(dir); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v", dir, err == nil, want)
		}
	}
}
