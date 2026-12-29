package terminal

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// recorder collects emitted events and signals when a session exits.
type recorder struct {
	mu     sync.Mutex
	output strings.Builder
	exits  chan ExitEvent
}

func newRecorder() *recorder {
	return &recorder{exits: make(chan ExitEvent, 1)}
}

func (r *recorder) emit(name string, data any) {
	switch ev := data.(type) {
	case DataEvent:
		b, _ := base64.StdEncoding.DecodeString(ev.Data)
		r.mu.Lock()
		r.output.Write(b)
		r.mu.Unlock()
	case ExitEvent:
		r.exits <- ev
	}
}

func (r *recorder) waitExit(t *testing.T) ExitEvent {
	t.Helper()
	select {
	case ev := <-r.exits:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for exit event")
		return ExitEvent{}
	}
}

func TestStartStreamsOutputAndExitCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell and process table")
	}
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)

	id, err := svc.start(exec.Command("sh", "-c", "printf 'héllo'; exit 3"), 80, 24, visit{}, "")
	if err != nil {
		t.Fatal(err)
	}

	ev := rec.waitExit(t)
	if ev.ID != id || ev.Code != 3 {
		t.Fatalf("exit event = %+v, want id %s code 3", ev, id)
	}
	if got := rec.output.String(); got != "héllo" {
		t.Fatalf("output = %q, want %q", got, "héllo")
	}
	if _, err := svc.get(id); err == nil {
		t.Fatal("session still registered after exit")
	}
}

