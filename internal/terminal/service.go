// Package terminal runs processes in pseudo-terminals and streams their I/O
// to the frontend through Wails events.
package terminal

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/console"
	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/recordings"
	"github.com/vgrigolaia/tuxshell/internal/sshcmd"
)

// Event names emitted to the frontend.
const (
	EventData = "terminal:data"
	EventExit = "terminal:exit"
	// EventRecording reports a recording that started or stopped (a RecordingEvent).
	EventRecording = "terminal:recording"
)

// RecordingEvent says whether a session is being recorded. Error is set when
// a recording stopped by itself (e.g. it grew too large).
type RecordingEvent struct {
	ID        string `json:"id"`
	Recording bool   `json:"recording"`
	Name      string `json:"name"`
	Error     string `json:"error"`
}

// DataEvent carries a chunk of PTY output. Data is base64 so that UTF-8
// sequences split across reads survive the JSON hop intact.
type DataEvent struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

// ExitEvent is emitted once when a session's process ends.
type ExitEvent struct {
	ID   string `json:"id"`
	Code int    `json:"code"`
}

// Emitter sends an event to the frontend.
type Emitter func(name string, data any)

// Resolver builds the ssh command for a saved host or an ad-hoc target.
// Commands are only ever built in Go; the frontend can't choose what runs.
type Resolver interface {
	HostCommand(id int64) (*exec.Cmd, error)
	HostCommandAs(id int64, user string) (*exec.Cmd, error)
	TargetCommand(target string) (*exec.Cmd, error)
}

// Auth lets ssh's password prompts be answered for saved hosts (see
// internal/login). Begin returns extra environment for ssh (nil to leave
// prompts in the terminal), a function for ssh's PID and one for the end.
// target is what Target said before the ssh command was built.
type Auth interface {
	Target(hostID int64) string
	Begin(sessionID string, hostID int64, target string) (env []string, started func(pid int), end func())
}

// History records sessions (see hosts.Recorder). Begin returns the function
// to call with the exit code, or nil when nothing is recorded.
type History interface {
	Begin(hostID int64, user, target string) func(code int)
}

// SetHistory records s's ssh sessions in h. A function, so it isn't bound.
func SetHistory(s *Service, h History) { s.history = h }

// SetRelease makes s call release when the last session of a shared connection
// ends, so it can be closed. path returns the connection's socket for an ssh
// command, or "": hosts with the same address share one. At shutdown release is
// called for every connection and waited for (briefly). A function, so it isn't
// bound.
func SetRelease(s *Service, path func(cmd *exec.Cmd) string, release func(path string)) {
	s.sharedPath, s.release = path, release
}

// visit says what a session connects to, for the history.
type visit struct {
	hostID int64
	user   string
	target string
}

// remote reports whether the session is an ssh connection (not a local shell).
func (v visit) remote() bool { return v.hostID != 0 || v.target != "" }

// SetSerial makes StartHost open serial consoles through open, which returns nil for a host that isn't one. A function,
// so it isn't bound.
func SetSerial(s *Service, open func(hostID int64) (console.Console, error)) { s.serial = open }

type session struct {
	con console.Console
	// hungUp is set once the session was asked to close.
	hungUp bool
	end    func()
	// visited records the session's end in the history (nil if not recorded).
	visited func(code int)
	// conn is the socket of its shared connection, or "".
	conn string
	// v is what the session connects to (empty for a local shell).
	v          visit
	cols, rows int
	// rec is the running recording, or nil.
	rec     *recordings.Writer
	recName string
	echo    echoTimer
	out     *batcher
}

// Service manages PTY sessions. Its exported methods are bound to the frontend.
type Service struct {
	emit     Emitter
	resolver Resolver
	// shell returns the configured local shell ("" means $SHELL).
	shell    func() string
	nextID   atomic.Uint64
	mu       sync.Mutex
	sessions map[string]*session
	auth     Auth
	history  History
	// sharedPath and release: see SetRelease.
	sharedPath func(cmd *exec.Cmd) string
	release    func(path string)
	// conns counts the sessions of each shared connection, by its socket.
	conns map[string]int
	// releasing holds connections being closed; a new session to one waits.
	releasing map[string]chan struct{}
	// quitting is set at shutdown, which releases connections itself.
	quitting bool
	recDir   string
	// serial: see SetSerial.
	serial func(hostID int64) (console.Console, error)
}

// SetRecordings saves s's recordings in dir. A function, so it isn't bound.
func SetRecordings(s *Service, dir string) { s.recDir = dir }

