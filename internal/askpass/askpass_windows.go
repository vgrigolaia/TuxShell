package askpass

import (
	"errors"
	"net"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// hideOrFail: never show a password being typed.
const hideOrFail = true

// restrict does nothing: the socket's folder (platform.PrivateDir) lets only this user in, and peer checks the caller.
func restrict(string) error { return nil }

// gone reports whether no running process has this id.
func gone(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	ev, err := windows.WaitForSingleObject(h, 0)
	return err == nil && ev == windows.WAIT_OBJECT_0
}

// getPeerPID is SIO_AF_UNIX_GETPEERPID (afunix.h).
const getPeerPID = 0x58000100

// peer returns the connecting process's PID, and false unless it runs as us.
func peer(conn *net.UnixConn) (int, bool) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, false
	}
	var pid, n uint32
	var ctlErr error
	if err := raw.Control(func(fd uintptr) {
		ctlErr = windows.WSAIoctl(windows.Handle(fd), getPeerPID, nil, 0, (*byte)(unsafe.Pointer(&pid)), uint32(unsafe.Sizeof(pid)), &n, nil, 0)
	}); err != nil || ctlErr != nil || pid == 0 {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return 0, false
	}
	defer func() { _ = token.Close() }()
	theirs, err := token.GetTokenUser()
	if err != nil {
		return 0, false
	}
	ours, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return 0, false
	}
	return int(pid), theirs.User.Sid.Equals(ours.User.Sid)
}

// parentPID returns a process's parent, or 0 if it can't. Windows keeps the number after the parent ended and may give
// it to a new process, so a "parent" younger than its child doesn't count.
func parentPID(pid int) int {
	if pid <= 0 {
		return 0
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID != uint32(pid) {
			continue
		}
		parent, child := started(e.ParentProcessID), started(e.ProcessID)
		if parent == 0 || child == 0 || parent > child {
			return 0
		}
		return int(e.ParentProcessID)
	}
	return 0
}

// started is when a running process began, or 0.
func started(pid uint32) int64 {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	return created.Nanoseconds()
}

// openTTY opens the console of the pane. TuxShell.exe is a windowed program, which starts without a console, so it
// joins the one of the ssh that ran it.
func openTTY() (in, out *os.File, err error) {
	const parent = ^uintptr(0) // ATTACH_PARENT_PROCESS
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if ok, _, err := attach.Call(parent); ok == 0 && !errors.Is(err, windows.ERROR_ACCESS_DENIED) { // denied: has one already
		return nil, nil, err
	}
	if out, err = os.OpenFile("CONOUT$", os.O_RDWR, 0); err != nil {
		return nil, nil, err
	}
	if in, err = os.OpenFile("CONIN$", os.O_RDWR, 0); err != nil {
		out.Close()
		return nil, nil, err
	}
	return in, out, nil
}

// lineInput prepares the console for typing a line, hidden unless echo is set, and returns a function that restores it.
// ssh may have set the console to pass on single keys, where a line would never end.
func lineInput(fd int, echo bool) (func(), error) {
	h := windows.Handle(fd)
	var old uint32
	if err := windows.GetConsoleMode(h, &old); err != nil {
		return nil, err
	}
	mode := old&^(windows.ENABLE_ECHO_INPUT|windows.ENABLE_VIRTUAL_TERMINAL_INPUT) | windows.ENABLE_LINE_INPUT | windows.ENABLE_PROCESSED_INPUT
	if echo {
		mode |= windows.ENABLE_ECHO_INPUT
	}
	if err := windows.SetConsoleMode(h, mode); err != nil {
		return nil, err
	}
	return func() { _ = windows.SetConsoleMode(h, old) }, nil
}
