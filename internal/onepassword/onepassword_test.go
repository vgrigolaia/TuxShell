package onepassword

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test binary doubles as op: it logs its arguments and prints what the test chose.
func TestMain(m *testing.M) {
	if log := os.Getenv("FAKE_OP_LOG"); log != "" {
		_ = os.WriteFile(log, []byte(strings.Join(os.Args[1:], "\n")+"\n"), 0o600)
		fmt.Fprint(os.Stdout, os.Getenv("FAKE_OP_OUT"))
		if msg := os.Getenv("FAKE_OP_ERR"); msg != "" {
			fmt.Fprintln(os.Stderr, msg)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeOp is a stand-in for op that logs its arguments to a file and prints out, or fails with msg.
func fakeOp(t *testing.T, out, msg string) (Client, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "args.txt")
	t.Setenv("FAKE_OP_LOG", log)
	t.Setenv("FAKE_OP_OUT", out)
	t.Setenv("FAKE_OP_ERR", msg)
	return Client{Path: exe}, log
}

func TestValidRef(t *testing.T) {
	for ref, want := range map[string]bool{
		"op://Infra/db-01/password":                        true,
		"op://My Vault/Web Server/admin/pass":              true,
		"op://Infra/db-01/one-time password?attribute=otp": true,
		"op://Infra/db-01":                                 false,
		"op://Infra//password":                             false,
		"op://a/b/c/d/e":                                   false,
		"-op://Infra/db-01/password":                       false,
		"op://Infra/db\n01/password":                       false,
		"https://Infra/db-01/password":                     false,
		"":                                                 false,
	} {
		if got := ValidRef(ref); got != want {
			t.Errorf("ValidRef(%q) = %v, want %v", ref, got, want)
		}
	}
}

func TestReadPassesTheReferenceAfterDoubleDash(t *testing.T) {
	c, log := fakeOp(t, "hunter2", "") // gitleaks:allow
	got, err := c.Read(context.Background(), "op://Infra/db-01/password")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hunter2" { // gitleaks:allow
		t.Fatalf("Read = %q", got)
	}
	args, _ := os.ReadFile(log)
	if want := "read\n--no-newline\n--\nop://Infra/db-01/password\n"; string(args) != want {
		t.Fatalf("op args = %q, want %q", args, want)
	}
}

func TestReadReportsOpErrors(t *testing.T) {
	c, _ := fakeOp(t, "", `[ERROR] 2026/10/15 15:04:05 could not read secret "op://Infra/x/password": "x" isn't an item`)
	_, err := c.Read(context.Background(), "op://Infra/x/password")
	if err == nil || err.Error() != `1Password: could not read secret "op://Infra/x/password": "x" isn't an item` {
		t.Fatalf("err = %v", err)
	}
}

func TestReadRejectsBadReferencesAndEmptyValues(t *testing.T) {
	c, log := fakeOp(t, "", "")
	if _, err := c.Read(context.Background(), "--help"); err == nil {
		t.Fatal("a non-reference was passed to op")
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("op ran for a bad reference")
	}
	if _, err := c.Read(context.Background(), "op://Infra/db-01/password"); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty value: err = %v", err)
	}
}

func TestNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	old := candidates
	candidates = func() []string { return nil }
	t.Cleanup(func() { candidates = old })
	if _, err := (Client{}).Read(context.Background(), "op://Infra/db-01/password"); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v, want ErrNotInstalled", err)
	}
}

func TestVersion(t *testing.T) {
	c, _ := fakeOp(t, "2.31.1\n", "")
	if v, err := c.Version(context.Background()); err != nil || v != "2.31.1" {
		t.Fatalf("Version = %q, %v", v, err)
	}
}

func TestServiceCheckNeverReturnsTheValue(t *testing.T) {
	c, _ := fakeOp(t, "hunter2", "") // gitleaks:allow
	s := Service{Client: c}
	if msg := s.Check(context.Background(), " op://Infra/db-01/password "); msg != "" {
		t.Fatalf("Check = %q, want empty", msg)
	}
	if msg := s.Check(context.Background(), "op://Infra"); msg == "" || strings.Contains(msg, "hunter2") {
		t.Fatalf("Check of a bad reference = %q", msg)
	}
}

func TestServiceStatus(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows
	_ = os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	_ = os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("Host *\n  IdentityAgent ~/.1password/agent.sock\n"), 0o600)
	c, _ := fakeOp(t, "2.31.1\n", "")
	st := (&Service{Client: c}).Status(context.Background())
	if !st.Installed || st.Version != "2.31.1" || st.Agent || !st.ConfigUsesAgent {
		t.Fatalf("Status = %+v", st)
	}
}
