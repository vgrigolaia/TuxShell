// Package tunnels runs saved port forwards (ssh -L and -D) and reports their state.
package tunnels

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/platform"
	"github.com/vgrigolaia/tuxshell/internal/sshcmd"
)

// EventChanged is emitted (without data) whenever a tunnel starts or stops.
const EventChanged = "tunnels:changed"

// Store keeps tunnel definitions; satisfied by hosts.Book.
type Store interface {
	ListTunnels() ([]hosts.Tunnel, error)
	GetTunnel(id int64) (hosts.Tunnel, error)
	SaveTunnel(t hosts.Tunnel) (hosts.Tunnel, error)
	DeleteTunnel(id int64) error
}

// Commands builds the ssh processes; satisfied by sshcmd.Resolver.
type Commands interface {
	TunnelCommand(id int64, f sshcmd.Forward) (*exec.Cmd, error)
	ControlCommand(id int64, op string, f sshcmd.Forward) (*exec.Cmd, error)
}

// State is a tunnel with its live status.
type State struct {
	hosts.Tunnel
	// Status is "stopped", "starting", "running" or "failed".
	Status string `json:"status"`
	// Shared is true when the forward rides on an open terminal's connection
	// (password-only hosts); it ends when that connection closes.
	Shared  bool   `json:"shared"`
	Message string `json:"message"`
	Since   int64  `json:"since"` // Unix milliseconds when it started
}

type live struct {
	cmd     *exec.Cmd // nil for shared forwards
	forward sshcmd.Forward
	hostID  int64
	path    string // the shared connection's socket
	since   time.Time
	shared  bool
	stopped bool
	// cancel ends a shared forward. It is made when the forward starts, because
	// a teammate may change or delete the host while it runs.
	cancel *exec.Cmd
}

// Service is bound to the frontend.
type Service struct {
	store Store
	cmds  Commands
	emit  func()
	auth  sshcmd.ShellAuth // see UseSavedPasswords

	mu      sync.Mutex
	running map[int64]*live
	failed  map[int64]string
}

// NewService runs tunnels from store with cmds and calls emit on every change.
func NewService(store Store, cmds Commands, emit func()) *Service {
	return &Service{store: store, cmds: cmds, emit: emit, running: map[int64]*live{}, failed: map[int64]string{}}
}

// UseSavedPasswords lets auth answer the tunnels' password prompts. For systems whose ssh can't share a terminal's
// connection (Windows), where a host without a key couldn't tunnel otherwise. A function, so it isn't bound.
func UseSavedPasswords(s *Service, auth sshcmd.ShellAuth) { s.auth = auth }

// ServiceStartup watches shared forwards; Wails cancels ctx at shutdown.
func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go s.watchShared(ctx)
	return nil
}

// List returns every saved tunnel with its status.
func (s *Service) List() ([]State, error) {
	list, err := s.store.ListTunnels()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]State, 0, len(list))
	for _, t := range list {
		st := State{Tunnel: t, Status: "stopped"}
		if l, ok := s.running[t.ID]; ok {
			st.Status, st.Shared, st.Since = "running", l.shared, l.since.UnixMilli()
		} else if msg, ok := s.failed[t.ID]; ok {
			st.Status, st.Message = "failed", msg
		}
		out = append(out, st)
	}
	return out, nil
}

// Save creates or updates a tunnel. A running tunnel is restarted with the new settings.
func (s *Service) Save(t hosts.Tunnel) (hosts.Tunnel, error) {
	wasRunning := t.ID != 0 && s.isRunning(t.ID)
	if wasRunning {
		s.Stop(t.ID)
	}
	saved, err := s.store.SaveTunnel(t)
	if err != nil {
		return saved, err
	}
	if wasRunning {
		_ = s.Start(saved.ID)
	}
	s.emit()
	return saved, nil
}

// Delete stops and removes a tunnel.
func (s *Service) Delete(id int64) error {
	s.Stop(id)
	if err := s.store.DeleteTunnel(id); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.failed, id)
	s.mu.Unlock()
	s.emit()
	return nil
}

