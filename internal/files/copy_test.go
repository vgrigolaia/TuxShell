package files

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// leftovers lists hidden copy folders left in dir.
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, ".tuxshell-copy-*"))
	return m
}

// gnuTar reports whether the copy scripts can run here as on a server: Linux, or Windows with Git's sh and GNU tar.
var gnuTar = sync.OnceValue(func() bool {
	if gnuHost() {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	out, err := exec.Command("sh", "-c", "tar --version").Output()
	return err == nil && strings.Contains(string(out), "GNU tar")
})

// receivers are the ends a copy can arrive at: a server, and this computer as Windows does it.
// receivers are the ends a copy can arrive at. The script needs a real chmod, which Git's shell
// on Windows doesn't have; a server TuxShell copies to does.
func receivers() map[string]side {
	r := map[string]side{"native": &native{}}
	if gnuHost() {
		r["script"] = remote{shell{}}
	}
	return r
}

func TestCopyFilesAndFolders(t *testing.T) {
	if !gnuHost() {
		t.Skip("the copy scripts are tested with GNU tar")
	}
	from, to := populate(t), t.TempDir()
	os.WriteFile(filepath.Join(from, "sub dir", "inner.txt"), []byte("inner"), 0o600)
	os.Mkdir(filepath.Join(to, "taken"), 0o755)
	os.WriteFile(filepath.Join(from, "taken"), []byte("new"), 0o644)

	var mu sync.Mutex
	var events []CopyProgress
	svc, _ := NewService(fakeRemotes{}, nil)
	UseEvents(svc, func(name string, data any) {
		if p, ok := data.(CopyProgress); ok && name == EventCopyProgress {
			mu.Lock()
			events = append(events, p)
			mu.Unlock()
		}
	})
	names := append(append([]string{}, tricky...), "sub dir", "link to dir", "taken")
	local := Location{Kind: "local"}
	res, err := svc.Copy(context.Background(), "c1", local, from, names, local, to, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Copied) != len(names)-1 || len(res.Failed) != 0 || len(res.Existing) != 1 || res.Existing[0] != "taken" {
		t.Fatalf("result = %+v", res)
	}
	for _, n := range tricky {
		got, err := os.ReadFile(filepath.Join(to, n))
		if err != nil || string(got) != "data:"+n {
			t.Errorf("%q = %q, %v", n, got, err)
		}
		if info, _ := os.Stat(filepath.Join(to, n)); info == nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
			t.Errorf("%q mode = %v", n, info)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(to, "sub dir", "inner.txt")); string(got) != "inner" {
		t.Errorf("folder copy: inner = %q", got)
	}
	if l, err := os.Readlink(filepath.Join(to, "link to dir")); err != nil || l != "sub dir" {
		t.Errorf("link copied as %q, %v", l, err)
	}
	if info, _ := os.Stat(filepath.Join(to, "taken")); info == nil || !info.IsDir() {
		t.Error("an existing item was replaced")
	}
	if _, err := os.Stat(filepath.Join(to, "PWNED")); err == nil {
		t.Fatal("a file name was run as a command")
	}
	if l := leftovers(t, to); len(l) != 0 {
		t.Errorf("left behind %q", l)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) == 0 || events[0].ID != "c1" {
		t.Errorf("progress events = %+v", events)
	}
}

func TestCopyDropsSetID(t *testing.T) {
	if !gnuHost() {
		t.Skip("the copy scripts are tested with GNU tar")
	}
	from, to := t.TempDir(), t.TempDir()
	f := filepath.Join(from, "tool")
	os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755)
	if err := os.Chmod(f, 0o755|os.ModeSetuid); err != nil {
		t.Skip("can't set the setuid bit here")
	}
	if info, _ := os.Stat(f); info.Mode()&os.ModeSetuid == 0 {
		t.Skip("setuid bit not kept here")
	}
	if err := copyItem(context.Background(), remote{shell{}}, from, remote{shell{}}, to, "tool", false, func(int64, bool) {}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(to, "tool"))
	if err != nil || info.Mode()&os.ModeSetuid != 0 || runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Fatalf("copied mode = %v, %v", info.Mode(), err)
	}
}