func TestWriteResizeAndClose(t *testing.T) {
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)

	// `read` blocks until we write a line; stty reports the PTY size.
	id, err := svc.start(exec.Command("sh", "-c", "read line; stty size; echo \"got:$line\"; sleep 30"), 80, 24, visit{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Resize(id, 100, 40); err != nil {
		t.Fatal(err)
	}
	if err := svc.Write(id, "ping\n"); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		rec.mu.Lock()
		out := rec.output.String()
		rec.mu.Unlock()
		if strings.Contains(out, "got:ping") {
			if !strings.Contains(out, "40 100") {
				t.Fatalf("output %q missing resized size", out)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out; output so far %q", out)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := svc.Close(id); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
}

func TestUnknownSession(t *testing.T) {
	svc := NewService(func(string, any) {}, nil, nil)
	if err := svc.Write("nope", "x"); err == nil {
		t.Fatal("expected error for unknown session")
	}
}

func TestConfiguredShellAndLiveCount(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell and process table")
	}
	rec := newRecorder()
	svc := NewService(rec.emit, nil, func() string { return "/bin/sh" })
	t.Setenv("SHELL", "/nonexistent")
	id, err := svc.StartShell(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if n := svc.LiveCount(); n != 1 {
		t.Fatalf("LiveCount = %d, want 1", n)
	}
	svc.CloseAll()
	if n := svc.LiveCount(); n != 0 {
		t.Fatalf("LiveCount after CloseAll = %d, want 0", n)
	}
	if ev := rec.waitExit(t); ev.ID != id {
		t.Fatalf("exit event = %+v, want id %s", ev, id)
	}
}

type fakeAuth struct {
	host  int64
	pid   int
	ended bool
}

func (a *fakeAuth) Begin(_ string, hostID int64, _ string) ([]string, func(int), func()) {
	a.host = hostID
	return []string{"TUXSHELL_TEST_AUTH=on"}, func(pid int) { a.pid = pid }, func() { a.ended = true }
}

// Sessions for saved hosts get the auth environment; the hooks see ssh's PID
// and the end of the session.
func TestAuthHooks(t *testing.T) {
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)
	auth := &fakeAuth{}
	SetAuth(svc, auth)
	cmd := exec.Command("sh", "-c", "printf \"$TUXSHELL_TEST_AUTH\"")
	if _, err := svc.start(cmd, 80, 24, visit{hostID: 7}, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	if got := rec.output.String(); !strings.Contains(got, "on") || runtime.GOOS != "windows" && got != "on" {
		t.Errorf("env not passed: %q", got)
	}
	if runtime.GOOS == "windows" { // cmd.Process is never set there
		cmd.Process = &os.Process{Pid: auth.pid}
	}
	if auth.host != 7 || auth.pid == 0 || auth.pid != cmd.Process.Pid || !auth.ended {
		t.Errorf("hooks = %+v, want host 7, pid %d, ended", auth, cmd.Process.Pid)
	}
}

type fakeHistory struct {
	begun []visit
	codes chan int
}

func (f *fakeHistory) Begin(hostID int64, user, target string) func(code int) {
	f.begun = append(f.begun, visit{hostID, user, target})
	return func(code int) { f.codes <- code }
}

func TestHistoryRecordsSessions(t *testing.T) {
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)
	h := &fakeHistory{codes: make(chan int, 2)}
	SetHistory(svc, h)

	// Local shells aren't recorded; ssh sessions are, with their exit code.
	if _, err := svc.start(exec.Command("sh", "-c", "exit 0"), 80, 24, visit{}, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	if _, err := svc.start(exec.Command("sh", "-c", "exit 255"), 80, 24, visit{hostID: 4, user: "root"}, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	select {
	case code := <-h.codes:
		if code != 255 {
			t.Errorf("code = %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("end not recorded")
	}
	if len(h.begun) != 1 || h.begun[0] != (visit{4, "root", ""}) {
		t.Errorf("begun = %+v", h.begun)
	}
}

func TestRecording(t *testing.T) {
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)
	dir := t.TempDir()
	SetRecordings(svc, dir)
	id, err := svc.start(exec.Command("sh", "-c", "read x; echo out:$x; sleep 0.2"), 80, 24, visit{}, "")
	if err != nil {
		t.Fatal(err)
	}
	name, err := svc.StartRecording(id, "local")
	if err != nil {
		t.Fatal(err)
	}
	_ = svc.Write(id, "secret-typed\n")
	rec.waitExit(t)
	data, _ := os.ReadFile(filepath.Join(dir, name))
	// Output is recorded (the shell echoes the line back), the keystrokes themselves are not a separate stream.
	if !strings.Contains(string(data), "out:secret-typed") || strings.Contains(string(data), `"i"`) {
		t.Errorf("recording = %s", data)
	}
}

func TestOutputIsBatched(t *testing.T) {
	var mu sync.Mutex
	events, size := 0, 0
	exits := make(chan struct{})
	svc := NewService(func(name string, data any) {
		switch ev := data.(type) {
		case DataEvent:
			b, _ := base64.StdEncoding.DecodeString(ev.Data)
			mu.Lock()
			events++
			size += len(b)
			mu.Unlock()
		case ExitEvent:
			close(exits)
		}
	}, nil, nil)

	limit := 10 * time.Second
	if runtime.GOOS == "windows" {
		limit = time.Minute // its console draws every line
	}
	start := time.Now()
	// About 590 KB that the PTY hands out in thousands of small reads.
	if _, err := svc.start(exec.Command("seq", "1", "100000"), 80, 24, visit{}, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exits:
	case <-time.After(limit):
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("no exit event after %v: %d bytes in %d events", limit, size, events)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("took %v", time.Since(start))
	// "\n" becomes "\r\n" on a PTY. macOS adds some bytes of its own at exit
	// (64 was too few once); what matters here is that nothing is lost.
	if runtime.GOOS == "windows" {
		// The pseudo console draws the output anew: other bytes, over a longer time.
		if size < 588895 || events > 2000 {
			t.Fatalf("%d bytes in %d events", size, events)
		}
		return
	}
	if want := 588895 + 100000; size < want || size > want+1024 {
		t.Fatalf("got %d bytes, want %d", size, want)
	}
	t.Logf("%d bytes in %d data events", size, events)
	if events > 200 {
		t.Fatalf("%d data events for one burst, want them batched", events)
	}
}

func TestBatcherKeepsOrderAndLimitsPending(t *testing.T) {
	b := newBatcher()
	var got []byte
	done := make(chan struct{})
	go func() {
		b.run(func(p []byte) { got = append(got, p...) })
		close(done)
	}()
	var want []byte
	chunk := make([]byte, 4096)
	for i := range 200 { // 800 KB, more than maxPending
		for j := range chunk {
			chunk[j] = byte(i)
		}
		b.write(chunk)
		want = append(want, chunk...)
	}
	b.close()
	<-done
	if string(got) != string(want) {
		t.Fatalf("got %d bytes out of order or missing, want %d", len(got), len(want))
	}
}

func TestHiddenBatcherSendsLessOften(t *testing.T) {
	b := newBatcher()
	b.setHidden(true)
	var mu sync.Mutex
	var sends []time.Time
	done := make(chan struct{})
	go func() {
		b.run(func([]byte) {
			mu.Lock()
			sends = append(sends, time.Now())
			mu.Unlock()
		})
		close(done)
	}()
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(sends)
	}

	// 400 ms of steady output: shown, that's ~50 sends; hidden, about 5.
	for range 80 {
		b.write([]byte("x"))
		time.Sleep(5 * time.Millisecond)
	}
	if n := count(); n > 12 {
		t.Fatalf("%d sends while hidden, want about 5", n)
	}

	// Shown again: output waiting in a hidden pause goes out at once.
	b.write([]byte("y"))
	before := count()
	shownAt := time.Now()
	b.setHidden(false)
	for count() == before && time.Since(shownAt) < time.Second {
		time.Sleep(time.Millisecond)
	}
	if wait := time.Since(shownAt); wait > hiddenInterval/2 {
		t.Fatalf("output came %v after the pane was shown", wait)
	}
	b.close()
	<-done
}

func TestKeepsEnvironmentFromResolver(t *testing.T) {
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)
	cmd := exec.Command("sh", "-c", `printf '%s %s' "$SSH_AUTH_SOCK" "$TERM"`)
	cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK=/tmp/agent.sock")
	if _, err := svc.start(cmd, 80, 24, visit{}, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	// Windows' console adds control codes around it.
	if got := rec.output.String(); got != "/tmp/agent.sock xterm-256color" && (runtime.GOOS != "windows" || !strings.Contains(got, "/tmp/agent.sock xterm-256color")) {
		t.Fatalf("output = %q", got)
	}
}

// fakePath says that every ssh command uses the same connection.
func fakePath(*exec.Cmd) string { return "/run/cm-1" }

func TestReleaseAfterLastSession(t *testing.T) {
	rec := &recorder{exits: make(chan ExitEvent, 4)}
	svc := NewService(rec.emit, nil, nil)
	released := make(chan string, 4)
	SetRelease(svc, fakePath, func(path string) { released <- path })

	host := visit{hostID: 7}
	first, err := svc.start(exec.Command("sleep", "30"), 80, 24, host, "")
	if err != nil {
		t.Fatal(err)
	}
	// Another saved host with the same address.
	if _, err := svc.start(exec.Command("sleep", "30"), 80, 24, visit{hostID: 8}, ""); err != nil {
		t.Fatal(err)
	}
	// A local shell never has a shared connection.
	if _, err := svc.start(exec.Command("true"), 80, 24, visit{}, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)

	// One of two tabs closes: the connection stays.
	if err := svc.Close(first); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	select {
	case v := <-released:
		t.Fatalf("released %+v while a tab was still open", v)
	case <-time.After(100 * time.Millisecond):
	}

	// Quitting releases it once, and waits for that.
	if err := svc.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-released:
		if v != "/run/cm-1" {
			t.Fatalf("released %q", v)
		}
	default:
		t.Fatal("shutdown didn't release the connection")
	}
	rec.waitExit(t)
	select {
	case v := <-released:
		t.Fatalf("released %+v twice", v)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestReleaseWhenTheOnlyTabCloses(t *testing.T) {
	rec := newRecorder()
	svc := NewService(rec.emit, nil, nil)
	released := make(chan string, 1)
	SetRelease(svc, fakePath, func(path string) { released <- path })

	target := visit{target: "admin@db.internal"}
	if _, err := svc.start(exec.Command("true"), 80, 24, target, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	select {
	case v := <-released:
		if v != "/run/cm-1" {
			t.Fatalf("released %q", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("closing the only tab didn't release its connection")
	}
}

func TestNewSessionWaitsForItsConnectionToClose(t *testing.T) {
	rec := &recorder{exits: make(chan ExitEvent, 4)}
	svc := NewService(rec.emit, nil, nil)
	unblock := make(chan struct{})
	var closed atomic.Bool
	SetRelease(svc, fakePath, func(string) {
		<-unblock
		closed.Store(true)
	})
	host := visit{hostID: 3}
	if _, err := svc.start(exec.Command("true"), 80, 24, host, ""); err != nil {
		t.Fatal(err)
	}
	rec.waitExit(t)
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(unblock)
	}()
	if _, err := svc.start(exec.Command("true"), 80, 24, host, ""); err != nil {
		t.Fatal(err)
	}
	if !closed.Load() {
		t.Fatal("the new session started before the old connection was closed")
	}
	rec.waitExit(t)
}

func TestJumpErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jl")
	if jumpErrors(path) != nil {
		t.Error("missing file gave output")
	}
	if err := os.WriteFile(path, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if jumpErrors(path) != nil {
		t.Error("empty file gave output")
	}
	if err := os.WriteFile(path, []byte("Host key verification failed.\nv@jump: Permission denied (publickey).\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := string(jumpErrors(path))
	want := "\r\n\x1b[2mJump host:\x1b[0m\r\nHost key verification failed.\r\nv@jump: Permission denied (publickey).\r\n"
	if got != want {
		t.Errorf("jumpErrors = %q, want %q", got, want)
	}
}

func (*fakeAuth) Target(int64) string { return "" }

// orderAuth and orderResolver note the order they are called in.
type orderAuth struct {
	fakeAuth
	calls  *[]string
	target string
}

func (a *orderAuth) Target(int64) string {
	*a.calls = append(*a.calls, "target")
	return "ssh://a"
}

func (a *orderAuth) Begin(id string, hostID int64, target string) ([]string, func(int), func()) {
	a.target = target
	return a.fakeAuth.Begin(id, hostID, target)
}

type orderResolver struct{ calls *[]string }

func (r orderResolver) HostCommand(int64) (*exec.Cmd, error) {
	*r.calls = append(*r.calls, "command")
	return exec.Command("true"), nil
}
func (r orderResolver) HostCommandAs(id int64, _ string) (*exec.Cmd, error) { return r.HostCommand(id) }
func (r orderResolver) TargetCommand(string) (*exec.Cmd, error)             { return r.HostCommand(0) }

// The target a password may go to is read before the command is built. The other way round, a change in between could
// give the new target's password to a session for the old one.
func TestTargetReadBeforeCommand(t *testing.T) {
	for _, start := range []func(s *Service) (string, error){
		func(s *Service) (string, error) { return s.StartHost(7, 80, 24) },
		func(s *Service) (string, error) { return s.StartHostAs(7, "root", 80, 24) },
	} {
		var calls []string
		rec := newRecorder()
		s := NewService(rec.emit, orderResolver{&calls}, nil)
		auth := &orderAuth{calls: &calls}
		SetAuth(s, auth)
		if _, err := start(s); err != nil {
			t.Fatal(err)
		}
		rec.waitExit(t)
		if len(calls) != 2 || calls[0] != "target" || auth.target != "ssh://a" {
			t.Fatalf("calls %v, target %q", calls, auth.target)
		}
	}
}
