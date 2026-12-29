package sshcmd

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// Where ssh can't share a connection (Windows), the file panel would have to log in for every folder it opens. Shells
// keeps a login of its own per host open instead: one ssh that runs shellLoop on the server, which runs one script
// after another. Only one script at a time uses it; a second one meanwhile (browsing during a long upload) gets
// another login.

// EnvShared marks a terminal's ssh with the connection key its host's Shells logins have, so they close with the
// host's last tab.
const EnvShared = "TUXSHELL_CONNECTION"

const (
	// shellIdle closes a login nobody used for this long.
	shellIdle = 10 * time.Minute
	// maxIdleShells is how many unused logins a host keeps.
	maxIdleShells = 2
	// chunkSize is how much of a script's input is sent at once.
	chunkSize = 64 << 10
	// maxStderr caps how much of a script's error text is kept in memory.
	maxStderr = 64 << 10
)

// ShellAuth answers the logins' password prompts without asking anyone (internal/login).
type ShellAuth interface {
	Target(hostID int64) string
	BeginQuiet(hostID int64, target string) (env []string, started func(pid int), end func())
}

// Quiet lets auth answer the password prompt of cmd, a batch-mode ssh to a saved host that isn't started yet; without
// auth (nil) or a password for it, cmd asks nothing. target is auth.Target's answer from before cmd was built. Call
// started with cmd's PID, and end when cmd ended or couldn't start.
func Quiet(cmd *exec.Cmd, auth ShellAuth, hostID int64, target string) (started func(pid int), end func()) {
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	started, end = func(int) {}, func() {}
	var answers []string
	if auth != nil {
		answers, started, end = auth.BeginQuiet(hostID, target)
	}
	if answers == nil {
		answers = []string{"SSH_ASKPASS_REQUIRE=never"}
	} else {
		// ssh takes the first value of an option.
		cmd.Args = slices.Insert(cmd.Args, 1, "-o", "BatchMode=no", "-o", "NumberOfPasswordPrompts=1")
	}
	cmd.Env = append(slices.Clip(env), answers...)
	return started, end
}

// Shells holds the open logins. Its zero value works, without saved passwords.
type Shells struct {
	Auth ShellAuth

	mu   sync.Mutex
	open map[*remoteShell]string // to its key
	idle map[string][]*remoteShell
}

// ExitError is a script's exit code, or 255 when ssh itself failed, as exec.ExitError has it for ssh.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return "exit status " + strconv.Itoa(e.Code) }

// ExitCode is Code; exec.ExitError has the same method.
func (e *ExitError) ExitCode() int { return e.Code }

