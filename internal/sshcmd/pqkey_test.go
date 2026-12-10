package sshcmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func TestArgsAllowPostQuantumKey(t *testing.T) {
	dir := t.TempDir()
	write := func(name, pub string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p+".pub", []byte(pub), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pq := write("pq", "ssh-mldsa44-ed25519 AAAA me\n")
	ed := write("ed", "ssh-ed25519 AAAA me\n")
	odd := write("odd", "ssh-mldsa44-ed25519,ssh-rsa AAAA\n")

	opt := "PubkeyAcceptedAlgorithms=+ssh-mldsa44-ed25519"
	if a := Args(hosts.Host{Hostname: "h", Port: 22, IdentityFile: pq}); !slices.Contains(a, opt) {
		t.Fatalf("pq key: %v", a)
	}
	for _, f := range []string{ed, odd, filepath.Join(dir, "missing")} {
		for _, a := range Args(hosts.Host{Hostname: "h", Port: 22, IdentityFile: f}) {
			if len(a) > 24 && a[:24] == "PubkeyAcceptedAlgorithms" {
				t.Fatalf("%s: unexpected %s", f, a)
			}
		}
	}
}
