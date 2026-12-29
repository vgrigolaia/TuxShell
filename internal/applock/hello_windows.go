package applock

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Unlocking with Windows Hello (PIN, face or fingerprint) through Windows.Security.Credentials.UI.UserConsentVerifier.
// It is a WinRT class; the few calls it needs are made here directly, by their place in each interface's table.

var (
	combase           = windows.NewLazySystemDLL("combase.dll")
	procGetFactory    = combase.NewProc("RoGetActivationFactory")
	procCreateString  = combase.NewProc("WindowsCreateString")
	procDeleteString  = combase.NewProc("WindowsDeleteString")
	verifierStatics   = guid("{AF4F3F91-564C-4DDC-B8B5-973447627C65}") // IUserConsentVerifierStatics
	verifierInterop   = guid("{39E050C3-4E74-441A-8DC0-B81104DF949C}") // IUserConsentVerifierInterop
	verificationAsync = guid("{FD596FFD-2318-558F-9DBE-D21DF43764A5}") // IAsyncOperation<UserConsentVerificationResult>
	asyncInfo         = guid("{00000036-0000-0000-C000-000000000046}") // IAsyncInfo
)

// UserConsentVerifierAvailability and UserConsentVerificationResult.
const (
	helloAvailable = 0

	helloVerified         = 0
	helloNotPresent       = 1
	helloNotConfigured    = 2
	helloDisabledByPolicy = 3
	helloBusy             = 4
	helloRetriesExhausted = 5
	helloCanceled         = 6
)

func guid(s string) *windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return &g
}

// object is a COM object: a pointer to its table of functions.
type object struct{ table *[11]uintptr }

// call runs the function at place i of the object's table.
//
//go:uintptrescapes
func (o *object) call(i int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.table[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hresult(r)
}

func (o *object) release() { _ = o.call(2) }

func hresult(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("Windows error %#x", uint32(r))
	}
	return nil
}

// winString is an HSTRING; free it with procDeleteString.
func winString(s string) (uintptr, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	r, _, _ := procCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h, hresult(r)
}

// withVerifier runs f with the interface iid of UserConsentVerifier, on a thread set up for WinRT.
func withVerifier(iid *windows.GUID, f func(*object) error) error {
	if err := procGetFactory.Find(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// 1 (S_FALSE): already set up, which has to be undone too.
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err == nil || errors.Is(err, syscall.Errno(1)) {
		defer windows.CoUninitialize()
	}
	name, err := winString("Windows.Security.Credentials.UI.UserConsentVerifier")
	if err != nil {
		return err
	}
	defer func() { _, _, _ = procDeleteString.Call(name) }()
	var o *object
	r, _, _ := procGetFactory.Call(name, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&o)))
	if err := hresult(r); err != nil {
		return err
	}
	defer o.release()
	return f(o)
}

// result waits for an IAsyncOperation and returns its value.
func result(ctx context.Context, op *object) (int32, error) {
	var info *object
	if err := op.call(0, uintptr(unsafe.Pointer(asyncInfo)), uintptr(unsafe.Pointer(&info))); err != nil {
		return 0, err
	}
	defer info.release()
	for {
		var state int32 // 0 started, 1 completed, 2 canceled, 3 error
		if err := info.call(7, uintptr(unsafe.Pointer(&state))); err != nil {
			return 0, err
		}
		if state != 0 {
			break
		}
		select {
		case <-ctx.Done():
			_ = info.call(9) // Cancel
			return 0, ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
	var v int32 = -1
	err := op.call(8, uintptr(unsafe.Pointer(&v))) // GetResults; an error if it failed or was canceled
	return v, err
}

// systemUnlockKind: Windows Hello, if it's set up for this user.
func systemUnlockKind() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second) // TuxShell's start waits for this
	defer cancel()
	v, err := helloAvailability(ctx)
	if err != nil || v != helloAvailable {
		return ""
	}
	return SystemHello
}

func helloAvailability(ctx context.Context) (v int32, err error) {
	err = withVerifier(verifierStatics, func(o *object) error {
		var op *object
		if err := o.call(6, uintptr(unsafe.Pointer(&op))); err != nil { // CheckAvailabilityAsync
			return err
		}
		defer op.release()
		v, err = result(ctx, op)
		return err
	})
	return v, err
}

func systemAuth(ctx context.Context) error {
	window := ourWindow()
	if window == 0 {
		return errors.New("couldn't ask Windows Hello; use the app lock password")
	}
	v := int32(-1)
	err := withVerifier(verifierInterop, func(o *object) error {
		text, err := winString("Unlock TuxShell")
		if err != nil {
			return err
		}
		defer func() { _, _, _ = procDeleteString.Call(text) }()
		var op *object
		// RequestVerificationForWindowAsync
		if err := o.call(6, uintptr(window), text, uintptr(unsafe.Pointer(verificationAsync)), uintptr(unsafe.Pointer(&op))); err != nil {
			return err
		}
		defer op.release()
		v, err = result(ctx, op)
		return err
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return errSystemCancelled // nobody answered
	}
	if err != nil {
		return errors.New("couldn't ask Windows Hello; use the app lock password")
	}
	return helloAnswer(v)
}

// helloAnswer is nil only for a confirmed user.
func helloAnswer(v int32) error {
	switch v {
	case helloVerified:
		return nil
	case helloCanceled:
		return errSystemCancelled
	case helloNotPresent, helloNotConfigured, helloDisabledByPolicy:
		return errors.New("Windows Hello isn't set up; use the app lock password")
	case helloBusy:
		return errors.New("Windows Hello is busy; try again")
	case helloRetriesExhausted:
		return errors.New("too many tries with Windows Hello; use the app lock password")
	default:
		return errors.New("Windows Hello didn't confirm it's you")
	}
}

// ourWindow is the TuxShell window that Windows Hello's box belongs to: the one in use, else any that is shown.
func ourWindow() windows.HWND {
	ours := func(w windows.HWND) bool {
		var pid uint32
		_, err := windows.GetWindowThreadProcessId(w, &pid)
		return err == nil && pid == windows.GetCurrentProcessId() && windows.IsWindowVisible(w)
	}
	if w := windows.GetForegroundWindow(); w != 0 && ours(w) {
		return w
	}
	enumMu.Lock()
	defer enumMu.Unlock()
	enumOurs, enumFound = ours, 0
	_ = windows.EnumWindows(enumWindow(), nil) // an error only says that it stopped early
	return enumFound
}

// Go can make only a limited number of functions that Windows calls, and never frees them, so there is one.
var (
	enumMu     sync.Mutex
	enumOurs   func(windows.HWND) bool
	enumFound  windows.HWND
	enumWindow = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(w windows.HWND, _ uintptr) uintptr {
			if enumOurs(w) {
				enumFound = w
				return 0 // stop
			}
			return 1
		})
	})
)
