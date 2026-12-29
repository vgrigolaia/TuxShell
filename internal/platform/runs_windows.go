package platform

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// programExts are file types Windows runs when they're opened (some are missing from Windows' own list).
var programExts = strings.Fields(`.appref-ms .application .bat .chm .cmd .com .cpl .exe .hta .inf .jar .js .jse .lnk .msc .msi .msix
	.msp .mst .pif .ps1 .psm1 .py .pyw .reg .scf .scr .settingcontent-ms .sh .url .vb .vbe .vbs .ws .wsc .wsf .wsh`)

// Runs reports whether opening a file with this name may run it instead of showing it.
func Runs(name string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimRight(name, ". ")))
	if ext == "" {
		return false
	}
	if slices.Contains(programExts, ext) {
		return true
	}
	p, err := windows.UTF16PtrFromString(ext)
	if err != nil {
		return true
	}
	dangerous := windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocIsDangerous")
	if dangerous.Find() != nil {
		return false
	}
	r, _, _ := dangerous.Call(uintptr(unsafe.Pointer(p)))
	return r != 0
}

// OpenText opens a file in Notepad.
func OpenText(path string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(dir, "notepad.exe"), path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
