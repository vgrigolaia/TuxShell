package files

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// tarSide sends a ready-made archive, as a server that may be hostile.
type tarSide struct {
	side
	data []byte
}

func (s tarSide) send(_ context.Context, _, _ string, w io.Writer) error {
	_, err := w.Write(s.data)
	return err
}

func archive(t *testing.T, entries ...tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range entries {
		body := ""
		if h.Typeflag == tar.TypeReg {
			body = "from " + h.Name
			h.Size = int64(len(body))
		}
		if h.Mode == 0 {
			h.Mode = 0o755
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func dirEntry(name string) tar.Header  { return tar.Header{Typeflag: tar.TypeDir, Name: name} }
func fileEntry(name string) tar.Header { return tar.Header{Typeflag: tar.TypeReg, Name: name} }

func put(t *testing.T, p, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func holds(t *testing.T, p, want string) {
	t.Helper()
	if got, err := os.ReadFile(p); err != nil || string(got) != want {
		t.Errorf("%s = %q, %v; want %q", filepath.Base(p), got, err, want)
	}
}

func copyOne(src side, from string, dst side, to, name string, replace bool) error {
	return copyItem(context.Background(), src, from, dst, to, name, replace, func(int64, bool) {})
}

// Every pair of ends must understand each other: this is how Windows talks to a server.
func TestNativeCopy(t *testing.T) {
	ends := map[string]func() side{"native": func() side { return &native{} }}
	if gnuTar() {
		ends["script"] = func() side { return remote{shell{}} }
	}
	for sn, src := range ends {
		for dn, dst := range ends {
			if dn == "script" && (sn == "script" || !gnuHost()) {
				continue
			}
			t.Run(sn+" to "+dn, func(t *testing.T) {
				from, to := t.TempDir(), t.TempDir()
				long := strings.Repeat("long name ", 12) + "ქართული.txt"
				put(t, filepath.Join(from, "site", "a", long), "deep")
				put(t, filepath.Join(from, "site", "empty.txt"), "")
				put(t, filepath.Join(from, "site", "big"), strings.Repeat("0123456789", 100_000))
				if err := os.Mkdir(filepath.Join(from, "site", "nothing in it"), 0o755); err != nil {
					t.Fatal(err)
				}
				put(t, filepath.Join(from, "-one file"), "one")
				when := time.Date(2020, 5, 4, 3, 2, 1, 0, time.UTC)
				if err := os.Chtimes(filepath.Join(from, "-one file"), when, when); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"site", "-one file"} {
					if err := copyOne(src(), from, dst(), to, name, false); err != nil {
						t.Fatal(name, err)
					}
				}
				holds(t, filepath.Join(to, "site", "a", long), "deep")
				holds(t, filepath.Join(to, "site", "empty.txt"), "")
				holds(t, filepath.Join(to, "site", "big"), strings.Repeat("0123456789", 100_000))
				holds(t, filepath.Join(to, "-one file"), "one")
				if info, err := os.Stat(filepath.Join(to, "site", "nothing in it")); err != nil || !info.IsDir() {
					t.Errorf("empty folder: %v", err)
				}
				if info, err := os.Stat(filepath.Join(to, "-one file")); err != nil || !info.ModTime().Equal(when) {
					t.Errorf("time = %v, %v", info, err)
				}

				// Again: only with replace, and then nothing of the old one stays.
				put(t, filepath.Join(to, "site", "old"), "old")
				if err := copyOne(src(), from, dst(), to, "site", false); !errors.Is(err, ErrExists) {
					t.Errorf("existing: %v", err)
				}
				holds(t, filepath.Join(to, "site", "old"), "old")
				if err := copyOne(src(), from, dst(), to, "site", true); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(to, "site", "old")); !os.IsNotExist(err) {
					t.Errorf("the old folder wasn't replaced: %v", err)
				}
				if err := copyOne(src(), from, dst(), to, "missing", false); err == nil {
					t.Error("copied something that isn't there")
				}
				if l := leftovers(t, to); len(l) != 0 {
					t.Errorf("left behind %q", l)
				}
			})
		}
	}
}

func TestNativeRefusesWhatWasntAsked(t *testing.T) {
	outside := t.TempDir()
	put(t, filepath.Join(outside, "secret"), "secret")
	for what, data := range map[string][]byte{
		"another name":      archive(t, fileEntry("other")),
		"two items":         archive(t, dirEntry("x/"), fileEntry("y")),
		"parent":            archive(t, dirEntry("x/"), fileEntry("x/../../evil")),
		"full path":         archive(t, fileEntry("/x")),
		"nothing":           archive(t),
		"the same twice":    archive(t, dirEntry("x/"), fileEntry("x/a"), fileEntry("x/a")),
		"only a link":       archive(t, tar.Header{Typeflag: tar.TypeSymlink, Name: "x", Linkname: outside}),
		"hard link outside": archive(t, dirEntry("x/"), tar.Header{Typeflag: tar.TypeLink, Name: "x/l", Linkname: "../../secret"}),
		"hard link by path": archive(t, dirEntry("x/"), tar.Header{Typeflag: tar.TypeLink, Name: "x/l", Linkname: filepath.ToSlash(filepath.Join(outside, "secret"))}),
		"cut off":           archive(t, dirEntry("x/"), fileEntry("x/a"))[:1030],
		"not an archive":    []byte(strings.Repeat("hello", 400)),
	} {
		parent := t.TempDir()
		to := filepath.Join(parent, "to")
		put(t, filepath.Join(to, "x"), "mine")
		if err := copyOne(tarSide{data: data}, "/", &native{}, to, "x", true); err == nil {
			t.Errorf("%s: accepted", what)
		}
		holds(t, filepath.Join(to, "x"), "mine")
		for _, dir := range []string{parent, to} {
			if got, _ := os.ReadDir(dir); len(got) != 1 {
				t.Errorf("%s: left %v", what, got)
			}
		}
	}
}

func TestNativeLinks(t *testing.T) {
	to := t.TempDir()
	n := &native{}
	data := archive(t, dirEntry("x/"), fileEntry("x/a"),
		tar.Header{Typeflag: tar.TypeLink, Name: "x/same", Linkname: "x/a"},
		tar.Header{Typeflag: tar.TypeSymlink, Name: "x/link", Linkname: `\\evil\share`},
		tar.Header{Typeflag: tar.TypeFifo, Name: "x/pipe"})
	if err := copyOne(tarSide{data: data}, "/", n, to, "x", false); err != nil {
		t.Fatal(err)
	}
	holds(t, filepath.Join(to, "x", "same"), "from x/a")
	if !slices.Equal(n.skipped, []string{"x/link", "x/pipe"}) {
		t.Errorf("skipped = %q", n.skipped)
	}
	if got, _ := os.ReadDir(filepath.Join(to, "x")); len(got) != 2 {
		t.Errorf("made %v", got)
	}

	// Sending: links in a folder are left out, a link itself is refused.
	from := t.TempDir()
	put(t, filepath.Join(from, "d", "f"), "f")
	if err := os.Symlink("f", filepath.Join(from, "d", "l")); err != nil {
		t.Skip("can't make links here:", err)
	}
	n = &native{}
	if err := copyOne(n, from, &native{}, to, "d", false); err != nil || !slices.Equal(n.skipped, []string{"d/l"}) {
		t.Errorf("folder with a link: %v, skipped %q", err, n.skipped)
	}
	if err := copyOne(&native{}, filepath.Join(from, "d"), &native{}, to, "l", false); err == nil {
		t.Error("sent a link")
	}
}

func TestNativePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no such permissions")
	}
	to := t.TempDir()
	h := fileEntry("x")
	h.Mode = 0o6751
	if err := copyOne(tarSide{data: archive(t, h)}, "/", &native{}, to, "x", false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(to, "x")); err != nil || info.Mode() != 0o751 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
}

