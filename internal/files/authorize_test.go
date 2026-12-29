package files

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAuthorize(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("names and modes Windows does not have")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := remote{shell{}}
	ctx := context.Background()
	const line = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample me@pc" // gitleaks:allow
	file := filepath.Join(home, ".ssh", "authorized_keys")

	// No .ssh yet: it's made private, the key added.
	added, err := authorize(ctx, r, line)
	if err != nil || !added {
		t.Fatalf("first add: %v %v", added, err)
	}
	st, err := os.Stat(filepath.Dir(file))
	if err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Fatalf(".ssh mode %v %v", st.Mode(), err)
	}
	if st, _ := os.Stat(file); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("authorized_keys mode %v", st.Mode())
	}

	// Same key with another comment: not added twice.
	added, err = authorize(ctx, r, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample other") // gitleaks:allow
	if err != nil || added {
		t.Fatalf("second add: %v %v", added, err)
	}

	// A file without a final newline keeps its last line intact.
	if err := os.WriteFile(file, []byte("ssh-rsa AAAAB3 old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := authorize(ctx, r, line); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	if string(b) != "ssh-rsa AAAAB3 old\n"+line+"\n" {
		t.Fatalf("file is %q", b)
	}

	// Quotes and shell characters in the comment are written literally.
	odd := "ssh-ed25519 AAAAodd it's $(touch pwned) `x`"
	if _, err := authorize(ctx, r, odd); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "pwned")); err == nil {
		t.Fatal("comment was run by the shell")
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), odd+"\n") {
		t.Fatalf("odd comment not written literally: %q", b)
	}

	for _, bad := range []string{"", "ssh-ed25519", "a b\nc d", "-o x"} {
		if _, err := authorize(ctx, r, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
