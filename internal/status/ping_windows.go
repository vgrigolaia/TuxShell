package status

import "regexp"

// Windows translates ping's text, sometimes the unit too ("Zeit=12ms TTL=54", "temps<1 ms TTL=54"); IPv6 replies have
// no TTL. "Destination host unreachable", which ping counts as a success, has no time at all.
var timeRe = regexp.MustCompile(`[=<]([0-9]+) ?(?:ms|[^\s=<]+ TTL=)`)

// pingArgs sends one echo request and waits 2 seconds (in milliseconds) for the reply. ping has no "--"; validTarget
// refuses names that start with "-".
func pingArgs(host string) []string { return []string{"-n", "1", "-w", "2000", host} }