func forwardOf(t hosts.Tunnel) sshcmd.Forward {
	if t.Kind == "dynamic" {
		return sshcmd.DynamicForward(t.BindPort)
	}
	return sshcmd.LocalForward(t.BindPort, t.TargetHost, t.TargetPort)
}

// startWait is how long a new tunnel process must survive to count as up:
// ExitOnForwardFailure and auth errors make ssh exit well within it.
var startWait = 4 * time.Second

// Start opens a tunnel. It first tries a connection of its own (key or
// agent auth); if that's refused and a terminal to the host is open, it
// adds the forward to that terminal's shared connection instead.
func (s *Service) Start(id int64) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	t, err := s.store.GetTunnel(id)
	if err != nil {
		return err
	}
	if s.isRunning(id) {
		return nil
	}
	if err := checkPort(t.BindPort); err != nil {
		return s.fail(id, explain(err.Error(), err))
	}
	f := forwardOf(t)
	target := ""
	if s.auth != nil {
		target = s.auth.Target(t.HostID) // before the command is built
	}
	cmd, err := s.cmds.TunnelCommand(t.HostID, f)
	var changed *hosts.TargetChangedError
	if errors.As(err, &changed) {
		_ = s.fail(id, err.Error())
		return changed // as it is, so the page can ask about it
	}
	if err != nil {
		return s.fail(id, err.Error())
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	started, end := func(int) {}, func() {}
	if s.auth != nil {
		started, end = sshcmd.Quiet(cmd, s.auth, t.HostID, target)
	}
	if err := cmd.Start(); err != nil {
		end()
		return s.fail(id, err.Error())
	}
	started(cmd.Process.Pid)
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		end()
		done <- err
	}()

	select {
	case err := <-done:
		msg := explain(stderr.String(), err)
		if refused(stderr.String()) {
			if s.auth != nil {
				return s.fail(id, "The login was refused. Save the host's password in TuxShell, or use a key")
			}
			cancel, ok := s.shared(t.HostID, f)
			if !ok {
				return s.fail(id, msg)
			}
			s.mu.Lock()
			s.running[id] = &live{forward: f, hostID: t.HostID, since: time.Now(), shared: true, cancel: cancel, path: sshcmd.SharedPath(cancel)}
			delete(s.failed, id)
			s.mu.Unlock()
			s.emit()
			return nil
		}
		return s.fail(id, msg)
	case <-time.After(startWait):
	}

	l := &live{cmd: cmd, forward: f, hostID: t.HostID, since: time.Now()}
	s.mu.Lock()
	s.running[id] = l
	delete(s.failed, id)
	s.mu.Unlock()
	s.emit()

	go func() {
		err := <-done
		s.mu.Lock()
		if s.running[id] == l {
			delete(s.running, id)
			if !l.stopped {
				s.failed[id] = "Disconnected: " + explain(stderr.String(), err)
			}
		}
		s.mu.Unlock()
		s.emit()
	}()
	return nil
}

// shared adds f to an open terminal's connection to the host, if any, and
// returns the command that ends it.
func (s *Service) shared(hostID int64, f sshcmd.Forward) (cancel *exec.Cmd, ok bool) {
	check, err := s.cmds.ControlCommand(hostID, "check", f)
	if err != nil || check.Run() != nil {
		return nil, false
	}
	fwd, err := s.cmds.ControlCommand(hostID, "forward", f)
	if err != nil {
		return nil, false
	}
	if cancel, err = s.cmds.ControlCommand(hostID, "cancel", f); err != nil {
		return nil, false
	}
	return cancel, fwd.Run() == nil
}

// SharesConnection reports whether a running forward rides on the terminal
// connection with this socket (sshcmd.SharedPath), which must then stay up. A
// function, so it isn't bound.
func SharesConnection(s *Service, path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.running {
		if l.shared && l.path == path {
			return true
		}
	}
	return false
}

