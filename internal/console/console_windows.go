package console

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// hangUpWait is how long a program gets to end by itself after its console closed.
const hangUpWait = 3 * time.Second

// winConsole runs a program in a pseudo console (ConPTY, Windows 10 1809 and later).
type winConsole struct {
	in, out *os.File // our ends: keyboard input and screen output
	process windows.Handle
	id      int

	mu     sync.Mutex
	pc     windows.Handle
	closed bool // the pseudo console is closed or closing

	exited chan struct{} // closed when the program ended and code is set
	code   int
}

// Start runs cmd in a new terminal. cmd itself is only read: cmd.Process stays nil, and its context is ignored.
func Start(cmd *exec.Cmd, cols, rows int) (_ Console, err error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	// CreateProcess would look for a bare name in the current folder first.
	if !filepath.IsAbs(cmd.Path) {
		return nil, fmt.Errorf("%s: not a full path", cmd.Path)
	}

	// The console reads inRead and writes outWrite; the others are ours.
	var inRead, inWrite, outRead, outWrite, pc windows.Handle
	fail := func(what string, err error) (Console, error) {
		if pc != 0 {
			windows.ClosePseudoConsole(pc)
		}
		for _, h := range []windows.Handle{inRead, inWrite, outRead, outWrite} {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
		}
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return fail("terminal input", err)
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		return fail("terminal output", err)
	}
	if err := windows.CreatePseudoConsole(coord(cols, rows), inRead, outWrite, 0, &pc); err != nil {
		return fail("pseudo console", err)
	}

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail("process attributes", err)
	}
	defer attrs.Delete()
	// The attribute's value is the handle itself, not a pointer to it.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&pc)), unsafe.Sizeof(pc)); err != nil {
		return fail("process attributes", err)
	}

	path, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return fail("program", err)
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return fail("arguments", err)
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return fail("folder", err)
		}
	}
	env, err := envBlock(cmd.Environ())
	if err != nil {
		return fail("environment", err)
	}

	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	// Empty standard handles, so the program takes the pseudo console's and not ones TuxShell was started with.
	si.Flags = windows.STARTF_USESTDHANDLES
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(path, line, nil, nil, false,
		windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT, env, dir, &si.StartupInfo, &pi); err != nil {
		return fail("run "+cmd.Path, err)
	}
	_ = windows.CloseHandle(pi.Thread)
	// The console has its own copies. Reading ends only when nobody holds the write end any more.
	_ = windows.CloseHandle(inRead)
	_ = windows.CloseHandle(outWrite)

	c := &winConsole{
		in:      os.NewFile(uintptr(inWrite), "terminal input"),
		out:     os.NewFile(uintptr(outRead), "terminal output"),
		process: pi.Process, id: int(pi.ProcessId), pc: pc, exited: make(chan struct{}), code: -1,
	}
	go c.watch()
	return c, nil
}

// watch waits for the program to end, then closes the console, which sends the rest of the output and ends Read.
func (c *winConsole) watch() {
	process := c.process // Close, which clears it, waits for exited
	if _, err := windows.WaitForSingleObject(process, windows.INFINITE); err == nil {
		var code uint32
		if windows.GetExitCodeProcess(process, &code) == nil {
			c.code = int(int32(code))
		}
	}
	close(c.exited)
	c.closeConsole()
}

// closeConsole closes the pseudo console once. Older Windows versions wait here until the output was read, so it must
// not run on the goroutine that reads.
func (c *winConsole) closeConsole() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	windows.ClosePseudoConsole(c.pc)
}

func (c *winConsole) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *winConsole) Write(p []byte) (int, error) { return c.in.Write(p) }

func (c *winConsole) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	return windows.ResizePseudoConsole(c.pc, coord(cols, rows))
}

func (c *winConsole) PID() int { return c.id }

func (c *winConsole) Wait() int {
	<-c.exited
	return c.code
}

func (c *winConsole) HangUp() error {
	go func() {
		c.closeConsole() // tells the programs in it that their window closed
		select {
		case <-c.exited:
		case <-time.After(hangUpWait):
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.process != 0 {
				_ = windows.TerminateProcess(c.process, 1)
			}
		}
	}()
	return nil
}

// foreground isn't known on Windows.
func (c *winConsole) Foreground() []string { return nil }

// Close frees what is left, after wait.
func (c *winConsole) Close() error {
	c.closeConsole()
	c.mu.Lock()
	_ = windows.CloseHandle(c.process)
	c.process = 0
	c.mu.Unlock()
	return errors.Join(c.in.Close(), c.out.Close())
}

func coord(cols, rows int) windows.Coord {
	const most = 1<<15 - 1
	return windows.Coord{X: int16(min(max(cols, 1), most)), Y: int16(min(max(rows, 1), most))}
}

// envBlock is env as CreateProcess takes it: each entry ends with a NUL, and one more ends the list.
func envBlock(env []string) (*uint16, error) {
	var block []uint16
	for _, kv := range env {
		for _, r := range kv {
			if r == 0 {
				return nil, windows.ERROR_INVALID_PARAMETER
			}
		}
		block = append(append(block, utf16.Encode([]rune(kv))...), 0)
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	block = append(block, 0)
	return &block[0], nil
}
