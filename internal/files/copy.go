package files

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/applock"
)

// Copy between two locations (two servers, or a server and this computer):
// TuxShell streams a tar of each item from the source's connection straight
// into the destination's, so nothing is saved on this computer and the two
// servers never need to reach or log in to each other.
//
// The destination unpacks into a hidden folder first. Only when both sides
// finished cleanly is the item moved into place, so a cancelled or broken
// copy never leaves a partial file that looks complete.

// CopyResult reports what was copied, what was skipped because that name is
// already there (the panel offers to replace those), and other failures with
// the reason.
type CopyResult struct {
	Copied   []string `json:"copied"`
	Existing []string `json:"existing"`
	Failed   []string `json:"failed"`
}

// CopyProgress is emitted while a copy runs: the item and the bytes sent so far.
type CopyProgress struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// EventCopyProgress reports a running copy (a CopyProgress).
const EventCopyProgress = "files:progress"

// errCancelled is returned when the user stops a copy.
var errCancelled = errors.New("cancelled")

// progressEvery throttles progress events.
const progressEvery = 250 * time.Millisecond

// shell runs scripts on this computer, for copies to or from it.
type shell struct{}

func (shell) Run(ctx context.Context, script string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// scripts returns something that runs the copy scripts at loc.
func (s *Service) scripts(loc Location) (remote, error) {
	if loc.Kind == "local" {
		if runtime.GOOS == "windows" {
			return remote{}, errors.New("copying folders to or from this computer isn't ready on Windows yet; use Upload and Download")
		}
		return remote{shell{}}, nil
	}
	b, err := s.backend(loc)
	if err != nil {
		return remote{}, err
	}
	r, ok := b.(remote)
	if !ok {
		return remote{}, fmt.Errorf("can't copy with location %q", loc.Kind)
	}
	return r, nil
}

// Copy copies names from fromDir at from into toDir at to. Items that exist
// there are skipped, unless replace is set (the user confirmed replacing
// them): then the old item is deleted once the new one has fully arrived.
// id lets CancelCopy stop it and tags its progress events.
func (s *Service) Copy(ctx context.Context, id string, from Location, fromDir string, names []string, to Location, toDir string, replace bool) (CopyResult, error) {
	if err := applock.Guard(); err != nil {
		return CopyResult{}, err
	}
	res := CopyResult{Copied: []string{}, Existing: []string{}, Failed: []string{}}
	if id == "" || len(id) > 64 {
		return res, errors.New("bad copy id")
	}
	if runtime.GOOS == "windows" { // before the path check, which is for servers
		for _, loc := range []Location{from, to} {
			if loc.Kind == "local" {
				_, err := s.scripts(loc)
				return res, err
			}
		}
	}
	for _, d := range []string{fromDir, toDir} {
		if !strings.HasPrefix(d, "/") || strings.ContainsRune(d, 0) {
			return res, errors.New("not a folder path")
		}
	}
	for _, n := range names {
		if err := checkName(n); err != nil {
			return res, fmt.Errorf("%s: %w", n, err)
		}
	}
	src, err := s.scripts(from)
	if err != nil {
		return res, err
	}
	dst, err := s.scripts(to)
	if err != nil {
		return res, err
	}
	return s.copyWith(ctx, id, src, fromDir, names, dst, toDir, replace)
}

// copyWith runs a checked copy between two script runners.
func (s *Service) copyWith(ctx context.Context, id string, src remote, fromDir string, names []string, dst remote, toDir string, replace bool) (CopyResult, error) {
	res := CopyResult{Copied: []string{}, Existing: []string{}, Failed: []string{}}
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	s.mu.Lock()
	if _, busy := s.copies[id]; busy {
		s.mu.Unlock()
		return res, errors.New("that copy is already running")
	}
	s.copies[id] = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.copies, id)
		s.mu.Unlock()
	}()

	for _, name := range names {
		progress := s.progress(id, name)
		err := copyItem(ctx, src, fromDir, dst, toDir, name, replace, progress)
		switch {
		case err == nil:
			res.Copied = append(res.Copied, name)
		case ctx.Err() != nil:
			if errors.Is(ctx.Err(), context.Canceled) {
				return res, errCancelled
			}
			return res, ctx.Err()
		case errors.Is(err, ErrNotConnected):
			return res, err
		case errors.Is(err, ErrExists):
			res.Existing = append(res.Existing, name)
		default:
			res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", name, err))
		}
	}
	return res, nil
}

