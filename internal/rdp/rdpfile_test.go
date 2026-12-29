package rdp

import (
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func TestFile(t *testing.T) {
	r := hosts.DefaultRDP()
	r.Domain = "CORP"
	r.Folders = []hosts.Folder{{Name: "Data", Path: `d:\`}, {Name: "Projects", Path: `C:\Projects`}}
	r.HomeFolder = true
	r.Gateway = hosts.Gateway{Host: "gw.example.com", Port: 443, User: "other"}
	h := hosts.Host{Name: "win", User: "admin", Protocol: hosts.ProtocolRDP, RDP: r}
	text, note, err := File(h, Connection{Server: "10.0.0.5", Port: 3390, Password: "S3cret"}, "ABCD")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"full address:s:10.0.0.5:3390", `username:s:CORP\admin`, "password 51:b:ABCD", "authentication level:i:2",
		"screen mode id:i:1", "dynamic resolution:i:1", "redirectclipboard:i:1", `drivestoredirect:s:D:\;`,
		"redirectprinters:i:0", "redirectsmartcards:i:0", "audiomode:i:0", "audiocapturemode:i:0",
		"gatewayhostname:s:gw.example.com:443", "gatewayusagemethod:i:1", "promptcredentialonce:i:0",
	} {
		if !strings.Contains("\r\n"+text, "\r\n"+want+"\r\n") {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "S3cret") {
		t.Error("readable password")
	}
	if !strings.Contains(note, "Projects, home folder") || strings.Contains(note, "Data") {
		t.Errorf("note = %q", note)
	}

	h.RDP = hosts.DefaultRDP()
	h.RDP.RemoteApp = hosts.RemoteApp{Program: "||notepad"}
	text, note, err = File(h, Connection{Server: "fe80::1", Port: 3389}, "")
	if err != nil || note != "" {
		t.Fatal(note, err)
	}
	if !strings.Contains(text, "full address:s:[fe80::1]:3389\r\n") || !strings.Contains(text, "remoteapplicationprogram:s:||notepad\r\n") ||
		strings.Contains(text, "password") {
		t.Errorf("remote app:\n%s", text)
	}

	h.User = "a\r\ndrivestoredirect:s:*"
	if _, _, err := File(h, Connection{Server: "x", Port: 1}, ""); err == nil {
		t.Error("a line break got into the file")
	}
}

func TestFileName(t *testing.T) {
	if got := fileName(`a/b\c:"d" é.exe`); got != "TuxShell - a_b_c_d_ é_exe.rdp" {
		t.Errorf("fileName = %q", got)
	}
}