// StartRecording records a session's output (never its input) to a new file
// and returns the file's name. title names the file and the recording.
func (s *Service) StartRecording(id, title string) (string, error) {
	if err := applock.Guard(); err != nil {
		return "", err
	}
	if s.recDir == "" {
		return "", errors.New("recordings aren't available")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return "", fmt.Errorf("no terminal session %q", id)
	}
	if sess.rec != nil {
		return sess.recName, nil
	}
	w, name, err := recordings.Create(s.recDir, title, sess.cols, sess.rows)
	if err != nil {
		return "", err
	}
	sess.rec, sess.recName = w, name
	s.emit(EventRecording, RecordingEvent{ID: id, Recording: true, Name: name})
	return name, nil
}

// StopRecording ends a session's recording.
func (s *Service) StopRecording(id string) error {
	s.mu.Lock()
	sess, ok := s.sessions[id]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	return s.stopRecording(id, sess, nil)
}

func (s *Service) stopRecording(id string, sess *session, cause error) error {
	s.mu.Lock()
	w, name := sess.rec, sess.recName
	sess.rec = nil
	s.mu.Unlock()
	if w == nil {
		return nil
	}
	err := w.Close()
	ev := RecordingEvent{ID: id, Name: name}
	if cause != nil {
		ev.Error = cause.Error()
	}
	s.emit(EventRecording, ev)
	return err
}

// SetAuth answers s's saved hosts' password prompts through a. It's a
// function rather than a method so it isn't bound to the frontend.
func SetAuth(s *Service, a Auth) { s.auth = a }

// NewService returns a Service that reports output and exits through emit,
// builds ssh commands with resolver and runs shell() in local tabs (nil or
// "" means $SHELL).
func NewService(emit Emitter, resolver Resolver, shell func() string) *Service {
	return &Service{emit: emit, resolver: resolver, shell: shell, sessions: map[string]*session{}}
}

// StartShell starts the user's login shell and returns the session ID.
func (s *Service) StartShell(cols, rows int) (string, error) {
	if err := applock.Guard(); err != nil {
		return "", err
	}
	shell := ""
	if s.shell != nil {
		shell = s.shell()
	}
	home, _ := os.UserHomeDir()
	// In a Flatpak the shell runs on the host, so it gets the terminal type there.
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor"}
	if shell == "" && platform.Flatpak {
		// The sandbox's $SHELL is /bin/sh; the user's is the host's.
		cmd := platform.HostCommand(context.Background(), env, home, "/bin/sh", "-c", `exec "${SHELL:-/bin/sh}" -l`)
		return s.start(cmd, cols, rows, visit{}, "")
	}
	name, args := platform.Shell(shell)
	cmd := platform.HostCommand(context.Background(), env, home, name, args...)
	return s.start(cmd, cols, rows, visit{}, "")
}

// StartHost connects to a saved host and returns the session ID.
func (s *Service) StartHost(hostID int64, cols, rows int) (string, error) {
	if err := applock.Guard(); err != nil {
		return "", err
	}
	if s.serial != nil {
		if con, err := s.serial(hostID); err != nil {
			return "", err
		} else if con != nil {
			id := strconv.FormatUint(s.nextID.Add(1), 10)
			s.stream(id, con, &session{end: func() {}, v: visit{hostID: hostID}, cols: cols, rows: rows}, "")
			return id, nil
		}
	}
	target := s.loginTarget(hostID)
	cmd, err := s.resolver.HostCommand(hostID)
	if err != nil {
		return "", err
	}
	return s.start(cmd, cols, rows, visit{hostID: hostID}, target)
}

// StartHostAs connects to a saved host as user, overriding its saved user.
func (s *Service) StartHostAs(hostID int64, user string, cols, rows int) (string, error) {
	if err := applock.Guard(); err != nil {
		return "", err
	}
	target := s.loginTarget(hostID)
	cmd, err := s.resolver.HostCommandAs(hostID, user)
	if err != nil {
		return "", err
	}
	return s.start(cmd, cols, rows, visit{hostID: hostID, user: user}, target)
}

// StartTarget connects to an ad-hoc "[user@]host[:port]" and returns the session ID.
func (s *Service) StartTarget(target string, cols, rows int) (string, error) {
	if err := applock.Guard(); err != nil {
		return "", err
	}
	cmd, err := s.resolver.TargetCommand(target)
	if err != nil {
		return "", err
	}
	return s.start(cmd, cols, rows, visit{target: target}, "")
}

// loginTarget is asked before the ssh command is built (see Auth).
func (s *Service) loginTarget(hostID int64) string {
	if s.auth == nil {
		return ""
	}
	return s.auth.Target(hostID)
}

