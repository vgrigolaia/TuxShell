package applock

import (
	"strconv"

	"golang.org/x/sys/unix"
)

// bootID changes every time the computer starts (the boot time), so a session marker never outlives a restart.
func bootID() string {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return ""
	}
	return strconv.FormatInt(tv.Sec, 10) + "." + strconv.FormatInt(int64(tv.Usec), 10)
}
