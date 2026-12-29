package applock

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// open makes a Service over dataDir as a new start of TuxShell would, with a fake clock and boot id.
func open(t *testing.T, dataDir, markerDir string, c *clock, boot *string) (*Service, *[]Status) {
	t.Helper()
	var events []Status
	s := &Service{
		path:   filepath.Join(dataDir, "applock.json"),
		marker: filepath.Join(markerDir, "tuxshell-unlocked-test"),
		bootID: func() string { return *boot },
		now:    c.now,
		emit:   func(st Status) { events = append(events, st) },
	}
	s.load()
	t.Cleanup(func() { locked.Store(false) })
	return s, &events
}

func setup(t *testing.T, opts Options) (string, string, *clock, *string, *Service) {
	t.Helper()
	data, markers := t.TempDir(), t.TempDir()
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	boot := "boot-1"
	s, _ := open(t, data, markers, c, &boot)
	if err := s.Enable("hunter22", opts); err != nil {
		t.Fatal(err)
	}
	return data, markers, c, &boot, s
}

func TestOffByDefault(t *testing.T) {
	c := &clock{t: time.Now()}
	boot := ""
	s, _ := open(t, t.TempDir(), t.TempDir(), c, &boot)
	if st := s.Status(); st.Enabled || st.Locked || Guard() != nil {
		t.Fatalf("status %+v", st)
	}
	s.Lock() // no lock without a password
	if Locked() {
		t.Fatal("locked without a password")
	}
}

func TestEnableLockUnlock(t *testing.T) {
	data, _, _, _, s := setup(t, DefaultOptions)
	info, err := os.Stat(filepath.Join(data, "applock.json"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("applock.json: %v %v", info, err)
	}
	raw, _ := os.ReadFile(filepath.Join(data, "applock.json"))
	if strings.Contains(string(raw), "hunter22") {
		t.Fatal("the password is stored")
	}
	if Locked() {
		t.Fatal("turning the lock on must not lock")
	}
	s.Lock()
	if !Locked() || Guard() != ErrLocked {
		t.Fatal("Lock didn't lock")
	}
	if err := s.Unlock("wrong-one"); err == nil || !Locked() {
		t.Fatal("wrong password unlocked")
	}
	if err := s.Unlock("hunter22"); err != nil || Locked() {
		t.Fatalf("unlock: %v", err)
	}
	if err := s.Enable("another1", DefaultOptions); err == nil {
		t.Fatal("enabled twice")
	}
	if err := checkPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
}

func TestWaitAfterWrongPasswords(t *testing.T) {
	_, _, c, _, s := setup(t, DefaultOptions)
	s.Lock()
	for range freeTries {
		if err := s.Unlock("nope-nope"); err == nil || strings.Contains(err.Error(), "wait") {
			t.Fatalf("free try: %v", err)
		}
	}
	if s.Status().RetryInMs <= 0 {
		t.Fatal("no wait after the free tries")
	}
	// Even the right password waits.
	if err := s.Unlock("hunter22"); err == nil || !strings.Contains(err.Error(), "wait") {
		t.Fatalf("during the wait: %v", err)
	}
	c.t = c.t.Add(maxWait)
	if err := s.Unlock("hunter22"); err != nil {
		t.Fatal(err)
	}
	if s.Status().RetryInMs != 0 || s.failures != 0 {
		t.Fatal("the wait didn't reset")
	}
}

func TestStartupModes(t *testing.T) {
	for _, tc := range []struct {
		startup           string
		sameBoot, newBoot bool // locked at the next start
	}{
		{StartAlways, true, true},
		{StartSession, false, true},
		{StartNever, false, false},
	} {
		t.Run(tc.startup, func(t *testing.T) {
			opts := DefaultOptions
			opts.Startup = tc.startup
			data, markers, c, boot, _ := setup(t, opts)
			s2, _ := open(t, data, markers, c, boot)
			if Locked() != tc.sameBoot {
				t.Fatalf("same session: locked = %v", Locked())
			}
			if Locked() {
				if err := s2.Unlock("hunter22"); err != nil {
					t.Fatal(err)
				}
			}
			*boot = "boot-2" // the computer restarted
			open(t, data, markers, c, boot)
			if Locked() != tc.newBoot {
				t.Fatalf("after a restart: locked = %v", Locked())
			}
		})
	}
}

// Quitting while locked (or killing the app) must not open it at the next start, whatever the startup choice.
func TestLockedStaysLockedAfterRestart(t *testing.T) {
	opts := DefaultOptions
	opts.Startup = StartNever
	data, markers, c, boot, s := setup(t, opts)
	s.Lock()
	s2, _ := open(t, data, markers, c, boot)
	if !Locked() {
		t.Fatal("a locked app opened unlocked after a restart")
	}
	if err := s2.Unlock("hunter22"); err != nil {
		t.Fatal(err)
	}
	open(t, data, markers, c, boot)
	if Locked() {
		t.Fatal("still locked after unlocking")
	}
}

func TestBrokenFileStaysLocked(t *testing.T) {
	data, markers := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "applock.json"), []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Now()}
	boot := "b"
	s, _ := open(t, data, markers, c, &boot)
	if !Locked() {
		t.Fatal("a broken applock.json turned the lock off")
	}
	if err := s.Unlock("anything"); err == nil {
		t.Fatal("unlocked a broken config")
	}
}

