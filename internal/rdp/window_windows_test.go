package rdp

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func TestSystemClient(t *testing.T) {
	c, ok := systemClient()
	if !ok {
		t.Skip("this Windows has no Remote Desktop Connection")
	}
	if c.Kind != "mstsc" {
		t.Errorf("client = %+v", c)
	}
}

// The file mstsc gets holds the password only as this Windows user can decrypt it, and is gone afterwards.
func TestOpenWindow(t *testing.T) {
	h := hosts.Host{Name: `a/b:c`, Hostname: "10.0.0.5", User: "admin", Protocol: hosts.ProtocolRDP, RDP: hosts.DefaultRDP()}
	// A program that only gets the file's name and ends.
	dir, _ := windows.GetSystemDirectory()
	const password = "S3cret pass ü" // gitleaks:allow
	w, err := openWindow(Client{Path: filepath.Join(dir, "findstr.exe")}, h, Connection{Server: "10.0.0.5", Port: 3389, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	file := w.cmd.Args[1]
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	_ = w.cmd.Wait()
	w.clean()
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Errorf("left behind: %v", err)
	}
	if bytes.Contains(data, utf16LE("S3cret")) || bytes.Contains(data, []byte("S3cret")) {
		t.Fatal("readable password in the file")
	}
	m := regexp.MustCompile(`password 51:b:([0-9A-F]+)`).FindSubmatch(bytes.ReplaceAll(data[2:], []byte{0}, nil))
	if m == nil {
		t.Fatal("no password in the file")
	}
	blob, _ := hex.DecodeString(string(m[1]))
	in := windows.DataBlob{Size: uint32(len(blob)), Data: unsafe.SliceData(blob)}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		t.Fatal(err)
	}
	if got := unsafe.Slice(out.Data, out.Size); !bytes.Equal(got, utf16LE(password)) {
		t.Errorf("password = %q", got)
	}
}
