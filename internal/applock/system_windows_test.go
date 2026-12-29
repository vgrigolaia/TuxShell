package applock

import (
	"context"
	"errors"
	"testing"
	"time"
	"unsafe"
)

func TestLoginID(t *testing.T) {
	a, err := loginID()
	if err != nil || a == "" {
		t.Fatalf("login %q, %v", a, err)
	}
	if b := bootID(); b != a {
		t.Fatalf("changed within one login: %q, %q", a, b)
	}
	if n := unsafe.Sizeof(tokenStatistics{}); n != 56 {
		t.Fatalf("tokenStatistics is %d bytes, Windows' is 56", n)
	}
}

func TestWatchScreen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	locks, ended := make(chan struct{}, 8), make(chan struct{})
	go func() { watchScreen(ctx, func() { locks <- struct{}{} }); close(ended) }()
	for i := 0; watchWindow.Load() == 0; i++ {
		if i > 200 {
			t.Fatal("no window")
		}
		time.Sleep(100 * time.Millisecond)
	}
	send := func(msg, wParam uintptr) {
		_, _, _ = user32.NewProc("SendMessageW").Call(watchWindow.Load(), msg, wParam, 0)
	}
	for _, c := range []struct {
		name        string
		msg, wParam uintptr
		want        bool
	}{
		{"lock", wmSessionChange, sessionLock, true},
		{"unlock", wmSessionChange, sessionUnlock, false},
		{"switch user", wmSessionChange, sessionConsoleDisconnect, true},
		{"leave remote desktop", wmSessionChange, sessionRemoteDisconnect, true},
		{"back", wmSessionChange, 1, false},
		{"sleep", wmPowerBroadcast, pbtSuspend, true},
		{"wake", wmPowerBroadcast, 7, false},
		{"close", wmClose, 0, false},
	} {
		send(c.msg, c.wParam)
		if c.name == "lock" && !screenLocked.Load() || c.name == "unlock" && screenLocked.Load() {
			t.Errorf("%s: screenLocked %v", c.name, screenLocked.Load())
		}
		got := false
		wait := 300 * time.Millisecond
		if c.want {
			wait = 5 * time.Second
		}
		select {
		case <-locks:
			got = true
		case <-time.After(wait):
		}
		if got != c.want {
			t.Errorf("%s: locked %v", c.name, got)
		}
	}
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("still watching")
	}
}

// Whatever this computer has set up, asking whether Windows Hello is there must work (no box is shown).
func TestHelloAvailability(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	v, err := helloAvailability(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v < 0 || v > 4 {
		t.Fatalf("availability %d", v)
	}
	t.Logf("availability %d", v)
}

func TestHelloAnswer(t *testing.T) {
	for v := int32(-1); v < 10; v++ {
		if err := helloAnswer(v); (err == nil) != (v == 0) {
			t.Errorf("answer %d: %v", v, err)
		}
	}
	if !errors.Is(helloAnswer(helloCanceled), errSystemCancelled) {
		t.Error("cancel is shown as an error")
	}
}
