// Package applock is the optional app lock: a local password that hides TuxShell behind a lock screen at start,
// after a while without use, when the screen locks or by hand.
//
// It guards against someone at an unlocked computer, not against someone who can read this user's files: the hosts
// database isn't encrypted with it, and the settings file can be removed (Preferences says so). While locked, Go
// refuses the calls that open connections or reveal secrets (Guard), so the lock isn't only a screen in the webview.
// The password is kept only as an Argon2id hash in applock.json (0600), written only by Go.
package applock

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// EventChanged carries the new Status whenever the lock or its options change.
const EventChanged = "applock:changed"

// When the app starts locked.
const (
	StartAlways  = "always"  // every time TuxShell opens
	StartSession = "session" // the first time after the computer starts or the user logs in
	StartNever   = "never"   // only after it was locked (idle, screen lock, by hand)
)

const (
	minPassword = 6
	maxPassword = 1024
	maxIdle     = 24 * 60
	freeTries   = 3                // wrong passwords before the wait starts
	maxWait     = 5 * time.Minute  // longest wait between tries
	idleTick    = 15 * time.Second // how often the idle time is checked
)

// ErrLocked is returned by guarded calls while the app is locked.
var ErrLocked = errors.New("TuxShell is locked")

// What the computer offers for unlocking with its own login (Status.System).
const (
	SystemLogin   = "login"   // the computer's password (Linux: polkit, also a fingerprint; macOS without Touch ID)
	SystemTouchID = "touchid" // macOS: Touch ID or the Mac's password
	SystemHello   = "hello"   // Windows Hello: PIN, face or fingerprint
)

// errSystemCancelled: the user closed the system's dialog. Not an error to show.
var errSystemCancelled = errors.New("cancelled")

// systemTimeout ends a system dialog nobody answers.
const systemTimeout = 3 * time.Minute

var locked atomic.Bool

// Locked reports whether the app is locked now.
func Locked() bool { return locked.Load() }

// Guard returns ErrLocked while the app is locked. Services call it first in methods that open connections or
// reveal secrets.
func Guard() error {
	if locked.Load() {
		return ErrLocked
	}
	return nil
}

// Options are the user's choices. They change only with the password.
type Options struct {
	Startup      string `json:"startup"`
	IdleMinutes  int    `json:"idleMinutes"` // 0 = never
	OnScreenLock bool   `json:"onScreenLock"`
	// SystemUnlock offers unlocking with the computer's own login (see Status.System) besides the password. The
	// password is still needed to change the options or turn the lock off.
	SystemUnlock bool `json:"systemUnlock"`
	// PreferSystem makes the computer's login the default way to unlock: the lock screen asks for it by itself.
	// Only with SystemUnlock.
	PreferSystem bool `json:"preferSystem"`
}

// DefaultOptions are offered when the lock is turned on.
var DefaultOptions = Options{Startup: StartSession, IdleMinutes: 30, OnScreenLock: true}

func (o Options) check() error {
	switch o.Startup {
	case StartAlways, StartSession, StartNever:
	default:
		return errors.New("choose when TuxShell asks for the password at start")
	}
	if o.IdleMinutes < 0 || o.IdleMinutes > maxIdle {
		return errors.New("the idle time is out of range")
	}
	if o.PreferSystem && !o.SystemUnlock {
		return errors.New("turn on unlocking with the computer's login first")
	}
	return nil
}

// Status is what the frontend shows. It never holds the password or its hash.
type Status struct {
	Enabled bool    `json:"enabled"`
	Locked  bool    `json:"locked"`
	Options Options `json:"options"`
	// RetryInMs is how long to wait before the next try after wrong passwords (0 = now).
	RetryInMs int64 `json:"retryInMs"`
	// System is what this computer offers for SystemUnlock: SystemLogin, SystemTouchID, SystemHello, or "" (nothing).
	System string `json:"system"`
}

type kdf struct {
	Memory  uint32 `json:"m"` // KiB
	Time    uint32 `json:"t"`
	Threads uint8  `json:"p"`
}