func TestNativeCancel(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, filepath.Join(from, "x"), strings.Repeat("x", 1<<20))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := copyItem(ctx, &native{}, from, &native{}, to, "x", false, func(int64, bool) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if got, _ := os.ReadDir(to); len(got) != 0 {
		t.Errorf("left %v", got)
	}
}

func TestNativeWindowsNames(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows changes names")
	}
	to := t.TempDir()
	data := archive(t, dirEntry("a:b/"), fileEntry(`a:b/c\d`), fileEntry("a:b/NUL"), fileEntry("a:b/dot."),
		tar.Header{Typeflag: tar.TypeLink, Name: "a:b/again", Linkname: "a:b/dot."})
	if err := copyOne(tarSide{data: data}, "/", &native{}, to, "a:b", false); err != nil {
		t.Fatal(err)
	}
	holds(t, filepath.Join(to, "a_b", "c_d"), `from a:b/c\d`)
	holds(t, filepath.Join(to, "a_b", "_NUL"), "from a:b/NUL")
	holds(t, filepath.Join(to, "a_b", "dot"), "from a:b/dot.")
	holds(t, filepath.Join(to, "a_b", "again"), "from a:b/dot.")
	// Two files that would become one: nothing may be lost silently.
	for _, pair := range [][2]string{{"x/A", "x/a"}, {"x/a:b", "x/a_b"}, {"x/D/", "x/d/"}} {
		one, two := fileEntry(pair[0]), fileEntry(pair[1])
		if strings.HasSuffix(pair[0], "/") {
			one, two = dirEntry(pair[0]), dirEntry(pair[1])
		}
		if err := copyOne(tarSide{data: archive(t, dirEntry("x/"), one, two)}, "/", &native{}, to, "x", false); err == nil {
			t.Errorf("%q: one file was lost", pair)
		}
	}
	if l := leftovers(t, to); len(l) != 0 {
		t.Errorf("left behind %q", l)
	}
}

func TestCopyIntoItself(t *testing.T) {
	svc, _ := NewService(fakeRemotes{}, nil)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "d", "sub", "f"), "f")
	put(t, filepath.Join(dir, "d2", "f"), "f")
	local := Location{Kind: "local"}
	if _, err := svc.Copy(context.Background(), "c", local, dir, []string{"d"}, local, filepath.Join(dir, "d", "sub"), false); err == nil {
		t.Error("copied a folder into itself")
	}
	res, err := svc.Copy(context.Background(), "c", local, filepath.ToSlash(dir), []string{"d"}, local, filepath.ToSlash(filepath.Join(dir, "d2")), false)
	if err != nil || len(res.Copied) != 1 {
		t.Errorf("copy = %+v, %v", res, err)
	}
}

func TestCopyFromServerIsMarked(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows marks downloads")
	}
	for _, server := range []bool{true, false} {
		to := t.TempDir()
		data := archive(t, dirEntry("x/"), fileEntry("x/run.ps1"))
		if err := copyOne(tarSide{data: data}, "/", &native{fromServer: server}, to, "x", false); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(filepath.Join(to, "x", "run.ps1") + ":Zone.Identifier")
		if marked := err == nil; marked != server {
			t.Errorf("from a server: %v, marked: %v", server, marked)
		}
	}
}
