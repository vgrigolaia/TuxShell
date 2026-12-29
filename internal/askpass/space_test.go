package askpass_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/askpass"
)

// The program can be in "C:\Program Files": the real OpenSSH must still be able to ask it.
func TestProgramFolderWithSpace(t *testing.T) {
	keygen := "ssh-keygen"
	if runtime.GOOS == "windows" {
		keygen = filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh-keygen.exe")
	}
	if _, err := exec.LookPath(keygen); err != nil {
		t.Skip("no ssh-keygen here")
	}
	dir := filepath.Join(t.TempDir(), "Program Files")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(dir, "helper.exe")
	src := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nimport \"os\"\n\nfunc main() { os.Stdout.WriteString(\"open sesame\\n\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", helper, src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command(keygen, "-q", "-t", "ed25519", "-N", "open sesame", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cmd := exec.Command(keygen, "-y", "-f", key)
	cmd.Env = append(os.Environ(), askpass.Env(helper, "unused", "unused")...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("ssh-keygen can't ask %s: %v: %s", helper, err, out)
	}
}
