// Package platform holds what differs between Linux, macOS and Windows: where files
// live, how to show a file or folder in the desktop, and the session type.
package platform

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// AddToolDirs appends the platform's extra tool folders (Homebrew on macOS)
// to PATH, so ssh, op and FreeRDP are found when the app was started from
// the Dock with a minimal PATH.
func AddToolDirs() {
	path := filepath.SplitList(os.Getenv("PATH"))
	for _, dir := range toolDirs {
		if !slices.Contains(path, dir) {
			path = append(path, dir)
		}
	}
	_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
}

// Tilde writes path with ~ for the home folder, for showing in the app.
func Tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}
