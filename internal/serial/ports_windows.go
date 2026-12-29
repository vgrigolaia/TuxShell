package serial

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// ports reads the list Windows keeps of its serial devices: "\Device\VCP0" = "COM3".
func ports() ([]Port, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil // no port yet
	}
	if err != nil {
		return nil, err
	}
	defer key.Close()
	names, err := key.ReadValueNames(0)
	if err != nil {
		return nil, err
	}
	var list []Port
	for _, device := range names {
		if path, _, err := key.GetStringValue(device); err == nil && path != "" {
			// Built-in ports are \Device\Serial0, \Device\Serial1…
			list = append(list, Port{Path: path, USB: !strings.HasPrefix(device, `\Device\Serial`)})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].USB != list[j].USB {
			return list[i].USB
		}
		return list[i].Path < list[j].Path
	})
	return list, nil
}

func denied(path string) error {
	return fmt.Errorf("Windows doesn't let TuxShell use %s; another program may have it open", path)
}
