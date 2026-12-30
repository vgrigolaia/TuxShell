package hosts

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestSerialHost(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Only a name is needed, and nothing of an SSH host stays.
	h, err := st.Save(Host{Name: "core-switch", Protocol: "serial", Hostname: "10.0.0.1", User: "admin", ProxyJump: "bastion", PasswordRef: "op://a/b/c"})
	if err != nil {
		t.Fatal(err)
	}
	h, err = st.Get(h.ID)
	if err != nil || h.Serial != DefaultSerial() || h.Hostname+h.User+h.ProxyJump+h.PasswordRef != "" || h.Port != 0 {
		t.Fatalf("saved %+v, %v", h, err)
	}
	if got := h.Serial.String(); got != "USB · 9600 8N1" {
		t.Errorf("shown as %q", got)
	}
	h.Serial = Serial{Port: "com3", Baud: 115200, DataBits: 7, Parity: "even", StopBits: 2}
	if h, err = st.Save(h); err != nil || h.Serial.String() != "COM3 · 115200 7E2" {
		t.Fatalf("%+v, %v", h.Serial, err)
	}
	if got := ResolveJump("x", "core-switch", map[string]Host{"core-switch": h}); got != "core-switch" {
		t.Errorf("a serial console became a jump host: %q", got)
	}
	if _, err := Share(h).clean(); err == nil || !strings.Contains(err.Error(), "can't be shared") {
		t.Errorf("Share = %v", err)
	}
	// Back to SSH: the port goes away.
	h.Protocol, h.Hostname = "ssh", "10.0.0.1"
	if h, err = st.Save(h); err != nil || h.Serial != (Serial{}) || h.Port != 22 {
		t.Fatalf("%+v, %v", h, err)
	}
	// What an SSH host syncs must not change with this version, or every host would be sent again.
	if b, _ := json.Marshal(h); strings.Contains(string(b), "serial") {
		t.Errorf("an SSH host's JSON has serial options: %s", b)
	}
}

func TestSerialValidate(t *testing.T) {
	for port, ok := range map[string]bool{
		"": true, "/dev/ttyUSB0": true, "/dev/cu.usbserial-1410": true, "COM12": true, "/dev/serial/by-id/usb-FTDI_FT232R-if00-port0": true,
		"/dev/../etc/passwd": false, "/etc/passwd": false, "ttyUSB0": false, `\\.\COM3`: false, "/dev/tty USB0": false, "-x": false, "COM": false,
	} {
		h := Host{Name: "x", Protocol: "serial", Serial: Serial{Port: port}}
		h.Normalize()
		if err := h.Validate(); (err == nil) != ok {
			t.Errorf("port %q: %v", port, err)
		}
	}
	for _, s := range []Serial{{Baud: 1}, {Baud: 9_000_000}, {DataBits: 9}, {StopBits: 3}, {LineDelay: -1}, {LineDelay: 5001}} {
		h := Host{Name: "x", Protocol: "serial", Serial: s}
		h.Normalize()
		if h.Validate() == nil {
			t.Errorf("%+v was allowed", s)
		}
	}
}
