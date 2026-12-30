package terminal

import (
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/console"
)

// fakePort echoes what is written to it.
type fakePort struct {
	*io.PipeReader
	w      *io.PipeWriter
	breaks atomic.Int32
}

func (p *fakePort) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *fakePort) Close() error                { return p.w.Close() }
func (p *fakePort) HangUp() error               { return p.w.Close() }
func (p *fakePort) Resize(int, int) error       { return nil }
func (p *fakePort) PID() int                    { return 0 }
func (p *fakePort) Wait() int                   { return 0 }
func (p *fakePort) Foreground() []string        { return nil }
func (p *fakePort) Break() error                { p.breaks.Add(1); return nil }

func TestSerialSession(t *testing.T) {
	rec := newRecorder()
	hist := &fakeHistory{codes: make(chan int, 1)}
	svc := NewService(rec.emit, nil, nil)
	r, w := io.Pipe()
	port := &fakePort{PipeReader: r, w: w}
	SetSerial(svc, func(id int64) (console.Console, error) {
		if id == 2 {
			return nil, errors.New("COM9 isn't plugged in")
		}
		return port, nil
	})
	SetHistory(svc, hist)

	if _, err := svc.StartHost(2, 80, 24); err == nil || !strings.Contains(err.Error(), "COM9") {
		t.Fatalf("a port that can't be opened: %v", err)
	}
	id, err := svc.StartHost(1, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Write(id, "enable\r"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendBreak(id); err != nil || port.breaks.Load() != 1 {
		t.Fatalf("break: %v, sent %d", err, port.breaks.Load())
	}
	if err := svc.Close(id); err != nil {
		t.Fatal(err)
	}
	if ev := rec.waitExit(t); ev.Code != 0 {
		t.Errorf("exit code = %d", ev.Code)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if out := rec.output.String(); out != "enable\r" {
		t.Errorf("output = %q", out)
	}
}
