package applock

import (
	"context"
	"errors"
	"testing"
)

// fakeSystem stands in for polkit / Touch ID: it answers with err and counts the dialogs.
type fakeSystem struct {
	err   error
	asked int
}

func (f *fakeSystem) auth(context.Context) error { f.asked++; return f.err }

func withSystem(s *Service, f *fakeSystem) {
	s.system = SystemLogin
	s.systemAuth = f.auth
}

func TestUnlockWithSystem(t *testing.T) {
	_, _, _, _, s := setup(t, DefaultOptions)
	f := &fakeSystem{}
	withSystem(s, f)
	s.Lock()

	// Off until chosen (with the password).
	if err := s.UnlockWithSystem(); err == nil || !Locked() || f.asked != 0 {
		t.Fatalf("off: %v, locked %v, asked %d", err, Locked(), f.asked)
	}
	opts := DefaultOptions
	opts.SystemUnlock = true
	if err := s.SetOptions("wrong-password", opts); err == nil {
		t.Fatal("options changed without the password")
	}
	if err := s.SetOptions("hunter22", opts); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); !st.Options.SystemUnlock || st.System != SystemLogin {
		t.Fatalf("status %+v", st)
	}

	// Cancelled: still locked, no error to show.
	f.err = errSystemCancelled
	if err := s.UnlockWithSystem(); err != nil || !Locked() {
		t.Fatalf("cancelled: %v, locked %v", err, Locked())
	}
	// Refused: still locked, an error.
	f.err = errors.New("not confirmed")
	if err := s.UnlockWithSystem(); err == nil || !Locked() {
		t.Fatalf("refused: %v, locked %v", err, Locked())
	}
	// Confirmed: open, and a wait from wrong passwords is cleared.
	for range freeTries + 1 {
		_ = s.Unlock("nope-nope")
	}
	f.err = nil
	if err := s.UnlockWithSystem(); err != nil || Locked() {
		t.Fatalf("confirmed: %v, locked %v", err, Locked())
	}
	if st := s.Status(); st.RetryInMs != 0 {
		t.Fatalf("wait kept: %+v", st)
	}
	// Unlocked: nothing asked.
	n := f.asked
	if err := s.UnlockWithSystem(); err != nil || f.asked != n {
		t.Fatal("asked while unlocked")
	}
}

// Where the computer offers nothing, the option can't be turned on and the button does nothing.
func TestSystemUnlockUnavailable(t *testing.T) {
	_, _, _, _, s := setup(t, DefaultOptions)
	opts := DefaultOptions
	opts.SystemUnlock = true
	if err := s.SetOptions("hunter22", opts); err == nil {
		t.Fatal("turned on without a system login")
	}
	if err := s.Disable("hunter22"); err != nil {
		t.Fatal(err)
	}
	if err := s.Enable("hunter22", opts); err == nil {
		t.Fatal("enabled with it")
	}
}

// Two clicks don't open two system dialogs.
func TestSystemUnlockOneDialog(t *testing.T) {
	_, _, _, _, s := setup(t, DefaultOptions)
	opts := DefaultOptions
	opts.SystemUnlock = true
	withSystem(s, &fakeSystem{})
	if err := s.SetOptions("hunter22", opts); err != nil {
		t.Fatal(err)
	}
	s.Lock()
	release := make(chan struct{})
	started := make(chan struct{})
	asked := 0
	s.systemAuth = func(context.Context) error {
		asked++
		close(started)
		<-release
		return nil
	}
	done := make(chan error)
	go func() { done <- s.UnlockWithSystem() }()
	<-started
	if err := s.UnlockWithSystem(); err != nil || asked != 1 {
		t.Fatalf("second click: %v, asked %d", err, asked)
	}
	close(release)
	if err := <-done; err != nil || Locked() {
		t.Fatalf("first: %v, locked %v", err, Locked())
	}
}

// The computer's login can be the default only when it is on.
func TestPreferSystemNeedsSystemUnlock(t *testing.T) {
	_, _, _, _, s := setup(t, DefaultOptions)
	withSystem(s, &fakeSystem{})
	opts := DefaultOptions
	opts.PreferSystem = true
	if err := s.SetOptions("hunter22", opts); err == nil {
		t.Fatal("default without the option")
	}
	opts.SystemUnlock = true
	if err := s.SetOptions("hunter22", opts); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); !st.Options.PreferSystem {
		t.Fatalf("status %+v", st)
	}
}
