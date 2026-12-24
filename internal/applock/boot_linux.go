package applock

import (
	"os"
	"strings"
)

// bootID changes every time the computer starts, so a session marker never outlives a restart.
func bootID() string {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}