// CancelCopy stops a running copy; what it had already copied stays.
func (s *Service) CancelCopy(id string) {
	s.mu.Lock()
	cancel := s.copies[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// progress returns a counter that reports bytes for one item, throttled.
func (s *Service) progress(id, name string) func(n int64, done bool) {
	emit := s.edit.emit
	var last time.Time
	return func(n int64, done bool) {
		if emit == nil || (!done && time.Since(last) < progressEvery) {
			return
		}
		last = time.Now()
		emit(EventCopyProgress, CopyProgress{ID: id, Name: name, Bytes: n})
	}
}

// copyItem streams one file or folder from src to dst.
func copyItem(ctx context.Context, src remote, fromDir string, dst remote, toDir, name string, replace bool, progress func(int64, bool)) error {
	tmp, err := copyTemp()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	pr, pw := io.Pipe()
	sent := make(chan error, 1)
	go func() {
		err := src.run(ctx, sendScript(fromDir, name), nil, pw)
		pw.CloseWithError(err) // nil: the reader sees the end of the stream
		sent <- err
	}()
	count := &countingReader{r: pr, progress: progress}
	recvErr := mapExists(dst.run(ctx, receiveScript(toDir, name, tmp, replace), count, nil))
	if recvErr != nil {
		cancel()
		pr.CloseWithError(recvErr)
	}
	sendErr := <-sent
	progress(count.n.Load(), true)

	if sendErr == nil && recvErr == nil {
		if err := mapExists(dst.run(ctx, commitScript(toDir, name, tmp, replace), nil, nil)); err != nil {
			cleanup(dst, toDir, tmp)
			return err
		}
		return nil
	}
	if !errors.Is(recvErr, ErrExists) {
		cleanup(dst, toDir, tmp)
	}
	switch {
	case errors.Is(recvErr, ErrExists), errors.Is(recvErr, ErrNotConnected):
		return recvErr
	case sendErr != nil:
		return sendErr
	}
	return recvErr
}

// cleanup removes the hidden folder of a copy that didn't finish. It runs
// even after a cancel, with a short time limit of its own.
func cleanup(dst remote, toDir, tmp string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = dst.run(ctx, "cd -- "+quote(toDir)+" || exit 2\nexec rm -rf -- "+quote(tmp), nil, nil)
}

// copyTemp names the hidden folder a copy unpacks into.
func copyTemp() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return ".tuxshell-copy-" + hex.EncodeToString(b), nil
}

// sendScript writes a tar of dir/name to stdout.
func sendScript(dir, name string) string {
	n := quote(name)
	return "cd -- " + quote(dir) + ` || exit 2
if ! [ -e ` + n + ` ] && ! [ -L ` + n + ` ]; then echo "not found" >&2; exit 3; fi
exec tar -cf - -- ` + n
}

// existsCheck refuses when dir/name exists (exit 17, "exists").
func existsCheck(n string) string {
	return `if [ -e ` + n + ` ] || [ -L ` + n + ` ]; then echo exists >&2; exit 17; fi
`
}

// receiveScript unpacks the tar on stdin into dir/tmp, refusing when dir/name
// already exists (unless it's to be replaced).
func receiveScript(dir, name, tmp string, replace bool) string {
	n := quote(name)
	check := existsCheck(n)
	if replace {
		check = ""
	}
	return "cd -- " + quote(dir) + " || exit 2\n" + check + `mkdir -m 700 -- ` + quote(tmp) + ` || exit 1
exec tar -xf - --no-same-owner -C ` + quote(tmp)
}

// commitScript moves the unpacked item into place. The tar came from the
// other server, so it must hold exactly that one item; anything else (other
// names a hostile server slipped in) is refused. Set-user/group-ID bits are
// dropped, as a copy shouldn't hand out privileges. With replace, an existing
// item is first moved aside (tmp + "-old"), put back if the move fails, and
// deleted only after the new one is in place.
func commitScript(dir, name, tmp string, replace bool) string {
	n, t, old := quote(name), quote(tmp), quote(tmp+"-old")
	place := existsCheck(n) + `mv -- ` + t + `/` + n + ` ` + n + ` || exit 1
`
	if replace {
		place = `had=
if [ -e ` + n + ` ] || [ -L ` + n + ` ]; then mv -- ` + n + ` ` + old + ` || exit 1; had=1; fi
if ! mv -- ` + t + `/` + n + ` ` + n + `; then
  [ -z "$had" ] || mv -- ` + old + ` ` + n + `
  exit 1
fi
[ -z "$had" ] || rm -rf -- ` + old + `
`
	}
	return "cd -- " + quote(dir) + ` || exit 2
c=0
for f in ` + t + `/* ` + t + `/.[!.]* ` + t + `/..?*; do
  if [ -e "$f" ] || [ -L "$f" ]; then c=$((c+1)); fi
done
if [ "$c" != 1 ] || { ! [ -e ` + t + `/` + n + ` ] && ! [ -L ` + t + `/` + n + ` ]; }; then
  echo "the copy didn't arrive as expected" >&2; exit 4
fi
[ -L ` + t + `/` + n + ` ] || chmod -R ug-s -- ` + t + `/` + n + ` 2>/dev/null
` + place + `rmdir -- ` + t
}

// countingReader counts the bytes read through it and reports them.
type countingReader struct {
	r        io.Reader
	n        atomic.Int64
	progress func(int64, bool)
}

func (c *countingReader) Read(p []byte) (int, error) {
	k, err := c.r.Read(p)
	c.progress(c.n.Add(int64(k)), false)
	return k, err
}
