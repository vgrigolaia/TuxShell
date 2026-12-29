package files

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// native is this computer's end of a copy without a shell, for Windows, which has no sh and another tar. It speaks the
// same tar stream as the scripts. Links aren't copied: Windows lets only administrators make them, and one that points
// to another computer would log in there as soon as someone opens the folder.
type native struct {
	// skipped lists what wasn't copied, as paths from the copied item on.
	skipped []string
	// fromServer marks what arrives as downloaded.
	fromServer bool
}

var errUnexpected = errors.New("the copy didn't arrive as expected")

// localName is what a server's file name becomes here: Windows doesn't allow all of them.
func localName(name string) string {
	if runtime.GOOS != "windows" {
		return name
	}
	name = windowsName(strings.Map(func(r rune) rune {
		if r == '\\' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name))
	if name == "" {
		return "_"
	}
	return name
}

// stoppable ends a stream when ctx does.
type stoppable struct {
	ctx context.Context
	r   io.Reader
	w   io.Writer
}

func (s stoppable) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.r.Read(p)
}

func (s stoppable) Write(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.w.Write(p)
}

func (n *native) send(ctx context.Context, dir, name string, w io.Writer) error {
	tw := tar.NewWriter(stoppable{ctx: ctx, w: w})
	base := filepath.Join(dir, name)
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		to := path.Join(name, filepath.ToSlash(rel))
		if !d.IsDir() && !d.Type().IsRegular() {
			if rel == "." {
				return errors.New("only files and folders can be copied, not links")
			}
			n.skipped = append(n.skipped, to)
			return nil
		}
		return sendOne(tw, p, to)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("not found")
	}
	if err != nil {
		return err
	}
	return tw.Close()
}

// sendOne adds the file or folder p to the archive as name.
func sendOne(tw *tar.Writer, p, name string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat() // of what is open, whatever is at p by now
	if err != nil {
		return err
	}
	h := &tar.Header{Name: name, ModTime: info.ModTime(), Format: tar.FormatPAX, Mode: int64(info.Mode().Perm())}
	h.ModTime = h.ModTime.Truncate(1e9)
	if info.IsDir() {
		h.Typeflag, h.Name = tar.TypeDir, name+"/"
	} else {
		h.Typeflag, h.Size = tar.TypeReg, info.Size()
	}
	if runtime.GOOS == "windows" { // has no such permissions; Go makes up 666 and 777
		if h.Mode = 0o644; info.IsDir() {
			h.Mode = 0o755
		}
	}
	if err := tw.WriteHeader(h); err != nil || info.IsDir() {
		return err
	}
	if _, err := io.CopyN(tw, f, h.Size); errors.Is(err, io.EOF) {
		return fmt.Errorf("%s changed while it was copied", name)
	} else if err != nil {
		return err
	}
	return nil
}

func (n *native) receive(ctx context.Context, dir, name, tmp string, replace bool, r io.Reader) error {
	if _, err := os.Lstat(filepath.Join(dir, localName(name))); err == nil && !replace {
		return ErrExists
	}
	if err := os.Mkdir(filepath.Join(dir, tmp), 0o700); err != nil {
		return err
	}
	// Nothing in the archive can get out of the folder through root.
	root, err := os.OpenRoot(filepath.Join(dir, tmp))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	r = stoppable{ctx: ctx, r: r}
	tr := tar.NewReader(r)
	made := map[string]string{} // what each name in the folder was called on the server
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/"), "/")
		if parts[0] != name {
			return errUnexpected
		}
		for i, p := range parts {
			if p == "" || p == "." || p == ".." {
				return errUnexpected
			}
			parts[i] = localName(p)
		}
		if err := n.unpack(root, tr, h, strings.Join(parts, "/"), made); err != nil {
			return err
		}
	}
	// The sender may pad the archive, and reports its errors at the very end.
	_, err = io.Copy(io.Discard, r)
	return err
}

// unpack writes one entry of the archive as to.
func (n *native) unpack(root *os.Root, tr *tar.Reader, h *tar.Header, to string, made map[string]string) error {
	from := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
	switch h.Typeflag {
	case tar.TypeDir, tar.TypeReg, tar.TypeLink:
	default: // symbolic links, devices, pipes
		if !strings.Contains(from, "/") {
			return errors.New("only files and folders can be copied here, not links")
		}
		n.skipped = append(n.skipped, from)
		return nil
	}
	taken := func(err error) error {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s: this computer can't keep it next to another file with almost the same name", from)
		}
		return err
	}
	if h.Typeflag == tar.TypeDir {
		if made[to] == from {
			return nil
		}
		made[to] = from
		return taken(root.Mkdir(to, 0o755))
	}
	var data io.Reader = tr
	if h.Typeflag == tar.TypeLink { // another name of a file that came before
		parts := strings.Split(strings.TrimPrefix(h.Linkname, "./"), "/")
		for i := range parts {
			parts[i] = localName(parts[i])
		}
		first, err := root.Open(strings.Join(parts, "/"))
		if err != nil {
			return err
		}
		defer first.Close()
		data = first
	}
	f, err := root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return taken(err)
	}
	made[to] = from
	_, err = io.Copy(f, data)
	if err == nil && runtime.GOOS != "windows" {
		err = f.Chmod(fs.FileMode(h.Mode) & 0o777)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n.fromServer {
		platform.MarkDownloaded(filepath.Join(root.Name(), filepath.FromSlash(to)))
	}
	_ = root.Chtimes(to, h.ModTime, h.ModTime) // as tar does; no harm if it can't
	return nil
}

func (*native) commit(_ context.Context, dir, name, tmp string, replace bool) error {
	name = localName(name)
	in, to, old := filepath.Join(dir, tmp), filepath.Join(dir, name), filepath.Join(dir, tmp+"-old")
	got, err := os.ReadDir(in)
	if err != nil {
		return err
	}
	if len(got) != 1 || got[0].Name() != name {
		return errUnexpected
	}
	had := false
	if _, err := os.Lstat(to); err == nil {
		if !replace {
			return ErrExists
		}
		if err := os.Rename(to, old); err != nil {
			return err
		}
		had = true
	}
	if err := os.Rename(filepath.Join(in, name), to); err != nil {
		if had {
			if back := os.Rename(old, to); back != nil {
				return fmt.Errorf("%w; the old one is now called %s", err, filepath.Base(old))
			}
		}
		return err
	}
	if had {
		if err := os.RemoveAll(old); err != nil {
			return fmt.Errorf("copied, but the old one couldn't be deleted completely: %w", err)
		}
	}
	return os.Remove(in)
}

func (*native) cleanup(dir, tmp string) { _ = os.RemoveAll(filepath.Join(dir, tmp)) }

// inside reports whether dir is the folder item or in it. Copying a folder into itself would never end.
func inside(dir, item string) bool {
	rel, err := filepath.Rel(filepath.Clean(item), filepath.Clean(dir)) // ignores upper and lower case on Windows
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