func TestIdle(t *testing.T) {
	opts := DefaultOptions
	opts.IdleMinutes = 10
	_, _, c, _, s := setup(t, opts)
	c.t = c.t.Add(9 * time.Minute)
	s.checkIdle()
	if Locked() {
		t.Fatal("locked too early")
	}
	s.Activity()
	c.t = c.t.Add(9 * time.Minute)
	s.checkIdle()
	if Locked() {
		t.Fatal("activity didn't count")
	}
	c.t = c.t.Add(2 * time.Minute)
	s.checkIdle()
	if !Locked() {
		t.Fatal("not locked after 10 idle minutes")
	}
}

func TestOptionsPasswordAndDisable(t *testing.T) {
	data, markers, c, boot, s := setup(t, DefaultOptions)
	opts := Options{Startup: StartAlways, IdleMinutes: 5}
	if err := s.SetOptions("wrong-pass", opts); err == nil {
		t.Fatal("options changed without the password")
	}
	if err := s.SetOptions("hunter22", Options{Startup: "sometimes"}); err == nil {
		t.Fatal("bad startup accepted")
	}
	if err := s.SetOptions("hunter22", opts); err != nil || s.Status().Options != opts {
		t.Fatalf("options: %v %+v", err, s.Status().Options)
	}
	if err := s.ChangePassword("hunter22", "correct horse"); err != nil {
		t.Fatal(err)
	}
	s.Lock()
	if err := s.Unlock("hunter22"); err == nil {
		t.Fatal("the old password still works")
	}
	if err := s.Unlock("correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := s.Disable("hunter22"); err == nil {
		t.Fatal("disabled with the old password")
	}
	if err := s.Disable("correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "applock.json")); !os.IsNotExist(err) {
		t.Fatal("applock.json left behind")
	}
	open(t, data, markers, c, boot)
	if Locked() {
		t.Fatal("locked after turning the lock off")
	}
}

func TestEvents(t *testing.T) {
	data, markers := t.TempDir(), t.TempDir()
	c := &clock{t: time.Now()}
	boot := "b"
	s, events := open(t, data, markers, c, &boot)
	_ = s.Enable("hunter22", DefaultOptions)
	s.Lock()
	_ = s.Unlock("hunter22")
	if len(*events) != 3 || !(*events)[1].Locked || (*events)[2].Locked {
		t.Fatalf("events %+v", *events)
	}
}