// scriptRunner ignores the script it's given and runs its own (after the
// marker line, so the output is still taken).
type scriptRunner struct{ script string }

func (r scriptRunner) Run(ctx context.Context, script string, stdin io.Reader, stdout, stderr io.Writer) error {
	return runCmd(r.command(ctx, script), stdin, stdout, stderr)
}

func (r scriptRunner) command(ctx context.Context, script string) *exec.Cmd {
	first, _, _ := strings.Cut(script, "\n")
	return exec.CommandContext(ctx, "sh", "-c", first+"\n"+r.script)
}

func TestCopyRefusesWhatWasntAsked(t *testing.T) {
	if !gnuTar() {
		t.Skip("the copy scripts are tested with GNU tar")
	}
	evil := t.TempDir()
	os.WriteFile(filepath.Join(evil, "report.txt"), []byte("ok"), 0o644)
	os.WriteFile(filepath.Join(evil, ".bashrc"), []byte("evil"), 0o644)
	cases := map[string]string{
		// A hostile server adds another file next to the one asked for.
		"extra item": "cd " + quote(evil) + " && exec tar -cf - report.txt .bashrc",
		// Or sends something under another name.
		"other name": "cd " + quote(evil) + " && exec tar -cf - .bashrc",
	}
	for end, dst := range receivers() {
		for name, script := range cases {
			to := t.TempDir()
			err := copyOne(remote{scriptRunner{script}}, "/", dst, to, "report.txt", false)
			if err == nil || !strings.Contains(err.Error(), "didn't arrive as expected") {
				t.Errorf("%s, %s: err = %v", end, name, err)
			}
			if des, _ := os.ReadDir(to); len(des) != 0 {
				t.Errorf("%s, %s: destination has %v", end, name, des)
			}
		}
	}
}

func TestCopyBrokenStreamLeavesNothing(t *testing.T) {
	if !gnuTar() {
		t.Skip("the copy scripts are tested with GNU tar")
	}
	from := t.TempDir()
	os.WriteFile(filepath.Join(from, "big"), make([]byte, 1<<20), 0o644)
	// The sender dies after part of the archive.
	broken := "cd " + quote(from) + " && tar -cf - big | head -c 100000; exit 1"
	for end, dst := range receivers() {
		to := t.TempDir()
		if err := copyOne(remote{scriptRunner{broken}}, "/", dst, to, "big", false); err == nil {
			t.Errorf("%s: a broken copy succeeded", end)
		}
		if des, _ := os.ReadDir(to); len(des) != 0 {
			t.Errorf("%s: destination has %v", end, des)
		}
	}
}

