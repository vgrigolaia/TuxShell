//go:build !windows

package serial

import (
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"syscall"
)

// denied explains how to get access: on Linux the ports belong to a group (dialout, or uucp on Arch).
func denied(path string) error {
	if runtime.GOOS == "linux" {
		if info, err := os.Stat(path); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Gid != 0 {
				if g, err := user.LookupGroupId(strconv.FormatUint(uint64(st.Gid), 10)); err == nil {
					return fmt.Errorf("your user may not use %s. Run: sudo usermod -aG %s $USER, then restart the computer", path, g.Name)
				}
			}
		}
	}
	return fmt.Errorf("your user may not use %s", path)
}