// start runs cmd in a new PTY of the given size and begins streaming its
// output. v says what it connects to (empty for a local shell); loginTarget is
// from the function of that name.
func (s *Service) start(cmd *exec.Cmd, cols, rows int, v visit, loginTarget string) (string, error) {
	hostID := v.hostID
	id := strconv.FormatUint(s.nextID.Add(1), 10)
	base := cmd.Env // set by the resolver, e.g. for the 1Password SSH agent
	if base == nil {
		base = os.Environ()
	}
	cmd.Env = append(base, "TERM=xterm-256color", "COLORTERM=truecolor")
	conn := ""
	if s.sharedPath != nil && v.remote() {
		conn = s.sharedPath(cmd)
	}
	s.useConn(conn)
	started, end := func(int) {}, func() {}
	if s.auth != nil && hostID != 0 {
		var env []string
		env, started, end = s.auth.Begin(id, hostID, loginTarget)
		cmd.Env = append(cmd.Env, env...)
	}
	con, err := console.Start(cmd, cols, rows)
	if err != nil {
		end()
		s.leaveConn(conn)
		if log := sshcmd.JumpLog(cmd); log != "" {
			_ = os.Remove(log)
		}
		return "", fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	started(con.PID())
	s.stream(id, con, &session{end: end, conn: conn, v: v, cols: cols, rows: rows}, sshcmd.JumpLog(cmd))
	return id, nil
}

// stream registers a started session, records its visit and begins sending its output. jumpLog is where its jump
// host's ssh writes errors, or "".
func (s *Service) stream(id string, con console.Console, sess *session, jumpLog string) {
	sess.con, sess.out = con, newBatcher()
	if s.history != nil && sess.v.remote() {
		sess.visited = s.history.Begin(sess.v.hostID, sess.v.user, sess.v.target)
	}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	go s.pump(id, jumpLog, con, &sess.echo, sess.out)
}

// pump forwards PTY output until the process exits, then reports the exit code.
func (s *Service) pump(id, jumpLog string, con console.Console, echo *echoTimer, out *batcher) {
	sent := make(chan struct{})
	go func() {
		out.run(func(data []byte) {
			s.emit(EventData, DataEvent{ID: id, Data: base64.StdEncoding.EncodeToString(data)})
		})
		close(sent)
	}()

	buf := make([]byte, 32*1024)
	for {
		n, err := con.Read(buf)
		if n > 0 {
			echo.output(time.Now())
			out.write(buf[:n])
			s.record(id, buf[:n])
		}
		if err != nil {
			// Linux returns EIO once the child side closes; either way we're done.
			break
		}
	}
	code := con.Wait()
	if jumpLog != "" {
		// 255 is ssh's own failure; other codes are the remote shell's.
		if code == 255 {
			if msg := jumpErrors(jumpLog); len(msg) > 0 {
				out.write(msg)
				s.record(id, msg)
			}
		}
		_ = os.Remove(jumpLog)
	}
	// All output reaches the frontend before the exit event.
	out.close()
	<-sent

	s.mu.Lock()
	sess := s.sessions[id]
	if sess != nil && sess.end != nil {
		sess.end()
	}
	delete(s.sessions, id)
	s.mu.Unlock()
	if sess != nil {
		s.leaveConn(sess.conn)
	}
	if sess != nil && sess.visited != nil {
		sess.visited(code)
	}
	if sess != nil {
		_ = s.stopRecording(id, sess, nil)
	}
	_ = con.Close()
	s.emit(EventExit, ExitEvent{ID: id, Code: code})
}

// record adds output to the session's recording, if it has one.
func (s *Service) record(id string, data []byte) {
	s.mu.Lock()
	sess := s.sessions[id]
	var w *recordings.Writer
	if sess != nil {
		w = sess.rec
	}
	s.mu.Unlock()
	if w == nil {
		return
	}
	if err := w.Output(data); err != nil {
		_ = s.stopRecording(id, sess, err)
	}
}

// Write sends keyboard input to a session.
func (s *Service) Write(id, data string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	sess, err := s.get(id)
	if err != nil {
		return err
	}
	sess.echo.key(time.Now())
	_, err = io.WriteString(sess.con, data)
	return err
}

// SendBreak sends a break signal on a serial console: network devices use it to stop their start-up, e.g. to recover a
// password.
func (s *Service) SendBreak(id string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	sess, err := s.get(id)
	if err != nil {
		return err
	}
	con, ok := sess.con.(interface{ Break() error })
	if !ok {
		return errors.New("only serial consoles have a break signal")
	}
	return con.Break()
}

// Echo reports how fast a session's typed keys come back as output.
func (s *Service) Echo(id string) (Echo, error) {
	sess, err := s.get(id)
	if err != nil {
		return Echo{}, err
	}
	return sess.echo.get(), nil
}

// SetVisible says whether a session's pane is on screen. A hidden session's
// output is sent less often (see hiddenInterval).
func (s *Service) SetVisible(id string, visible bool) error {
	sess, err := s.get(id)
	if err != nil {
		return err
	}
	sess.out.setHidden(!visible)
	return nil
}

// Resize updates a session's terminal size.
func (s *Service) Resize(id string, cols, rows int) error {
	sess, err := s.get(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	sess.cols, sess.rows = cols, rows
	w := sess.rec
	s.mu.Unlock()
	if w != nil {
		_ = w.Resize(cols, rows)
	}
	return sess.con.Resize(cols, rows)
}

// Close hangs up a session. The exit event follows once the process is gone.
func (s *Service) Close(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return fmt.Errorf("no terminal session %q", id)
	}
	return s.hangUp(sess)
}

// DisplayServer names the desktop session type ("Wayland", "X11" or "macOS"), for the status bar.
func (s *Service) DisplayServer() string { return platform.DisplayServer() }

// LiveCount is how many sessions are running and haven't been asked to close.
func (s *Service) LiveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, sess := range s.sessions {
		if !sess.hungUp {
			n++
		}
	}
	return n
}

