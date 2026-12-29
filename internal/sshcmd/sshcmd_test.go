package sshcmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func TestArgs(t *testing.T) {
	home, _ := os.UserHomeDir()
	cases := []struct {
		name string
		host hosts.Host
		want []string
	}{
		{
			name: "plain",
			host: hosts.Host{Hostname: "10.0.0.5", Port: 22},
			want: []string{"-p", "22", "--", "10.0.0.5"},
		},
		{
			name: "all fields",
			host: hosts.Host{Hostname: "db", Port: 2222, User: "pg", ProxyJump: "ops@bastion", IdentityFile: "~/.ssh/id_ed25519"},
			want: []string{"-p", "2222", "-l", "pg", "-J", "ops@bastion", "-i", filepath.Join(home, ".ssh/id_ed25519"), "--", "db"},
		},
		{
			name: "alias",
			host: hosts.Host{Alias: "prod-db", Hostname: "prod-db", Port: 22},
			want: []string{"-p", "22", "--", "prod-db"},
		},
		{
			name: "alias with edited hostname",
			host: hosts.Host{Alias: "prod-db", Hostname: "10.1.1.1", Port: 22},
			want: []string{"-p", "22", "-o", "HostName=10.1.1.1", "--", "prod-db"},
		},
	}
	for _, c := range cases {
		if got := Args(c.host); !slices.Equal(got, c.want) {
			t.Errorf("%s: Args = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseTarget(t *testing.T) {
	cases := map[string]hosts.Host{
		"example.com":          {Hostname: "example.com", Port: 22},
		"root@10.0.0.1":        {User: "root", Hostname: "10.0.0.1", Port: 22},
		"me@corp@jump:2200":    {User: "me@corp", Hostname: "jump", Port: 2200},
		"[fe80::1]:2222":       {Hostname: "fe80::1", Port: 2222},
		"admin@[2001:db8::1]":  {User: "admin", Hostname: "2001:db8::1", Port: 22},
		"  spaced.example.org": {Hostname: "spaced.example.org", Port: 22},
	}
	for in, want := range cases {
		got, err := ParseTarget(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got.User != want.User || got.Hostname != want.Hostname || got.Port != want.Port {
			t.Errorf("%q: got %s@%s:%d, want %s@%s:%d", in, got.User, got.Hostname, got.Port, want.User, want.Hostname, want.Port)
		}
	}
}

func TestParseTargetRejects(t *testing.T) {
	for _, in := range []string{"", "-oProxyCommand=x", "-v@host", "host:abc", "two words", "[::1"} {
		var ve *hosts.ValidationError
		if _, err := ParseTarget(in); !errors.As(err, &ve) {
			t.Errorf("%q: err = %v, want validation error", in, err)
		}
	}
}

func TestResolverUsesStoreAndPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	bin := t.TempDir()
	fake := filepath.Join(bin, "ssh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h, err := store.Save(hosts.Host{Name: "web", Hostname: "web.internal", User: "deploy", Port: 2222})
	if err != nil {
		t.Fatal(err)
	}

	r := Resolver{Store: store}
	cmd, err := r.HostCommand(h.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{fake, "-p", "2222", "-l", "deploy", "--", "web.internal"}
	if !slices.Equal(cmd.Args, want) {
		t.Fatalf("args = %q, want %q", cmd.Args, want)
	}

	// A profile's command goes after the destination, with a terminal.
	r.RemoteCommand = func(got hosts.Host) string {
		if got.ID == h.ID {
			return "tmux attach; exec $SHELL -l"
		}
		return ""
	}
	cmd, _ = r.HostCommand(h.ID)
	want = []string{fake, "-t", "-p", "2222", "-l", "deploy", "--", "web.internal", "tmux attach; exec $SHELL -l"}
	if !slices.Equal(cmd.Args, want) {
		t.Fatalf("args = %q, want %q", cmd.Args, want)
	}
	r.RemoteCommand = nil

	if _, err := r.HostCommand(h.ID + 100); !errors.Is(err, hosts.ErrNotFound) {
		t.Fatalf("missing host: err = %v", err)
	}
	if _, err := r.TargetCommand("-oProxyCommand=evil"); err == nil {
		t.Fatal("option-like target accepted")
	}
}

func TestHostCommandAs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	bin := t.TempDir()
	fake := filepath.Join(bin, "ssh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h, err := store.Save(hosts.Host{Name: "node", Alias: "node", Hostname: "10.0.0.9"})
	if err != nil {
		t.Fatal(err)
	}

	r := Resolver{Store: store}
	cmd, err := r.HostCommandAs(h.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{fake, "-p", "22", "-l", "admin", "-o", "HostName=10.0.0.9", "--", "node"}
	if !slices.Equal(cmd.Args, want) {
		t.Fatalf("args = %q, want %q", cmd.Args, want)
	}
	if _, err := r.HostCommandAs(h.ID, "-oProxyCommand=evil"); err == nil {
		t.Fatal("option-like user accepted")
	}
	// The override is per-connection; the stored host is unchanged.
	if got, _ := store.Get(h.ID); got.User != "" {
		t.Fatalf("stored user = %q, want empty", got.User)
	}
}

// A jump hop naming a saved host becomes that host's address (with its user,
// port and own jump hosts); other hops stay as typed.
func TestHostCommandResolvesSavedJump(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	bin := t.TempDir()
	fake := filepath.Join(bin, "ssh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	save := func(h hosts.Host) hosts.Host {
		t.Helper()
		s, err := store.Save(h)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	save(hosts.Host{Name: "edge", Hostname: "198.51.100.1", User: "ops"})
	save(hosts.Host{Name: "fj-jh", Alias: "fj-jh", Hostname: "203.0.113.7", User: "jump.user", Port: 2222, ProxyJump: "edge"})
	db := save(hosts.Host{Name: "pg01", Hostname: "172.16.0.5", User: "ansible", ProxyJump: "FJ-JH,bastion.example"})

	cmd, err := Resolver{Store: store}.HostCommand(db.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{fake, "-p", "22", "-l", "ansible", "-J", "ops@198.51.100.1,jump.user@203.0.113.7:2222,bastion.example", "--", "172.16.0.5"}
	if !slices.Equal(cmd.Args, want) {
		t.Fatalf("args = %q, want %q", cmd.Args, want)
	}
	// Only the command changes; the host keeps the names the user typed.
	if got, _ := store.Get(db.ID); got.ProxyJump != "FJ-JH,bastion.example" {
		t.Fatalf("stored jump = %q", got.ProxyJump)
	}
}

func TestJumpTunnelCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	bin := t.TempDir()
	fake := filepath.Join(bin, "ssh")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", bin)
	cmd, err := Resolver{}.JumpTunnelCommand("ops@edge:2200,admin@bastion", LocalForward(40000, "10.0.5.4", 3389))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(cmd.Args, " ")
	for _, want := range []string{"-L 127.0.0.1:40000:10.0.5.4:3389", "-l admin", "-J ops@edge:2200", "-- bastion", "BatchMode=yes"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	for _, bad := range []string{"", "-oProxyCommand=x", "a,,"} {
		if _, err := (Resolver{}).JumpTunnelCommand(bad, LocalForward(1, "x", 1)); err == nil {
			t.Errorf("jump %q accepted", bad)
		}
	}
}

func TestAgentOnlyWhereConfigPicksNone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	// A fake ssh whose -G says the config picks an agent for "pinned" only.
	bin := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = -G ] || exit 0\nfor a; do [ \"$a\" = pinned ] && echo 'identityagent SSH_AUTH_SOCK'; done\necho 'user me'\n"
	_ = os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755)
	t.Setenv("PATH", bin)
	f := LocalForward(40000, "10.0.5.4", 3389)
	r := Resolver{Agent: func() string { return "/home/me/.1password/agent.sock" }}

	cmd, err := r.JumpTunnelCommand("admin@bastion", f)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd.Env) == 0 || cmd.Env[len(cmd.Env)-1] != "SSH_AUTH_SOCK=/home/me/.1password/agent.sock" {
		t.Fatalf("no agent for a host the config leaves alone: %v", cmd.Env)
	}
	if slices.ContainsFunc(cmd.Args, func(a string) bool { return strings.Contains(a, "IdentityAgent") }) {
		t.Fatalf("args override ~/.ssh/config: %v", cmd.Args)
	}
	if cmd, _ := r.JumpTunnelCommand("admin@pinned", f); cmd.Env != nil {
		t.Fatalf("agent forced on a host whose config picks one: %v", cmd.Env)
	}
	for _, agent := range []func() string{nil, func() string { return "" }} {
		cmd, _ := Resolver{Agent: agent}.JumpTunnelCommand("admin@bastion", f)
		if cmd.Env != nil {
			t.Fatalf("env set without an agent: %v", cmd.Env)
		}
	}
}

func TestParseEndpoint(t *testing.T) {
	e := parseEndpoint("user root\nhostname 10.0.0.5\nport 2222\nproxyjump none\n")
	if e != (Endpoint{Hostname: "10.0.0.5", Port: 2222}) {
		t.Fatalf("direct: %+v", e)
	}
	if e := parseEndpoint("hostname db\nport 22\nproxyjump bastion\n"); !e.Proxied {
		t.Fatalf("jump: %+v", e)
	}
	if e := parseEndpoint("hostname db\nport 22\nproxycommand nc -X 5 %h %p\n"); !e.Proxied {
		t.Fatalf("proxy command: %+v", e)
	}
}

// The host editor's Test button sends unsaved values; their jump hop resolves too.
func TestDraftRemoteResolvesSavedJump(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no shared connections, or a shell script stands in for ssh")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Save(hosts.Host{Name: "fj-jh", Hostname: "203.0.113.7", User: "jump.user"}); err != nil {
		t.Fatal(err)
	}

	r, err := Resolver{Store: store, ControlDir: t.TempDir()}.DraftRemote(hosts.Host{Name: "draft", Hostname: "172.16.0.5", ProxyJump: "fj-jh"}, "")
	if err != nil {
		t.Fatal(err)
	}
	args := r.Command(context.Background(), "true").Args
	if i := slices.Index(args, "-J"); i < 0 || args[i+1] != "jump.user@203.0.113.7" {
		t.Fatalf("args = %q, want -J jump.user@203.0.113.7", args)
	}
}

func TestKeyName(t *testing.T) {
	home, _ := os.UserHomeDir()
	cases := map[string]string{
		"hostname 10.0.0.5\nport 22\nuserknownhostsfile ~/.ssh/known_hosts ~/.ssh/known_hosts2\n": "10.0.0.5",
		"hostname 10.0.0.5\nport 2222\n":                  "[10.0.0.5]:2222",
		"hostname 10.0.0.5\nport 22\nhostkeyalias pg01\n": "pg01",
	}
	for out, want := range cases {
		name, files := keyName(out)
		if name != want {
			t.Errorf("keyName(%q) = %q, want %q", out, name, want)
		}
		if strings.Contains(out, "known_hosts2") && (len(files) != 2 || files[0] != filepath.Join(home, ".ssh/known_hosts")) {
			t.Errorf("files = %q", files)
		}
	}
}
