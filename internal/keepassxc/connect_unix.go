//go:build !windows

package keepassxc

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
)

// socketPaths lists where KeePassXC listens: since 2.7 under app/ in the
// runtime folder (also for its Flatpak), before that in the runtime folder,
// and in the temp folder without one (and on macOS).
func socketPaths() []string {
	var paths []string
	if runtime.GOOS == "linux" {
		if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
			paths = append(paths,
				filepath.Join(dir, "app", "org.keepassxc.KeePassXC", socketName),
				filepath.Join(dir, socketName))
		}
	}
	return append(paths, filepath.Join(os.TempDir(), socketName))
}

// connect opens KeePassXC's socket, or returns nil.
func connect(ctx context.Context) stream {
	var d net.Dialer
	for _, p := range socketPaths() {
		if c, err := d.DialContext(ctx, "unix", p); err == nil {
			return c
		}
	}
	return nil
}
