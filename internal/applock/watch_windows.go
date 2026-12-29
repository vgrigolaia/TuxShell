package applock

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows tells windows, not programs, that the screen locks or the computer sleeps, so TuxShell has one for it that is
// never shown. (It can't be a message-only window: those aren't told about sleep.)

const (
	wmClose          = 0x0010
	wmQuit           = 0x0012
	wmPowerBroadcast = 0x0218
	wmSessionChange  = 0x02B1

	pbtSuspend = 4

	sessionConsoleDisconnect = 2 // another user was switched to
	sessionRemoteDisconnect  = 4
	sessionLock              = 7
	sessionUnlock            = 8

	exToolWindow = 0x80 // not in the taskbar or Alt+Tab
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	procDefWindowProc   = user32.NewProc("DefWindowProcW")
	procRegisterClass   = user32.NewProc("RegisterClassExW")
	procCreateWindow    = user32.NewProc("CreateWindowExW")
	procDestroyWindow   = user32.NewProc("DestroyWindow")
	procGetMessage      = user32.NewProc("GetMessageW")
	procDispatchMessage = user32.NewProc("DispatchMessageW")
	procPostThreadMsg   = user32.NewProc("PostThreadMessageW")
	wtsapi32            = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSRegister     = wtsapi32.NewProc("WTSRegisterSessionNotification")
	procWTSUnregister   = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
	watchClass          = windows.StringToUTF16Ptr("TuxShellWatch")
	registerWatchClass  = sync.OnceFunc(registerClass)
	screenMu            sync.Mutex
	screenOnLock        func()
	screenLocked        atomic.Bool
	watchWindow         atomic.Uintptr
)

// windowClass is WNDCLASSEXW.
type windowClass struct {
	size, style              uint32
	proc                     uintptr
	classExtra, windowExtra  int32
	instance                 windows.Handle
	icon, cursor, background uintptr
	menu, name               *uint16
	smallIcon                uintptr
}

// message is MSG.
type message struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

func registerClass() {
	c := windowClass{proc: windows.NewCallback(watchProc), name: watchClass}
	c.size = uint32(unsafe.Sizeof(c))
	_ = windows.GetModuleHandleEx(0, nil, &c.instance)
	_, _, _ = procRegisterClass.Call(uintptr(unsafe.Pointer(&c)))
}

func watchProc(window, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmSessionChange:
		switch wParam {
		case sessionLock:
			screenLocked.Store(true)
		case sessionUnlock:
			screenLocked.Store(false)
		}
	case wmClose:
		return 0 // only the end of watchScreen closes it
	}
	if away(uint32(msg), wParam) {
		screenMu.Lock()
		f := screenOnLock
		screenMu.Unlock()
		if f != nil {
			go f() // Windows waits for this function before it sleeps
		}
	}
	r, _, _ := procDefWindowProc.Call(window, msg, wParam, lParam)
	return r
}

// away tells the messages that mean "lock now" from the ones that mean "unlocked" or "woke up".
func away(msg uint32, wParam uintptr) bool {
	switch msg {
	case wmPowerBroadcast:
		return wParam == pbtSuspend
	case wmSessionChange:
		return wParam == sessionLock || wParam == sessionConsoleDisconnect || wParam == sessionRemoteDisconnect
	}
	return false
}

// watchScreen calls onLock when the screen locks, before the computer sleeps, and when another user is switched to or a
// remote desktop session to this computer is left, until ctx ends.
func watchScreen(ctx context.Context, onLock func()) {
	runtime.LockOSThread() // the window belongs to this thread
	defer runtime.UnlockOSThread()
	screenMu.Lock()
	screenOnLock = onLock
	screenMu.Unlock()
	defer func() {
		screenMu.Lock()
		screenOnLock = nil
		screenMu.Unlock()
	}()

	registerWatchClass()
	window, _, _ := procCreateWindow.Call(exToolWindow, uintptr(unsafe.Pointer(watchClass)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if window == 0 {
		<-ctx.Done()
		return
	}
	defer func() { _, _, _ = procDestroyWindow.Call(window) }()
	// Fails while Windows' session service is still starting, right after a login.
	for range 10 {
		if ok, _, _ := procWTSRegister.Call(window, 0); ok != 0 {
			defer func() { _, _, _ = procWTSUnregister.Call(window) }()
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	watchWindow.Store(window)
	defer watchWindow.Store(0)

	thread := windows.GetCurrentThreadId()
	stop := context.AfterFunc(ctx, func() { _, _, _ = procPostThreadMsg.Call(uintptr(thread), wmQuit, 0, 0) })
	defer stop()
	var m message
	for {
		// 0 is wmQuit, -1 an error.
		if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			break
		}
		_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	<-ctx.Done()
}

// waitForScreen returns once Windows is unlocked, so its question isn't asked behind the lock screen.
func waitForScreen() {
	for screenLocked.Load() {
		time.Sleep(200 * time.Millisecond)
	}
}
