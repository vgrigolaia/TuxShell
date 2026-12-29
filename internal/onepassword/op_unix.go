//go:build !windows

package onepassword

import (
	"os"
	"path/filepath"
)

// candidates are checked when op isn't on PATH, as happens for apps started
// from a desktop launcher or an AppImage.
var candidates = func() []string {
	list := []string{"/usr/bin/op", "/usr/local/bin/op", "/opt/homebrew/bin/op", "/opt/1Password/op"}
	if home, err := os.UserHomeDir(); err == nil {
		list = append(list, filepath.Join(home, ".local", "bin", "op"), filepath.Join(home, "bin", "op"))
	}
	return list
}
