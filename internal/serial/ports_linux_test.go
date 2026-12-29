package serial

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPortsFromSysfs(t *testing.T) {
	root := t.TempDir()
	put := func(p, data string) {
		p = filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(tty, dev string) {
		if err := os.MkdirAll(filepath.Join(root, dev), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, dev), filepath.Join(root, "tty", tty, "device")); err != nil {
			t.Fatal(err)
		}
	}
	put("tty/tty1/dev", "4:1") // a virtual terminal
	put("tty/ttyS0/type", "0\n")
	link("ttyS0", "devices/serial8250/0")
	put("tty/ttyS4/type", "4\n")
	link("ttyS4", "devices/pci/uart")
	put("tty/ttyUSB0/dev", "188:0")
	link("ttyUSB0", "devices/usb3/3-1/3-1:1.0/ttyUSB0")
	put("devices/usb3/3-1/idVendor", "0403\n")
	put("devices/usb3/3-1/product", "FT232R USB UART\n")

	old := sysTTY
	sysTTY = filepath.Join(root, "tty")
	defer func() { sysTTY = old }()
	got, err := ports()
	want := []Port{{Path: "/dev/ttyUSB0", Name: "FT232R USB UART", USB: true}, {Path: "/dev/ttyS4"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ports = %+v, %v; want %+v", got, err, want)
	}
}
