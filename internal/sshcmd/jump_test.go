package sshcmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func fakeSSH(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	fake := filepath.Join(bin, "ssh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return fake
}

func TestProxyCommand(t *testing.T) {
	fake := fakeSSH(t)
	base := "'" + fake + "'"
	cases := []struct{ jump, want string }{
		{"bastion", base + " '-W' '[%h]:%p' '--' 'bastion'"},
		{"v.grigolaia@79.137.113.19", base + " '-l' 'v.grigolaia' '-W' '[%h]:%p' '--' '79.137.113.19'"},
		{"ops@edge:2200,admin@bastion:2222", base + " '-J' 'ops@edge:2200' '-p' '2222' '-l' 'admin' '-W' '[%h]:%p' '--' 'bastion'"},
		{"root@[2001:db8::1]:2200", base + " '-p' '2200' '-l' 'root' '-W' '[%h]:%p' '--' '2001:db8::1'"},
		// A % in a hop (IPv6 zone) must not be expanded by the outer ssh.
		{"[fe80::1%eth0]", base + " '-W' '[%h]:%p' '--' 'fe80::1%%eth0'"},
	}
	for _, c := range cases {
		got, ok := proxyCommand(c.jump)
		if !ok || got != c.want {
			t.Errorf("proxyCommand(%q) = %v %s\nwant %s", c.jump, ok, got, c.want)
		}
	}
	for _, bad := range []string{"-oProxyCommand=x", "a,-oFoo", "a b", "a'b", "user@", "[::1", "h:99999x", "a;reboot", "$(id)", "a\"b"} {
		if got, ok := proxyCommand(bad); ok {
			t.Errorf("proxyCommand(%q) accepted: %s", bad, got)
		}
	}
}

func TestSessionArgs(t *testing.T) {
	fakeSSH(t)
	h := hosts.Host{Hostname: "172.16.0.5", User: "ansible", Port: 22, ProxyJump: "jump.user@203.0.113.7"}
	if got, logged := sessionArgs(h, ""); logged || !slices.Contains(got, "-J") {
		t.Errorf("without a log: %q %v, want plain -J", got, logged)
	}
	got, logged := sessionArgs(h, "/run/x/jl-1")
	if !logged || slices.Contains(got, "-J") || got[0] != "-o" || !strings.HasPrefix(got[1], "ProxyCommand=") {
		t.Fatalf("args = %q %v, want a ProxyCommand and no -J", got, logged)
	}
	// The path comes from the environment, so it is never parsed by a shell.
	if !strings.HasSuffix(got[1], ` 2>>"$`+EnvJumpLog+`"`) || strings.Contains(got[1], "/run/x") {
		t.Errorf("ProxyCommand = %q", got[1])
	}
	if got[len(got)-2] != "--" || got[len(got)-1] != "172.16.0.5" {
		t.Errorf("destination not last: %q", got)
	}
	// A hop it can't pass through a shell keeps -J.
	h.ProxyJump = "jump@host,x y"
	if got, logged := sessionArgs(h, "/run/x/jl-1"); logged || !slices.Contains(got, "-J") {
		t.Errorf("unsafe hop: %q %v, want plain -J", got, logged)
	}
}

func TestSessionJumpLog(t *testing.T) {
	fakeSSH(t)
	dir := t.TempDir()
	r := Resolver{ControlDir: dir}

	cmd, err := r.TargetCommand("db.internal")
	if err != nil {
		t.Fatal(err)
	}
	if JumpLog(cmd) != "" {
		t.Errorf("no jump host, but a log: %q", JumpLog(cmd))
	}

	cmd, err = r.session(hosts.Host{Hostname: "172.16.0.5", Port: 22, ProxyJump: "ops@bastion"})
	if err != nil {
		t.Fatal(err)
	}
	log := JumpLog(cmd)
	if filepath.Dir(log) != dir || !strings.HasPrefix(filepath.Base(log), "jl-") {
		t.Fatalf("log = %q, want a jl- file in %s", log, dir)
	}
	if info, err := os.Stat(log); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log file: %v %v", info, err)
	}
	if !slices.Contains(cmd.Env, "SHELL=/bin/sh") {
		t.Error("ProxyCommand would run with the user's shell")
	}

	// A hop that falls back to -J leaves no log behind.
	cmd, err = r.session(hosts.Host{Hostname: "172.16.0.5", Port: 22, ProxyJump: "a,b c"})
	if err != nil {
		t.Fatal(err)
	}
	if JumpLog(cmd) != "" {
		t.Errorf("fallback has a log: %q", JumpLog(cmd))
	}
	if names, _ := filepath.Glob(filepath.Join(dir, "jl-*")); len(names) != 1 {
		t.Errorf("log files = %q, want only the first session's", names)
	}
}
