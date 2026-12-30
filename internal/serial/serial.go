// Package serial opens serial consoles: the port a switch, router or board is plugged into.
package serial

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial"

	"github.com/vgrigolaia/tuxshell/internal/console"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// Port is a serial port of this computer.
type Port struct {
	// Path is what opens it: "/dev/ttyUSB0", "/dev/cu.usbserial-1410", "COM3".
	Path string `json:"path"`
	// Name is the adapter's own name, or "".
	Name string `json:"name"`
	// USB is true for an adapter that is plugged in, false for a port built into the computer.
	USB bool `json:"usb"`
}

// Service is bound to the frontend.
type Service struct{}

// Ports lists this computer's serial ports, without opening any: that could disturb a session another program has.
func (*Service) Ports() ([]Port, error) {
	list, err := ports()
	if list == nil {
		list = []Port{}
	}
	return list, err
}

// busyWait is how long Open waits for a port that is in use, which it is for a moment when a tab reconnects.
const busyWait = 1500 * time.Millisecond

// breakTime is how long a break signal lasts. Devices look for a quarter of a second or more.
const breakTime = 400 * time.Millisecond

// stuckWait is how long closing waits for a write or a break signal to finish.
const stuckWait = 600 * time.Millisecond

// Open opens h's port as a terminal.
func Open(h hosts.Serial) (console.Console, error) {
	path := h.Port
	if path == "" {
		list, err := ports()
		if err != nil {
			return nil, err
		}
		if path, err = onlyUSB(list); err != nil {
			return nil, err
		}
	}
	if windows := runtime.GOOS == "windows"; windows != strings.HasPrefix(path, "COM") {
		return nil, fmt.Errorf("%s isn't a port of this computer. Choose another one in the host's settings", path)
	}
	mode := &serial.Mode{BaudRate: h.Baud, DataBits: h.DataBits, Parity: serial.NoParity, StopBits: serial.OneStopBit}
	switch h.Parity {
	case "odd":
		mode.Parity = serial.OddParity
	case "even":
		mode.Parity = serial.EvenParity
	}
	if h.StopBits == 2 {
		mode.StopBits = serial.TwoStopBits
	}
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		p, err := serial.Open(path, mode)
		if err == nil {
			h.Port = path
			// Devices say nothing until a key arrives, which looks like a dead cable.
			hello := "Connected to " + h.String() + ". Press Enter if nothing shows.\r\n"
			con := &port{Port: p, path: path, own: []byte(hello), pause: time.Duration(h.LineDelay) * time.Millisecond,
				wake: make(chan struct{}, 1), end: make(chan struct{}), sent: make(chan struct{})}
			go con.send()
			return con, nil
		}
		if !hasCode(err, serial.PortBusy) || time.Since(start) > busyWait {
			return nil, explain(path, err)
		}
	}
}

// onlyUSB picks the port of a host that names none.
func onlyUSB(list []Port) (string, error) {
	var usb []string
	for _, p := range list {
		if p.USB {
			usb = append(usb, p.Path)
		}
	}
	switch len(usb) {
	case 0:
		return "", errors.New("no USB serial adapter is plugged in. Plug in the console cable, or choose a port in the host's settings")
	case 1:
		return usb[0], nil
	}
	return "", fmt.Errorf("several serial adapters are plugged in (%s). Choose one in the host's settings", strings.Join(usb, ", "))
}

func hasCode(err error, code serial.PortErrorCode) bool {
	var p *serial.PortError
	return errors.As(err, &p) && p.Code() == code
}

func explain(path string, err error) error {
	switch {
	case hasCode(err, serial.PortBusy):
		return fmt.Errorf("%s is in use by another program or tab", path)
	case hasCode(err, serial.PermissionDenied), errors.Is(err, fs.ErrPermission):
		return denied(path)
	case hasCode(err, serial.PortNotFound), errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s isn't there. Is the adapter plugged in?", path)
	}
	return fmt.Errorf("%s can't be opened with these settings: %w", path, err)
}

// port is an open serial port as a console.Console.
type port struct {
	serial.Port
	path string
	// mu keeps the port open while something is sent: a closed one's file number may already belong to another file.
	mu     sync.RWMutex
	hungUp atomic.Bool
	lost   atomic.Bool
	closed sync.Once
	// own is text of ours that Read returns first: at the start, and after the port was lost.
	own []byte

	// queue is what send still has to write; wake tells it there is more.
	queueMu sync.Mutex
	queue   []byte
	wake    chan struct{}
	// pause is how long to wait after each pasted line.
	pause time.Duration
	// end is closed when the port is; sent once send has ended.
	end, sent chan struct{}
}

