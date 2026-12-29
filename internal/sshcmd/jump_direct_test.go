package sshcmd

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/sshtest"
)

func TestDirectProxyCommand(t *testing.T) {
	exe := `C:\Program Files\OpenSSH\ssh.exe`
	if CanShare { // a shell runs it
		if _, ok := directProxyCommand("/opt/$(x)/ssh", "jump"); ok {
			t.Error("took a path the shell would change")
		}
		exe = "/usr/bin/ssh"
	}
	for _, c := range []struct{ jump, want string }{
		{"jump", `"` + exe + `" "-o" "BatchMode=yes" "-W" "[%h]:%p" "--" "jump"`},
		{"a, me@[fe80::1%eth0]:2222", `"` + exe + `" "-o" "BatchMode=yes" "-J" "a" "-p" "2222" "-l" "me" "-W" "[%h]:%p" "--" "fe80::1%%eth0"`},
		{`ju"mp`, ""},
		{"jump & calc", ""},
		{"-oProxyCommand=calc", ""},
		{"", ""},
	} {
		if got, ok := directProxyCommand(exe, c.jump, "BatchMode=yes"); got != c.want || ok != (c.want != "") {
			t.Errorf("%q: got %q, %v", c.jump, got, ok)
		}
	}
	if _, ok := directProxyCommand(exe, "jump", `A="b" c`); ok {
		t.Error("took an option with quotes")
	}
}

// A key test through a jump host shows only the server's answers, although the jump host accepts the same key.
func TestRealSSHKeyTestThroughJumpHost(t *testing.T) {
	exe, err := exec.LookPath(platform.SSHTool("ssh"))
	if err != nil {
		t.Skip("no ssh")
	}
	if exe, err = filepath.Abs(exe); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	newKey := func(name string) (string, ssh.PublicKey) {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		block, err := ssh.MarshalPrivateKey(priv, "")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
		k, err := ssh.NewPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(path), k
	}
	file, key := newKey("tested")
	_, other := newKey("other")
	run := func(string, io.ReadWriteCloser, io.Writer) int { return 0 }
	options := []string{"BatchMode=yes", "ConnectTimeout=10", "IdentitiesOnly=yes", "IdentityAgent=none", "IdentityFile=" + file,
		"StrictHostKeyChecking=no", "UserKnownHostsFile=" + filepath.ToSlash(filepath.Join(dir, "known_hosts")), "GlobalKnownHostsFile=none"}

	login := func(jumpKey, serverKey ssh.PublicKey) (string, error) {
		jump := "me@127.0.0.1:" + sshtest.ServeKeys(t, run, jumpKey)
		proxy, ok := directProxyCommand(exe, jump, options...)
		if !ok {
			t.Fatal("no ProxyCommand")
		}
		args := []string{"-v", "-T", "-F", "none", "-o", "ProxyCommand=" + proxy, "-p", sshtest.ServeKeys(t, run, serverKey)}
		for _, o := range options {
			args = append(args, "-o", o)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r := Remote{ssh: exe, args: append(args, "--", "me@127.0.0.1"), env: append(os.Environ(), "SHELL=/bin/sh")}
		out, err := r.Command(ctx, "true").CombinedOutput()
		return string(out), err
	}

	const accepts, reached, denied = "Server accepts key", "remote software version", "Permission denied"
	if out, err := login(key, key); err != nil || strings.Count(out, accepts) != 1 {
		t.Errorf("both accept the key: %v\n%s", err, out)
	}
	if out, err := login(key, other); err == nil || strings.Contains(out, accepts) || !strings.Contains(out, reached) || !strings.Contains(out, denied) {
		t.Errorf("only the jump host accepts the key: %v\n%s", err, out)
	}
	if out, err := login(other, key); err == nil || strings.Contains(out, reached) || !strings.Contains(out, denied) || !strings.Contains(out, "Executing proxy command") {
		t.Errorf("only the server accepts the key: %v\n%s", err, out)
	}
}