// CloseAll hangs up every session, e.g. before the window closes.
func (s *Service) CloseAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		_ = s.hangUp(sess)
	}
}

// hangUp signals a session; callers hold s.mu.
func (s *Service) hangUp(sess *session) error {
	sess.hungUp = true
	return sess.con.HangUp()
}

// ServiceShutdown hangs up every session when the app quits and closes their
// shared connections, waiting up to releaseWait for that.
func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	s.quitting = true
	conns := make([]string, 0, len(s.conns))
	for path := range s.conns {
		conns = append(conns, path)
	}
	for _, sess := range s.sessions {
		_ = s.hangUp(sess)
	}
	s.mu.Unlock()
	if s.release == nil || len(conns) == 0 {
		return nil
	}
	var wg sync.WaitGroup
	for _, path := range conns {
		wg.Go(func() { s.release(path) })
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(releaseWait):
	}
	return nil
}

// releaseWait bounds how long quitting waits for shared connections to close.
const releaseWait = 3 * time.Second

// useConn counts a session that is about to start on a shared connection. If
// that connection is just being closed (Reconnect), it waits for the end first,
// or the new ssh could join it right before it goes away.
func (s *Service) useConn(path string) {
	if path == "" {
		return
	}
	s.mu.Lock()
	if s.conns == nil {
		s.conns, s.releasing = map[string]int{}, map[string]chan struct{}{}
	}
	s.conns[path]++
	closing := s.releasing[path]
	s.mu.Unlock()
	if closing != nil {
		select {
		case <-closing:
		case <-time.After(releaseWait):
		}
	}
}

// leaveConn ends a session's use of a shared connection. The last one closes it.
func (s *Service) leaveConn(path string) {
	if path == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[path]--; s.conns[path] > 0 {
		return
	}
	delete(s.conns, path)
	if s.quitting || s.releasing[path] != nil {
		return
	}
	released := make(chan struct{})
	s.releasing[path] = released
	go func() {
		s.release(path)
		s.mu.Lock()
		delete(s.releasing, path)
		s.mu.Unlock()
		close(released)
	}()
}

func (s *Service) get(id string) (*session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil, fmt.Errorf("no terminal session %q", id)
	}
	return sess, nil
}

// jumpErrors returns what a session's jump host ssh wrote to its error file,
// ready for the terminal (ssh hides it behind "Connection closed by UNKNOWN
// port 65535"). nil when there is nothing to show.
func jumpErrors(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// The last lines are the ones that explain the failure.
	const max = 8 << 10
	if info, err := f.Stat(); err == nil && info.Size() > max {
		_, _ = f.Seek(-max, io.SeekEnd)
	}
	b, _ := io.ReadAll(io.LimitReader(f, max))
	text := strings.TrimSpace(strings.ToValidUTF8(string(b), "?"))
	if text == "" {
		return nil
	}
	var sb strings.Builder
	sb.WriteString("\r\n\x1b[2mJump host:\x1b[0m\r\n")
	for line := range strings.Lines(text) {
		sb.WriteString(strings.TrimRight(line, "\r\n"))
		sb.WriteString("\r\n")
	}
	return []byte(sb.String())
}
