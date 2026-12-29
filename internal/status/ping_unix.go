//go:build !windows

package status

import "regexp"

var timeRe = regexp.MustCompile(`time[=<]([0-9.]+) ?ms`)

func pingArgs(host string) []string {
	return []string{"-c", "1", "-W", pingWait, "-n", "--", host}
}
