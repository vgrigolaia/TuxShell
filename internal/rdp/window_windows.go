package rdp

import (
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// systemClient is Remote Desktop Connection, which comes with Windows.
func systemClient() (Client, bool) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return Client{}, false
	}
	path := filepath.Join(dir, "mstsc.exe")
	if _, err := os.Stat(path); err != nil {
		return Client{}, false
	}
	return Client{Path: path, Kind: "mstsc"}, true
}

// openWindow starts mstsc with an .rdp file in a folder only this user can open, removed when the window closes. The
// password in it is encrypted for this Windows user, so it is never on a command line or readable in the file.
func openWindow(client Client, h hosts.Host, c Connection) (*window, error) {
	password := ""
	if c.Password != "" {
		b, err := protect(utf16LE(c.Password))
		if err != nil {
			return nil, err
		}
		password = strings.ToUpper(hex.EncodeToString(b))
	}
	text, note, err := File(h, c, password)
	if err != nil {
		return nil, err
	}
	private, err := platform.PrivateDir()
	if err != nil {
		return nil, err
	}
	removeOld(private)
	dir, err := os.MkdirTemp(private, "rdp-")
	if err != nil {
		return nil, err
	}
	clean := func() { _ = os.RemoveAll(dir) }
	file := filepath.Join(dir, fileName(h.Name))
	if err := os.WriteFile(file, append([]byte{0xff, 0xfe}, utf16LE(text)...), 0o600); err != nil {
		clean()
		return nil, err
	}
	cmd := exec.Command(client.Path, file)
	if err := cmd.Start(); err != nil {
		clean()
		return nil, err
	}
	return &window{cmd: cmd, out: strings.NewReader(""), note: note, clean: clean}, nil
}

// removeOld deletes what a TuxShell that crashed left. mstsc reads its file when it starts.
func removeOld(private string) {
	old, _ := filepath.Glob(filepath.Join(private, "rdp-*"))
	for _, dir := range old {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() && time.Since(info.ModTime()) > time.Hour {
			_ = os.RemoveAll(dir)
		}
	}
}

// protect encrypts data so that only this Windows user can read it (DPAPI).
func protect(data []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(data)), Data: unsafe.SliceData(data)}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// utf16LE is s as Windows programs keep text.
func utf16LE(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

// windowError is "": mstsc shows its own messages, and its exit code says nothing about them.
func windowError([]string, error) string { return "" }