// Stop closes a tunnel.
func (s *Service) Stop(id int64) {
	s.mu.Lock()
	l, ok := s.running[id]
	if ok {
		l.stopped = true
		delete(s.running, id)
	}
	delete(s.failed, id)
	s.mu.Unlock()
	if !ok {
		return
	}
	if l.cmd != nil {
		_ = platform.Terminate(l.cmd.Process)
	} else {
		_ = l.cancel.Run()
	}
	s.emit()
}

// StopAll closes every tunnel, e.g. when the app quits.
func (s *Service) StopAll() {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.running))
	for id := range s.running {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.Stop(id)
	}
}

// ServiceShutdown stops tunnels when the app quits.
func (s *Service) ServiceShutdown() error {
	s.StopAll()
	return nil
}

func (s *Service) isRunning(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.running[id]
	return ok
}

func (s *Service) fail(id int64, msg string) error {
	s.mu.Lock()
	s.failed[id] = msg
	s.mu.Unlock()
	s.emit()
	return errors.New(msg)
}

// stopDeleted stops running tunnels that sync removed: they'd stay open without
// showing up anywhere.
func (s *Service) stopDeleted() {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.running))
	for id := range s.running {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		if _, err := s.store.GetTunnel(id); errors.Is(err, hosts.ErrNotFound) {
			s.Stop(id)
		}
	}
}

// watchShared notices when the terminal connection behind a shared forward closes.
func (s *Service) watchShared(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.stopDeleted()
		s.mu.Lock()
		var shared []int64
		for id, l := range s.running {
			if l.shared {
				shared = append(shared, id)
			}
		}
		s.mu.Unlock()
		for _, id := range shared {
			s.mu.Lock()
			l := s.running[id]
			s.mu.Unlock()
			if l == nil {
				continue
			}
			msg := "The terminal connection it used was closed"
			c, err := s.cmds.ControlCommand(l.hostID, "check", l.forward)
			if err == nil && c.Run() == nil {
				continue
			} else if err != nil {
				msg = "Stopped, because its host was changed or removed"
			}
			s.mu.Lock()
			mine := s.running[id] == l
			if mine {
				delete(s.running, id)
				s.failed[id] = msg
			}
			s.mu.Unlock()
			if mine {
				_ = l.cancel.Run() // fails if the connection is gone, which is fine
			}
			s.emit()
		}
	}
}

// checkPort finds a local port in use. Only Windows needs it: its ssh would listen there anyway, and connections would
// go to either program. Elsewhere ssh reports it.
func checkPort(port int) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("cannot listen to port: %w", err)
	}
	return ln.Close()
}

// refused reports whether the server refused the login. A local port ssh may not listen on is "Permission denied" too.
func refused(stderr string) bool {
	return strings.Contains(stderr, "Permission denied") && !strings.Contains(stderr, "cannot listen to port")
}

// explain turns ssh's stderr into one readable line.
func explain(stderr string, err error) string {
	switch {
	case strings.Contains(stderr, "Permission denied") && !refused(stderr):
		return "This computer doesn't allow listening on that local port: choose another one"
	case strings.Contains(stderr, "Address already in use"), strings.Contains(stderr, "cannot listen to port"):
		return "That local port is already in use"
	case strings.Contains(stderr, "Permission denied"):
		return "No key or agent was accepted. For password-only hosts, open a terminal to the host first"
	case strings.Contains(stderr, "Could not resolve hostname"):
		return "Could not resolve the host name"
	case strings.Contains(stderr, "Connection refused"):
		return "Connection refused"
	case strings.Contains(stderr, "timed out"):
		return "Connection timed out"
	case strings.Contains(stderr, "Host key verification failed"):
		return "Host key not trusted yet: connect once in a terminal to accept it"
	}
	if lines := strings.Split(strings.TrimSpace(stderr), "\n"); lines[len(lines)-1] != "" {
		return lines[len(lines)-1]
	}
	if err != nil {
		return err.Error()
	}
	return "ssh exited"
}
