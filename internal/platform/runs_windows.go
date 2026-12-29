package platform

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// programExts are file types Windows runs when they're opened, or that make it connect to or load what they name (some
// are missing from Windows' own list).
var programExts = strings.Fields(`.appinstaller .application .appref-ms .appx .appxbundle .bat .chm .cmd .com .cpl .diagcab .exe .hta
	.img .inf .iso .jar .jnlp .js .jse .library-ms .lnk .msc .msi .msix .msixbundle .msp .mst .msu .pif .pl .ppkg .ps1 .ps1xml .psd1
	.psm1 .py .pyc .pyw .pyz .pyzw .rb .rdp .reg .scf .scr .search-ms .searchconnector-ms .settingcontent-ms .sh .theme .themepack
	.url .vb .vbe .vbs .vhd .vhdx .website .ws .wsb .wsc .wsf .wsh .xll`)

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
	cmd := exec.Command(SystemTool("notepad"), path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