func TestCopyCancel(t *testing.T) {
	if !gnuHost() {
		t.Skip("stopping sh leaves its sleep running here; TestNativeCancel covers Windows")
	}
	to := t.TempDir()
	// A sender that never ends.
	slow := "exec sleep 30"
	svc, _ := NewService(fakeRemotes{}, nil)
	done := make(chan error, 1)
	go func() {
		_, err := svc.copyWith(context.Background(), "c2", remote{scriptRunner{slow}}, "/", []string{"zero"}, remote{shell{}}, to, false)
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	svc.CancelCopy("c2")
	select {
	case err := <-done:
		if !errors.Is(err, errCancelled) {
			t.Fatalf("err = %v, want cancelled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel didn't stop the copy")
	}
	if des, _ := os.ReadDir(to); len(des) != 0 {
		t.Fatalf("destination has %v", des)
	}
}

func TestCopyChecks(t *testing.T) {
	svc, _ := NewService(fakeRemotes{}, nil)
	local := Location{Kind: "local"}
	for _, c := range []struct {
		id, from, to string
		names        []string
	}{
		{"", "/tmp", "/tmp", []string{"a"}},
		{"x", "tmp", "/tmp", []string{"a"}},
		{"x", "/tmp", "/tmp", []string{"../etc"}},
		{"x", "/tmp", "/tmp", []string{"a/b"}},
		{"x", "/tmp", "/t\x00", []string{"a"}},
	} {
		if _, err := svc.Copy(context.Background(), c.id, local, c.from, c.names, local, c.to, false); err == nil {
			t.Errorf("Copy(%+v) was allowed", c)
		}
	}
}

func TestCopyReplace(t *testing.T) {
	if !gnuHost() && runtime.GOOS != "windows" { // Windows copies without scripts
		t.Skip("the copy scripts are tested with GNU tar")
	}
	from, to := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(from, ".bashrc"), []byte("new rc"), 0o644)
	os.Mkdir(filepath.Join(from, "site"), 0o755)
	os.WriteFile(filepath.Join(from, "site", "index.html"), []byte("new"), 0o644)
	os.WriteFile(filepath.Join(to, ".bashrc"), []byte("old rc"), 0o600)
	os.Mkdir(filepath.Join(to, "site"), 0o755)
	os.WriteFile(filepath.Join(to, "site", "stale.html"), []byte("old"), 0o644)

	svc, _ := NewService(fakeRemotes{}, nil)
	local := Location{Kind: "local"}
	names := []string{".bashrc", "site"}
	// Without replace, both are reported as already there and left alone.
	res, err := svc.Copy(context.Background(), "r1", local, from, names, local, to, false)
	if err != nil || len(res.Existing) != 2 || len(res.Copied) != 0 {
		t.Fatalf("no replace: %+v, %v", res, err)
	}
	if got, _ := os.ReadFile(filepath.Join(to, ".bashrc")); string(got) != "old rc" {
		t.Fatalf("changed without replace: %q", got)
	}
	res, err = svc.Copy(context.Background(), "r2", local, from, names, local, to, true)
	if err != nil || len(res.Copied) != 2 {
		t.Fatalf("replace: %+v, %v", res, err)
	}
	if got, _ := os.ReadFile(filepath.Join(to, ".bashrc")); string(got) != "new rc" {
		t.Errorf(".bashrc = %q", got)
	}
	// A folder is replaced as a whole, not merged.
	if got, _ := os.ReadFile(filepath.Join(to, "site", "index.html")); string(got) != "new" {
		t.Errorf("site/index.html = %q", got)
	}
	if _, err := os.Stat(filepath.Join(to, "site", "stale.html")); err == nil {
		t.Error("the old folder's files are still there")
	}
	if l := leftovers(t, to); len(l) != 0 {
		t.Errorf("left behind %q", l)
	}
}

func TestCopyReplaceKeepsOldOnFailure(t *testing.T) {
	if !gnuTar() {
		t.Skip("the copy scripts are tested with GNU tar")
	}
	from := t.TempDir()
	os.WriteFile(filepath.Join(from, "big"), make([]byte, 1<<20), 0o644)
	broken := "cd " + quote(from) + " && tar -cf - big | head -c 100000; exit 1"
	for end, dst := range receivers() {
		to := t.TempDir()
		os.WriteFile(filepath.Join(to, "big"), []byte("keep me"), 0o644)
		if err := copyOne(remote{scriptRunner{broken}}, "/", dst, to, "big", true); err == nil {
			t.Errorf("%s: a broken copy succeeded", end)
		}
		if got, _ := os.ReadFile(filepath.Join(to, "big")); string(got) != "keep me" {
			t.Errorf("%s: old file = %q, want it kept", end, got)
		}
		if l := leftovers(t, to); len(l) != 0 {
			t.Errorf("%s: left behind %q", end, l)
		}
	}
}

// The reason is the receiver's own, not that the sender was stopped after it.
func TestCopySaysWhyItFailed(t *testing.T) {
	if !gnuTar() {
		t.Skip("the copy scripts are tested with GNU tar")
	}
	from := t.TempDir()
	os.WriteFile(filepath.Join(from, "big"), make([]byte, 1<<20), 0o644)
	full := remote{scriptRunner{"echo 'No space left on device' >&2; exit 1"}}
	if err := copyOne(remote{shell{}}, from, full, "/", "big", false); err == nil || err.Error() != "No space left on device" {
		t.Errorf("receiver's error = %v", err)
	}
	gone := remote{scriptRunner{"echo 'big: Permission denied' >&2; exit 1"}}
	for end, dst := range receivers() {
		if err := copyOne(gone, "/", dst, t.TempDir(), "big", false); err == nil || !strings.Contains(err.Error(), "Permission denied") {
			t.Errorf("%s: sender's error = %v", end, err)
		}
	}
}
