package serial

import (
	"path/filepath"
	"regexp"
	"strings"
)

var usbName = regexp.MustCompile(`(?i)usb|slab|wch|repleo|uart|pl2303|ftdi`)

// ports lists the call-out devices ("cu."): the "tty." ones wait for a modem's signal.
func ports() ([]Port, error) {
	found, err := filepath.Glob("/dev/cu.*")
	var list []Port
	for _, path := range found {
		name := strings.TrimPrefix(path, "/dev/cu.")
		// macOS's own, with no console behind them.
		if strings.HasPrefix(name, "Bluetooth") || name == "debug-console" || name == "wlan-debug" {
			continue
		}
		list = append(list, Port{Path: path, USB: usbName.MatchString(name)})
	}
	return list, err
}