var defaultKDF = kdf{Memory: 64 * 1024, Time: 3, Threads: 4}

// config is applock.json.
type config struct {
	Version int     `json:"v"`
	KDF     kdf     `json:"kdf"`
	Salt    []byte  `json:"salt"`
	Hash    []byte  `json:"hash"`
	Options Options `json:"options"`
	// Session is a hash of the token in the session marker file (StartSession), "" when there is none.
	Session string `json:"session,omitempty"`
	// Locked: the app was locked when it last ran, so it starts locked whatever Startup says.
	Locked bool `json:"locked,omitempty"`
}

// Service is bound to the frontend (lock screen, Preferences → Security → App lock).
type Service struct {
	path   string // applock.json
	marker string // session marker file
	bootID func() string
	now    func() time.Time
	emit   func(Status)
	// system and systemAuth: unlocking with the computer's login (system_*.go; replaced in tests).
	system     string
	systemAuth func(context.Context) error
	asking     atomic.Bool // a system dialog is open

	mu           sync.Mutex
	cfg          *config // nil = lock off
	failures     int
	nextTry      time.Time
	lastActivity time.Time
}

// NewService loads applock.json from dataDir and decides whether the app starts locked. markerDir holds the session
// marker (a folder cleared at logout, like $XDG_RUNTIME_DIR; dataDir when there is none). emit gets every change.
func NewService(dataDir, markerDir string, emit func(Status)) *Service {
	h := sha256.Sum256([]byte(dataDir))
	if markerDir == "" {
		markerDir = dataDir
	}
	s := &Service{
		path:       filepath.Join(dataDir, "applock.json"),
		marker:     filepath.Join(markerDir, "tuxshell-unlocked-"+hex.EncodeToString(h[:6])),
		bootID:     bootID,
		now:        time.Now,
		emit:       emit,
		system:     systemUnlockKind(),
		systemAuth: systemAuth,
	}
	s.load()
	return s
}

// load reads the config and sets the starting lock state. A file that can't be read keeps the app locked: a broken
// or half-written file must not turn the lock off.
func (s *Service) load() {
	s.lastActivity = s.now()
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		locked.Store(false)
		return
	}
	var c config
	if err != nil || json.Unmarshal(raw, &c) != nil || c.Version != 1 || len(c.Hash) != 32 || len(c.Salt) < 16 {
		// Unreadable: locked, and no password will open it. Deleting applock.json turns the lock off.
		s.cfg = &config{Version: 1, Options: DefaultOptions}
		locked.Store(true)
		return
	}
	s.cfg = &c
	start := c.Locked || c.Options.Startup == StartAlways ||
		(c.Options.Startup == StartSession && !s.sessionValid(c.Session))
	locked.Store(start)
}

func (s *Service) status() Status {
	st := Status{Enabled: s.cfg != nil, Locked: locked.Load(), System: s.system}
	if s.cfg != nil {
		st.Options = s.cfg.Options
	}
	if wait := s.nextTry.Sub(s.now()); wait > 0 {
		st.RetryInMs = wait.Milliseconds()
	}
	return st
}

// changed must be called with s.mu held; it emits after the caller unlocks.
func (s *Service) changed() func() {
	st := s.status()
	return func() {
		if s.emit != nil {
			s.emit(st)
		}
	}
}

// Status returns the lock state.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status()
}

func checkPassword(p string) error {
	if utf8.RuneCountInString(p) < minPassword {
		return fmt.Errorf("the password needs at least %d characters", minPassword)
	}
	if len(p) > maxPassword {
		return errors.New("the password is too long")
	}
	return nil
}

func hashPassword(password string, salt []byte, k kdf) []byte {
	return argon2.IDKey([]byte(password), salt, k.Time, k.Memory, k.Threads, 32)
}

// newConfig makes a config for a new password.
func newConfig(password string, opts Options) (*config, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return &config{Version: 1, KDF: defaultKDF, Salt: salt, Hash: hashPassword(password, salt, defaultKDF), Options: opts}, nil
}

