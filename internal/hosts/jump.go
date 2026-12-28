package hosts

import (
	"strconv"
	"strings"
)

// ResolveJump replaces hops that name a known SSH host (byName is keyed by
// lower-case name) with that host's address, keeping the host's own jump
// hosts in front, so plain ssh can follow them.
func ResolveJump(self, jump string, byName map[string]Host) string {
	return resolveJump(self, jump, []map[string]Host{byName}, 0)
}

// resolveJump looks each hop up in the maps in order. Hops of a host found in one map are only looked up in that map and
// the ones after it: a personal host's jump host is never replaced by a team's host of the same name.
func resolveJump(self, jump string, byName []map[string]Host, depth int) string {
	if jump == "" || depth > 4 {
		return jump
	}
	var hops []string
	for _, hop := range strings.Split(jump, ",") {
		hop = strings.TrimSpace(hop)
		b, rest := findHop(hop, byName)
		if rest == nil || strings.EqualFold(hop, self) {
			hops = append(hops, hop)
			continue
		}
		if inner := resolveJump(b.Name, b.ProxyJump, rest, depth+1); inner != "" {
			hops = append(hops, inner)
		}
		hops = append(hops, Address(b))
	}
	return strings.Join(hops, ",")
}

// findHop returns the first SSH host with that name, and the maps its own hops may be in (nil if there is no such host).
func findHop(name string, byName []map[string]Host) (Host, []map[string]Host) {
	for i, m := range byName {
		if b, ok := m[strings.ToLower(name)]; ok && b.Protocol != ProtocolRDP && (b.Hostname != "" || b.Alias != "") {
			return b, byName[i:]
		}
	}
	return Host{}, nil
}

// Address is [user@]host[:port] for ssh -J, with IPv6 in brackets.
func Address(h Host) string {
	host := h.Hostname
	if host == "" {
		host = h.Alias
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if h.User != "" {
		host = h.User + "@" + host
	}
	if h.Port != 0 && h.Port != 22 {
		host += ":" + strconv.Itoa(h.Port)
	}
	return host
}
