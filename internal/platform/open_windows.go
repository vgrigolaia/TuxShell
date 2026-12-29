package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemDir is C:\Windows\System32.
var systemDir = func() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	return dir
}()

// SystemTool is the program to run for one that comes with Windows, whatever else PATH has under that name.
func SystemTool(name string) string { return filepath.Join(systemDir, name+".exe") }

// MarkDownloaded gives a file that came from another computer the mark browsers give to downloads, so Windows warns
// before running it and Office opens it in Protected View. Disks that can't keep the mark (FAT) go without.
func MarkDownloaded(path string) {
	f, err := os.OpenFile(path+":Zone.Identifier", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString("[ZoneTransfer]\r\nZoneId=3\r\n") // the internet; not which server
	_ = f.Close()
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size, mask              uint32
	window                  windows.Handle
	verb, file, params, dir *uint16
	show                    int32
	instApp, idList         uintptr
	class                   *uint16
	classKey                uintptr
	hotKey                  uint32
	icon, process           uintptr
}

const seeMaskNoAsync = 0x100 // finish before returning: this thread has no message loop

// Open shows path in the desktop's default app for it (a folder in Explorer). It doesn't wait for that app to close.
// The path goes to Windows as it is; explorer.exe would read commas in it as options.
func Open(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("couldn't open %s: %w", path, err)
	}
	if !info.IsDir() && filepath.Ext(path) == "" {
		// Windows has no app for it, and could take a program with the same name next to it (setup, setup.exe).
		return OpenText(path)
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		// 1: already set up on this thread, which counts too.
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || errors.Is(err, syscall.Errno(1)) {
			defer windows.CoUninitialize()
		}
		x := shellExecuteInfo{mask: seeMaskNoAsync, file: file, show: windows.SW_SHOWNORMAL}
		x.size = uint32(unsafe.Sizeof(x))
		r, _, err := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&x)))
		if r != 0 {
			err = nil
		}
		done <- err
	}()
	if err := <-done; err != nil {
		return fmt.Errorf("couldn't open %s: %w", path, err)
	}
	return nil
}