// verify checks password against the config, with a growing wait after freeTries wrong ones. s.mu is held.
func (s *Service) verify(password string) error {
	if wait := s.nextTry.Sub(s.now()); wait > 0 {
		return fmt.Errorf("too many wrong passwords: wait %d seconds", int(wait.Round(time.Second)/time.Second)+1)
	}
	c := s.cfg
	if c == nil || len(c.Hash) != 32 || subtle.ConstantTimeCompare(hashPassword(password, c.Salt, c.KDF), c.Hash) != 1 {
		s.failures++
		if s.failures >= freeTries {
			wait := time.Second << min(s.failures-freeTries, 9)
			s.nextTry = s.now().Add(min(wait, maxWait))
		}
		return errors.New("the password is wrong")
	}
	s.failures, s.nextTry = 0, time.Time{}
	return nil
}

// checkSystem refuses SystemUnlock where the computer offers nothing for it.
func (s *Service) checkSystem(o Options) error {
	if o.SystemUnlock && s.system == "" {
		return errors.New("this computer can't confirm its login for TuxShell")
	}
	return nil
}

// Enable turns the lock on with a new password. The app stays unlocked.
func (s *Service) Enable(password string, opts Options) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	if err := opts.check(); err != nil {
		return err
	}
	if err := s.checkSystem(opts); err != nil {
		return err
	}
	c, err := newConfig(password, opts)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.cfg != nil {
		s.mu.Unlock()
		return errors.New("the app lock is already on")
	}
	s.cfg = c
	s.newSession()
	err = s.save()
	if err != nil {
		s.cfg = nil
	}
	done := s.changed()
	s.mu.Unlock()
	done()
	return err
}

// Unlock opens the app with the password.
func (s *Service) Unlock(password string) error {
	s.mu.Lock()
	if !locked.Load() {
		s.mu.Unlock()
		return nil
	}
	if err := s.verify(password); err != nil {
		done := s.changed() // RetryInMs
		s.mu.Unlock()
		done()
		return err
	}
	err := s.open()
	done := s.changed()
	s.mu.Unlock()
	done()
	return err
}

// open unlocks after a confirmed password or system login. s.mu is held.
func (s *Service) open() error {
	s.failures, s.nextTry = 0, time.Time{}
	locked.Store(false)
	s.lastActivity = s.now()
	s.cfg.Locked = false
	s.newSession()
	return s.save()
}

