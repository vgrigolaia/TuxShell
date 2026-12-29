package login

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/console"
	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/sshtest"
)

// The system's own ssh logs in with a saved password: the host key question goes through the helper to the terminal,
// the password goes to ssh and is never shown.
func TestRealSSHSavedPassword(t *testing.T) {
	sshExe, err := exec.LookPath(platform.SSHTool("ssh"))
	if err != nil {
		t.Skip("no ssh")
	}
	const password = "correct horse 7" // gitleaks:allow
	port := sshtest.Serve(t, password, func(_ string, ch io.ReadWriteCloser, _ io.Writer) int {
		_, _ = ch.Write([]byte("LOGGED_IN\r\n"))
		return 0
	})
	f := setup(t)
	if f.svc.exe, err = os.Executable(); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SavePassword(f.host.ID, password, ""); err != nil {
		t.Fatal(err)
	}
	env, started, end := f.svc.Begin("s1", f.host.ID, f.svc.Target(f.host.ID))
	defer end()
	cmd := exec.Command(sshExe, "-F", "none", "-p", port, "-o", "PubkeyAuthentication=no", "-o", "IdentityAgent=none",
		"-o", "UserKnownHostsFile="+filepath.ToSlash(filepath.Join(t.TempDir(), "known_hosts")), "-o", "GlobalKnownHostsFile=none",
		"-o", "StrictHostKeyChecking=ask", "-tt", "root@127.0.0.1", "hello")
	cmd.Env = append(os.Environ(), env...)
	con, err := console.Start(cmd, 200, 24)
	if err != nil {
		t.Fatal(err)
	}
	started(con.PID())
	stop := time.AfterFunc(30*time.Second, func() { _ = con.HangUp() })
	defer stop.Stop()

	var out strings.Builder
	buf := make([]byte, 4096)
	answered := false
	for {
		n, err := con.Read(buf)
		out.Write(buf[:n])
		if !answered && strings.Contains(out.String(), "(yes/no") {
			answered = true
			_, _ = con.Write([]byte("yes\r"))
		}
		if err != nil {
			break
		}
	}
	code := con.Wait()
	_ = con.Close()
	got := out.String()
	if code != 0 || !answered || !strings.Contains(got, "LOGGED_IN") {
		t.Fatalf("exit code %d, output:\n%q", code, got)
	}
	if strings.Contains(got, password) {
		t.Fatal("the password was shown")
	}
	if len(f.asked) != 0 {
		t.Error("asked for a password that was saved")
	}
}
