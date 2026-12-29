//go:build !windows

package platform

import (
	"fmt"
	"os/exec"
)

// Open shows path in the desktop's default app for it (a folder in the file
// manager). It doesn't wait for that app to close.
func Open(path string) error {
	cmd := exec.Command(opener, path)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't open %s: %w", path, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// SystemTool is the program to run for one that comes with the system.
func SystemTool(name string) string { return name }

// MarkDownloaded is only for Windows.
func MarkDownloaded(string) {}