// UnlockWithSystem opens the app after the computer's own login confirms it is this user (Options.SystemUnlock).
// It returns when the system dialog is answered; a cancelled dialog returns nil and the app stays locked.
func (s *Service) UnlockWithSystem() error {
	s.mu.Lock()
	if !locked.Load() {
		s.mu.Unlock()
		return nil
	}
	allowed := s.cfg != nil && s.cfg.Options.SystemUnlock && s.system != ""
	s.mu.Unlock()
	if !allowed {
		return errors.New("unlocking with the computer's login is off")
	}
	if !s.asking.CompareAndSwap(false, true) {
		return nil // already asking
	}
	waitForScreen()
	ctx, cancel := context.WithTimeout(context.Background(), systemTimeout)
	err := s.systemAuth(ctx)
	cancel()
	s.asking.Store(false)
	if errors.Is(err, errSystemCancelled) {
		return nil
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	// Checked again: the lock may have been turned off meanwhile (it can't be, while locked, but stay safe).
	if !locked.Load() || s.cfg == nil || !s.cfg.Options.SystemUnlock {
		s.mu.Unlock()
		return nil
	}
	err = s.open()
	done := s.changed()
	s.mu.Unlock()
	done()
	return err
}

// Lock locks the app now (the lock button and shortcut). Nothing happens while the lock is off.
func (s *Service) Lock() {
	s.mu.Lock()
	done := s.lock()
	s.mu.Unlock()
	done()
}

// lock must be called with s.mu held.
func (s *Service) lock() func() {
	if s.cfg == nil || locked.Load() {
		return func() {}
	}
	locked.Store(true)
	// Quitting while locked must not open it again: no session marker, and the next start is locked.
	s.cfg.Locked = true
	s.cfg.Session = ""
	_ = os.Remove(s.marker)
	_ = s.save()
	return s.changed()
}

// Activity tells the lock the user is working in TuxShell (the frontend calls it at most every few seconds).
func (s *Service) Activity() {
	s.mu.Lock()
	if !locked.Load() {
		s.lastActivity = s.now()
	}
	s.mu.Unlock()
}

// SetOptions changes when the app locks. It needs the password.
func (s *Service) SetOptions(password string, opts Options) error {
	if err := opts.check(); err != nil {
		return err
	}
	if err := s.checkSystem(opts); err != nil {
		return err
	}
	s.mu.Lock()
	if s.cfg == nil {
		s.mu.Unlock()
		return errors.New("the app lock is off")
	}
	if err := s.verify(password); err != nil {
		s.mu.Unlock()
		return err
	}
	old := s.cfg.Options
	s.cfg.Options = opts
	err := s.save()
	if err != nil {
		s.cfg.Options = old
	}
	done := s.changed()
	s.mu.Unlock()
	done()
	return err
}

// ChangePassword replaces the lock password.
func (s *Service) ChangePassword(current, next string) error {
	if err := checkPassword(next); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg == nil {
		return errors.New("the app lock is off")
	}
	if err := s.verify(current); err != nil {
		return err
	}
	c, err := newConfig(next, s.cfg.Options)
	if err != nil {
		return err
	}
	c.Session = s.cfg.Session
	old := s.cfg
	s.cfg = c
	if err := s.save(); err != nil {
		s.cfg = old
		return err
	}
	return nil
}

// Disable turns the lock off. It needs the password.
func (s *Service) Disable(password string) error {
	s.mu.Lock()
	if s.cfg == nil {
		s.mu.Unlock()
		return nil
	}
	if err := s.verify(password); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.mu.Unlock()
		return err
	}
	_ = os.Remove(s.marker)
	s.cfg = nil
	locked.Store(false)
	done := s.changed()
	s.mu.Unlock()
	done()
	return nil
}

// save writes applock.json atomically (0600). s.mu is held.
func (s *Service) save() error {
	raw, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".applock-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// newSession writes a fresh session marker (StartSession) and keeps its hash in the config. s.mu is held. A marker
// that can't be written just means the next start asks again.
func (s *Service) newSession() {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		s.cfg.Session = ""
		return
	}
	t := hex.EncodeToString(token)
	if err := os.WriteFile(s.marker, []byte(t), 0o600); err != nil {
		s.cfg.Session = ""
		return
	}
	s.cfg.Session = s.sessionHash(t)
}

func (s *Service) sessionHash(token string) string {
	h := sha256.Sum256([]byte(token + "|" + s.bootID()))
	return hex.EncodeToString(h[:])
}

// sessionValid reports whether the marker from an unlock in this session (and this boot) is still there.
func (s *Service) sessionValid(want string) bool {
	if want == "" {
		return false
	}
	raw, err := os.ReadFile(s.marker)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(s.sessionHash(strings.TrimSpace(string(raw)))), []byte(want)) == 1
}

// Start runs the idle timer and, where the desktop reports it, locks on screen lock and sleep, until ctx ends. A
// function, not a method, so the frontend can't start it.
func Start(ctx context.Context, s *Service) {
	go watchScreen(ctx, func() {
		s.mu.Lock()
		var done func()
		if s.cfg != nil && s.cfg.Options.OnScreenLock {
			done = s.lock()
		}
		s.mu.Unlock()
		if done != nil {
			done()
		}
	})
	t := time.NewTicker(idleTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.checkIdle()
		}
	}
}

func (s *Service) checkIdle() {
	s.mu.Lock()
	done := func() {}
	if c := s.cfg; c != nil && c.Options.IdleMinutes > 0 && !locked.Load() &&
		s.now().Sub(s.lastActivity) >= time.Duration(c.Options.IdleMinutes)*time.Minute {
		done = s.lock()
	}
	s.mu.Unlock()
	done()
}
