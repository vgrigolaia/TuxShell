package serial

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// sysTTY is replaced in tests.
var sysTTY = "/sys/class/tty"

// ports reads the list from sysfs.
func ports() ([]Port, error) {
	entries, err := os.ReadDir(sysTTY)
	if err != nil {
		return nil, err
	}
	var list []Port
	for _, e := range entries {
		dir := filepath.Join(sysTTY, e.Name())
		dev, err := filepath.EvalSymlinks(filepath.Join(dir, "device"))
		if err != nil {
			continue // a virtual terminal
		}
		// The kernel always has a few ttyS; type 0 has no hardware behind it.
		if t, err := os.ReadFile(filepath.Join(dir, "type")); err == nil && strings.TrimSpace(string(t)) == "0" {
			continue
		}
		p := Port{Path: "/dev/" + e.Name()}
		// The USB device is a few folders above its port.
		for i := 0; i < 5 && !p.USB; i, dev = i+1, filepath.Dir(dev) {
			if _, err := os.Stat(filepath.Join(dev, "idVendor")); err == nil {
				p.USB = true
				name, _ := os.ReadFile(filepath.Join(dev, "product"))
				p.Name = strings.TrimSpace(string(name))
			}
		}
		list = append(list, p)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].USB && !list[j].USB })
	return list, nil
}
