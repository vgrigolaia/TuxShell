//go:build !windows

package applock

// waitForScreen is only needed on Windows.
func waitForScreen() {}
