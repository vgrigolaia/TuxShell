package keygen

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testService(t *testing.T) (*Service, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	return &Service{
		dir:        func() (string, error) { return dir, nil },
		home:       func() (string, error) { return home, nil },
		algorithms: sshAlgorithms,
		keygen:     "ssh-keygen",
	}, dir
}

func TestGenerateWithPassphrase(t *testing.T) {
	s, dir := testService(t)
	const pass = "correct horse battery" // gitleaks:allow
	k, err := s.Generate(Request{Type: "ed25519", Name: "id_test", Comment: "me@test", Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	if k.Path != "~/.ssh/id_test" || k.Type != "ssh-ed25519" || k.Comment != "me@test" || !strings.HasPrefix(k.Fingerprint, "SHA256:") {
		t.Fatalf("unexpected key: %+v", k)
	}
	priv := filepath.Join(dir, "id_test")
	st, err := os.Stat(priv)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("private key mode: %v %v", st.Mode(), err)
	}
	// The passphrase must open the key, and the key must need it.
	if out, err := exec.Command("ssh-keygen", "-y", "-P", pass, "-f", priv).CombinedOutput(); err != nil { // gitleaks:allow
		t.Fatalf("passphrase doesn't open the key: %v %s", err, out)
	}
	if err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", priv).Run(); err == nil {
		t.Fatal("key opens without its passphrase")
	}
	// Our fingerprint matches ssh-keygen's.
	out, err := exec.Command("ssh-keygen", "-lf", priv+".pub").Output()
	if err != nil || !strings.Contains(string(out), k.Fingerprint) {
		t.Fatalf("fingerprint %s not in %s (%v)", k.Fingerprint, out, err)
	}
}

func TestGenerateNoPassphrase(t *testing.T) {
	s, dir := testService(t)
	if _, err := s.Generate(Request{Type: "ed25519", Name: "plain"}); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", filepath.Join(dir, "plain")).Run(); err != nil {
		t.Fatalf("key without passphrase doesn't open: %v", err)
	}
}

func TestGeneratePostQuantum(t *testing.T) {
	s, _ := testService(t)
	types, err := s.Types()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ty := range types {
		found = found || ty.ID == "mldsa44-ed25519"
	}
	if !found {
		t.Skip("this OpenSSH has no ML-DSA keys")
	}
	k, err := s.Generate(Request{Type: "mldsa44-ed25519", Name: "id_pq", Passphrase: "pq pass phrase"}) // gitleaks:allow
	if err != nil {
		t.Fatal(err)
	}
	if !k.PostQuantum || k.Type != "ssh-mldsa44-ed25519" {
		t.Fatalf("unexpected key: %+v", k)
	}
}

func TestGenerateNeverOverwrites(t *testing.T) {
	s, dir := testService(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"id_a", "id_b.pub"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("keep me"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"id_a", "id_b"} {
		if _, err := s.Generate(Request{Type: "ed25519", Name: name}); !errors.Is(err, ErrExists) {
			t.Fatalf("%s: want ErrExists, got %v", name, err)
		}
	}
	for _, f := range []string{"id_a", "id_b.pub"} {
		if b, _ := os.ReadFile(filepath.Join(dir, f)); string(b) != "keep me" {
			t.Fatalf("%s was changed", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "id_b")); err == nil {
		t.Fatal("id_b was written next to an existing id_b.pub")
	}
}

func TestGenerateChecks(t *testing.T) {
	s := &Service{dir: func() (string, error) { t.Fatal("touched the disk"); return "", nil }}
	for _, r := range []Request{
		{Type: "ed25519", Name: "../x"},
		{Type: "ed25519", Name: "a/b"},
		{Type: "ed25519", Name: "-oops"},
		{Type: "ed25519", Name: ".hidden"},
		{Type: "ed25519", Name: "k.pub"},
		{Type: "ed25519", Name: ""},
		{Type: "ed25519", Name: "ok", Comment: "two\nlines"},
		{Type: "ed25519", Name: "ok", Passphrase: "a\nb"},
		{Type: "dsa", Name: "ok"},
	} {
		if _, err := s.Generate(r); err == nil {
			t.Errorf("%+v: accepted", r)
		}
	}
}

func TestList(t *testing.T) {
	s, dir := testService(t)
	if keys, err := s.List(); err != nil || len(keys) != 0 {
		t.Fatalf("missing folder: %v %v", keys, err)
	}
	if _, err := s.Generate(Request{Type: "ed25519", Name: "id_one", Comment: "one"}); err != nil {
		t.Fatal(err)
	}
	// A .pub without its private key and other files are not listed.
	_ = os.WriteFile(filepath.Join(dir, "lonely.pub"), []byte("ssh-ed25519 AAAA x\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "config"), []byte("Host *\n"), 0o600)
	keys, err := s.List()
	if err != nil || len(keys) != 1 || keys[0].Path != "~/.ssh/id_one" || keys[0].Comment != "one" {
		t.Fatalf("got %+v %v", keys, err)
	}
}

func TestTypesFollowSSH(t *testing.T) {
	s := &Service{algorithms: func(context.Context) ([]string, error) {
		return []string{"ssh-ed25519", "ssh-rsa"}, nil
	}}
	types, err := s.Types()
	if err != nil || len(types) != 2 || types[0].ID != "ed25519" || types[1].ID != "rsa" {
		t.Fatalf("got %+v %v", types, err)
	}
}