// Run runs script on the host like Command, over a login that stays open where the system's ssh can't share one.
func (r Remote) Run(ctx context.Context, script string, stdin io.Reader, stdout, stderr io.Writer) error {
	if r.shells == nil {
		cmd := r.Command(ctx, script)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		return cmd.Run()
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	sh, err := r.shells.get(ctx, r, stderr)
	if err != nil {
		return err
	}
	clean, err := sh.run(ctx, script, stdin, stdout, stderr)
	if clean {
		r.shells.put(sh)
	} else {
		r.shells.drop(sh)
	}
	return err
}

// connectionKey tells connections apart by where and how they log in.
func connectionKey(args []string) string {
	sum := sha256.Sum256([]byte(strings.Join(args, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// Close ends every login with this key (SharedPath of a terminal's command).
func (s *Shells) Close(key string) {
	s.mu.Lock()
	var gone []*remoteShell
	for sh, k := range s.open {
		if k == key {
			gone = append(gone, sh)
		}
	}
	s.mu.Unlock()
	for _, sh := range gone {
		s.drop(sh)
	}
}

func (s *Shells) get(ctx context.Context, r Remote, stderr io.Writer) (*remoteShell, error) {
	s.mu.Lock()
	for list := s.idle[r.key]; len(list) > 0; list = s.idle[r.key] {
		sh := list[len(list)-1]
		s.idle[r.key] = list[:len(list)-1]
		sh.timer.Stop()
		select {
		case <-sh.ended: // the server closed it meanwhile
			delete(s.open, sh)
			continue
		default:
		}
		s.mu.Unlock()
		return sh, nil
	}
	s.mu.Unlock()

	sh, err := s.start(ctx, r, stderr)
	if err != nil {
		return nil, err
	}
	return sh, nil
}

func (s *Shells) put(sh *remoteShell) {
	s.mu.Lock()
	key, open := s.open[sh]
	if open && len(s.idle[key]) < maxIdleShells {
		if s.idle == nil {
			s.idle = map[string][]*remoteShell{}
		}
		s.idle[key] = append(s.idle[key], sh)
		sh.timer = time.AfterFunc(shellIdle, func() { s.expire(sh) })
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.drop(sh)
}

// expire drops sh if it is still unused.
func (s *Shells) expire(sh *remoteShell) {
	s.mu.Lock()
	unused := slices.Contains(s.idle[s.open[sh]], sh)
	s.mu.Unlock()
	if unused {
		s.drop(sh)
	}
}

func (s *Shells) drop(sh *remoteShell) {
	s.mu.Lock()
	key := s.open[sh]
	delete(s.open, sh)
	s.idle[key] = slices.DeleteFunc(s.idle[key], func(x *remoteShell) bool { return x == sh })
	if len(s.idle[key]) == 0 {
		delete(s.idle, key)
	}
	s.mu.Unlock()
	sh.close()
}

// shellLoop runs on the server. Each request is a line "token stdin length" and the script. With stdin, the input
// follows in chunks, each after a line with its length, ended by 0; what the script doesn't read is thrown away, so the
// next request starts in the right place. The token on a line of its own, with the exit code on stdout, ends a
// script's output. (sh runs this from -c: reading it from stdin, some shells would swallow the requests after it.)
const shellLoop = `printf "\n%s\n" "$0"; printf "\n%s\n" "$0" >&2; ` +
	`while read -r t i n; do s=$(head -c "$n"); ` +
	`if [ "$i" = 1 ]; then ` +
	`( trap "" PIPE; while read -r c && [ "$c" -gt 0 ]; do head -c "$c" | { cat; cat >/dev/null; } 2>/dev/null; done ) | ` +
	`{ sh -c "$s"; printf "\n%s %d\n" "$t" "$?"; }; ` +
	`else sh -c "$s" </dev/null; printf "\n%s %d\n" "$t" "$?"; fi; ` +
	`printf "\n%s\n" "$t" >&2; done`

// remoteShell is one login.
type remoteShell struct {
	cmd      *exec.Cmd
	in       io.WriteCloser
	out, err *stream
	ended    chan struct{} // closed when ssh ended
	end      func()        // forgets its saved password session
	timer    *time.Timer
	once     sync.Once
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "tuxshell-" + hex.EncodeToString(b)
}

func (s *Shells) start(ctx context.Context, r Remote, stderr io.Writer) (*remoteShell, error) {
	token := newToken()
	args := append(slices.Clone(r.args), "exec sh -c "+quote(shellLoop)+" "+token)
	cmd := platform.Detach(exec.Command(r.ssh, args...))
	cmd.Env = r.env
	auth := s.Auth
	if r.hostID == 0 {
		auth = nil
	}
	started, end := Quiet(cmd, auth, r.hostID, r.target)

	sh := &remoteShell{cmd: cmd, end: end, ended: make(chan struct{})}
	var err error
	if sh.in, err = cmd.StdinPipe(); err != nil {
		end()
		return nil, err
	}
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	cmd.Stdout, cmd.Stderr = outW, errW
	sh.out, sh.err = &stream{r: outR}, &stream{r: errR}
	if err := cmd.Start(); err != nil {
		end()
		return nil, err
	}
	started(cmd.Process.Pid)
	go func() {
		_ = cmd.Wait()
		_ = outW.Close()
		_ = errW.Close()
		close(sh.ended)
	}()
	s.mu.Lock()
	if s.open == nil {
		s.open, s.idle = map[*remoteShell]string{}, map[string][]*remoteShell{}
	}
	s.open[sh] = r.key
	s.mu.Unlock()

	stop := context.AfterFunc(ctx, sh.close)
	defer stop()
	// What the server prints while logging in ends at the token.
	var text capped
	errDone := make(chan error, 1)
	go func() { errDone <- sh.err.until("\n"+token+"\n", &text) }()
	outErr := sh.out.until("\n"+token+"\n", io.Discard)
	if outErr != nil {
		sh.close()
	}
	if err := <-errDone; err != nil || outErr != nil {
		s.drop(sh)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_, _ = stderr.Write(text.Bytes())
		return nil, &ExitError{Code: 255}
	}
	return sh, nil
}

func (sh *remoteShell) close() {
	sh.once.Do(func() {
		sh.end()
		_ = sh.cmd.Process.Kill()
		_ = sh.in.Close()
		// Unblock a reader that no longer reads, so cmd.Wait can return.
		_ = sh.out.r.Close()
		_ = sh.err.r.Close()
	})
}

// run runs one script. clean reports whether the login can be used again.
func (sh *remoteShell) run(ctx context.Context, script string, stdin io.Reader, stdout, stderr io.Writer) (clean bool, err error) {
	token := newToken()
	stop := context.AfterFunc(ctx, sh.close)
	defer func() {
		if !stop() && ctx.Err() != nil {
			clean, err = false, ctx.Err()
		}
	}()

	withInput := 0
	if stdin != nil {
		withInput = 1
	}
	if _, err := fmt.Fprintf(sh.in, "%s %d %d\n%s", token, withInput, len(script), script); err != nil {
		return false, &ExitError{Code: 255}
	}
	done := make(chan struct{}) // closed when the script ended
	sent := make(chan error, 1)
	if stdin == nil {
		sent <- nil
	} else {
		go func() { sent <- sh.send(stdin, done) }()
	}

	var text capped
	errDone := make(chan error, 1)
	go func() { errDone <- sh.err.until("\n"+token+"\n", &text) }()
	code := 0
	outErr := sh.out.until("\n"+token+" ", stdout)
	if outErr == nil {
		var num bytes.Buffer
		if outErr = sh.out.until("\n", &num); outErr == nil {
			code, outErr = strconv.Atoi(num.String())
		}
	}
	close(done)
	if outErr != nil {
		sh.close()
	}
	// The script ended, but its input may still wait for a source that sends nothing; that login is lost then.
	var sendErr error
	select {
	case sendErr = <-sent:
	case <-sh.ended:
	case <-time.After(2 * time.Second):
		sh.close()
	}
	stderrErr := <-errDone
	_, _ = stderr.Write(text.Bytes())
	var w *writeError
	switch {
	case errors.As(outErr, &w):
		return false, w.err
	case outErr != nil:
		return false, &ExitError{Code: 255}
	case code != 0:
		return stderrErr == nil && sendErr == nil, &ExitError{Code: code}
	case sendErr != nil:
		return false, sendErr
	}
	return stderrErr == nil, nil
}

// send passes stdin on in chunks until it ends or the script did. An error reading stdin is returned, as exec does.
func (sh *remoteShell) send(stdin io.Reader, done <-chan struct{}) error {
	buf := make([]byte, chunkSize)
	for {
		n, rerr := stdin.Read(buf)
		select {
		case <-done:
			n, rerr = 0, io.EOF
		default:
		}
		if n > 0 {
			if _, err := sh.in.Write(append([]byte(strconv.Itoa(n)+"\n"), buf[:n]...)); err != nil {
				return err
			}
		}
		if rerr != nil {
			if _, err := io.WriteString(sh.in, "0\n"); err != nil {
				return err
			}
			if rerr == io.EOF {
				return nil
			}
			return rerr
		}
	}
}

// capped keeps the first maxStderr bytes.
type capped struct{ bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	_, _ = c.Buffer.Write(p[:min(len(p), max(0, maxStderr-c.Len()))])
	return len(p), nil
}

// writeError is a failure of the local side, such as a full disk.
type writeError struct{ err error }

func (e *writeError) Error() string { return e.err.Error() }

// stream reads output up to a delimiter and keeps what follows it.
type stream struct {
	r    *io.PipeReader
	held []byte
}

// until copies to w what comes before delim, and drops delim.
func (s *stream) until(delim string, w io.Writer) error {
	d := []byte(delim)
	buf := make([]byte, 32<<10)
	for {
		if i := bytes.Index(s.held, d); i >= 0 {
			_, err := w.Write(s.held[:i])
			s.held = append([]byte(nil), s.held[i+len(d):]...)
			if err != nil {
				return &writeError{err}
			}
			return nil
		}
		// All but a tail that may be the start of delim.
		if n := len(s.held) - len(d) + 1; n > 0 {
			if _, err := w.Write(s.held[:n]); err != nil {
				return &writeError{err}
			}
			s.held = append(s.held[:0], s.held[n:]...)
		}
		n, err := s.r.Read(buf)
		s.held = append(s.held, buf[:n]...)
		if n == 0 && err != nil {
			if _, werr := w.Write(s.held); werr != nil {
				return &writeError{werr}
			}
			s.held = nil
			return io.ErrUnexpectedEOF
		}
	}
}
