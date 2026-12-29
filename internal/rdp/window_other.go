//go:build !windows

package rdp

import "github.com/vgrigolaia/tuxshell/internal/hosts"

// systemClient is a remote desktop program that comes with the system.
func systemClient() (Client, bool) { return Client{}, false }

func openWindow(client Client, h hosts.Host, c Connection) (*window, error) {
	return startFreeRDP(client, h, c)
}

func windowError(log []string, err error) string { return explain(log, err) }
