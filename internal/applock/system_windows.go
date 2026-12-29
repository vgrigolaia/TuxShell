package applock

import (
	"crypto/rand"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// thisRun stands in for the login when Windows doesn't tell it: TuxShell then asks at each start.
var thisRun = rand.Text()

// bootID changes with every login to Windows, and so with every restart. (Its boot time isn't enough: with fast startup,
// "Shut down" doesn't start a new one.)
func bootID() string {
	id, err := loginID()
	if err != nil {
		return thisRun
	}
	return id
}

// tokenStatistics is the start of TOKEN_STATISTICS.
type tokenStatistics struct {
	token, login windows.LUID
	_            [40]byte
}

// logonSession is the start of SECURITY_LOGON_SESSION_DATA.
type logonSession struct {
	size               uint32
	id                 windows.LUID
	user, domain, pkg  windows.NTUnicodeString
	logonType, session uint32
	sid                *windows.SID
	time               int64
}

// loginID names this login: its number, which starts over at a restart, and when it began.
func loginID() (string, error) {
	var st tokenStatistics
	var n uint32
	err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenStatistics, (*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &n)
	if err != nil {
		return "", err
	}
	dll := windows.NewLazySystemDLL("secur32.dll")
	var data *logonSession
	if r, _, _ := dll.NewProc("LsaGetLogonSessionData").Call(uintptr(unsafe.Pointer(&st.login)), uintptr(unsafe.Pointer(&data))); r != 0 || data == nil {
		return "", fmt.Errorf("LsaGetLogonSessionData: %#x", r)
	}
	defer func() { _, _, _ = dll.NewProc("LsaFreeReturnBuffer").Call(uintptr(unsafe.Pointer(data))) }()
	if data.time == 0 {
		return "", fmt.Errorf("no login time")
	}
	return fmt.Sprintf("%x-%x-%x", st.login.HighPart, st.login.LowPart, data.time), nil
}