var errClosed = errors.New("the serial port is closed")

// Read says in the terminal why the session ended when the port went away by itself.
func (p *port) Read(b []byte) (int, error) {
	for len(p.own) == 0 {
		if p.lost.Load() {
			return 0, errClosed
		}
		n, err := p.Port.Read(b)
		if n > 0 {
			return n, nil
		}
		if err == nil {
			continue
		}
		if p.hungUp.Load() {
			return 0, errClosed
		}
		p.own = []byte("\r\n" + p.path + " is gone. Was the adapter unplugged?\r\n")
		p.lost.Store(true)
	}
	n := copy(b, p.own)
	p.own = p.own[n:]
	return n, nil
}

// Write queues b and returns at once, so Ctrl+C can still stop a long paste: it drops what wasn't sent.
func (p *port) Write(b []byte) (int, error) {
	if p.hungUp.Load() || p.lost.Load() {
		return 0, errClosed
	}
	p.queueMu.Lock()
	if i := bytes.LastIndexByte(b, ctrlC); i >= 0 {
		p.queue = append([]byte(nil), b[i:]...)
		_ = p.reset()
	} else {
		p.queue = append(p.queue, b...)
	}
	p.queueMu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default: // send has yet to look at the queue
	}
	return len(b), nil
}

const ctrlC = 3

// reset drops what the computer still holds for the port.
func (p *port) reset() error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.hungUp.Load() {
		return errClosed
	}
	return p.Port.ResetOutputBuffer()
}

// send writes the queue until the port is closed, with a pause after each line that has more behind it.
func (p *port) send() {
	defer close(p.sent)
	for {
		part, more := p.next()
		if len(part) == 0 {
			select {
			case <-p.wake:
				continue
			case <-p.end:
				return
			}
		}
		for len(part) > 0 {
			n, err := p.writePart(part)
			if err != nil {
				return // Read tells why
			}
			part = part[n:]
			if len(part) == 0 && more && p.pause > 0 {
				select {
				case <-time.After(p.pause):
				case <-p.end:
					return
				}
			}
		}
	}
}

// next takes up to a line from the queue, in small parts so closing the tab doesn't wait for a long one. more is true
// when the part ends a line and another one follows.
func (p *port) next() (part []byte, more bool) {
	p.queueMu.Lock()
	defer p.queueMu.Unlock()
	n := min(len(p.queue), 256)
	line := false
	if i := bytes.IndexAny(p.queue[:n], "\r\n"); i >= 0 {
		n, line = i+1, true
		if p.queue[i] == '\r' && n < len(p.queue) && p.queue[n] == '\n' {
			n++
		}
	}
	part, p.queue = p.queue[:n:n], p.queue[n:]
	return part, line && len(p.queue) > 0
}

func (p *port) writePart(b []byte) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.hungUp.Load() {
		return 0, errClosed
	}
	return p.Port.Write(b)
}

// Break sends a break signal.
func (p *port) Break() error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.hungUp.Load() {
		return errClosed
	}
	return p.Port.Break(breakTime)
}

// HangUp closes the port, without waiting for what is being sent.
func (p *port) HangUp() error {
	p.hungUp.Store(true)
	go p.close()
	return nil
}

func (p *port) Close() error {
	p.hungUp.Store(true)
	p.close()
	return nil
}

func (p *port) close() {
	p.closed.Do(func() {
		close(p.end)
		for end := time.Now().Add(stuckWait); ; time.Sleep(10 * time.Millisecond) {
			// Drop what wasn't sent: macOS doesn't close a port before a waiting write ends and its output is gone,
			// which is never when the device stopped reading.
			locked := p.mu.TryLock()
			_ = p.Port.ResetOutputBuffer()
			if locked {
				defer p.mu.Unlock()
				break
			}
			// A write the device doesn't take any more would never end. It already has the port, so closing it is safe.
			if time.Now().After(end) {
				break
			}
		}
		_ = p.Port.Close()
	})
}

// Wait returns 0 when the tab was closed and 255, as ssh does, when the connection was lost.
func (p *port) Wait() int {
	if p.lost.Load() {
		return 255
	}
	return 0
}

// A serial line has no size and no program on this computer.
func (p *port) Resize(int, int) error { return nil }
func (p *port) PID() int              { return 0 }
func (p *port) Foreground() []string  { return nil }
