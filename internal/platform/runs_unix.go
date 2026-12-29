//go:build !windows

package platform

// Runs reports whether opening a file with this name may run it instead of showing it. The desktops here don't do that.
func Runs(string) bool { return false }

// OpenText opens a file in the default app.
func OpenText(path string) error { return Open(path) }
