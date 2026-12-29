package sshcmd

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// EnvJumpLog names the file a terminal session's jump host ssh writes its
// errors to (see sessionArgs). The terminal shows it when the session fails.
const EnvJumpLog = "TUXSHELL_JUMP_LOG"

// Parts of a jump hop that may go into a ProxyCommand, which ssh runs through
// a shell: no quotes, spaces or other shell characters, never a leading "-".
var (
	hopUserRe = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.@-]*$`)
	hopHostRe = regexp.MustCompile(`^[A-Za-z0-9_.:%][A-Za-z0-9_.:%-]*$`)
	hopPortRe = regexp.MustCompile(`^[0-9]{1,5}$`)
	hopListRe = regexp.MustCompile(`^[A-Za-z0-9_.@:\[\]%][A-Za-z0-9_.@:\[\]%-]*$`)
	safePath  = regexp.MustCompile(`^[A-Za-z0-9_./+-]+$`)
)

// sessionArgs is Args for an interactive session, which runs with
// ControlPersist. With it, OpenSSH sends the -J ssh's stderr to /dev/null, so
// a failed jump host login ("Permission denied", a changed host key) shows
// only as "Connection closed by UNKNOWN port 65535". This passes the same
// "ssh -W" as a ProxyCommand whose stderr goes to log instead. (/dev/tty
// would keep the tab's terminal open for as long as the shared connection
// lives.) Without a log, or for a hop it can't pass safely, it uses plain -J;
// logged reports whether the ProxyCommand (and so the log) is used.
func sessionArgs(h hosts.Host, log string) (args []string, logged bool) {
	if h.ProxyJump == "" || log == "" {
		return Args(h), false
	}
	proxy, ok := proxyCommand(h.ProxyJump)
	if !ok {
		return Args(h), false
	}
	h.ProxyJump = ""
	return append([]string{"-o", "ProxyCommand=" + proxy + ` 2>>"$` + EnvJumpLog + `"`}, Args(h)...), true
}

// controlPath asks ssh (-G: print the settings, connect to nothing) for the
// ControlPath args give, with tokens such as %C filled in; "" if it can't say.
// The result has % escaped, ready to pass back to ssh.
func controlPath(ssh string, args []string) string {
	if v := setting(ssh, "controlpath", args); filepath.IsAbs(v) {
		return strings.ReplaceAll(v, "%", "%%")
	}
	return ""
}

// setting is the value ssh -G gives for name (in lower case) with args; "" if it has none.
func setting(ssh, name string, args []string) string {
	out, err := platform.NoWindow(exec.Command(ssh, append([]string{"-G"}, args...)...)).Output()
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(out)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), name+" "); ok {
			return v
		}
	}
	return ""
}

// newJumpLog creates an empty private file in dir for a session's jump host
// errors. "" when it can't (the session then uses plain -J).
func newJumpLog(dir string) string {
	if dir == "" {
		return ""
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	path := filepath.Join(dir, "jl-"+hex.EncodeToString(b))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return ""
	}
	f.Close()
	return path
}

// proxyCommand builds the ProxyCommand for a -J list, as ssh -J would: ssh to
// its last hop (through the earlier ones with -J), forwarding stdin/stdout to
// the server (%h:%p, filled in by the outer ssh).
func proxyCommand(jump string) (string, bool) {
	args, ok := hopArgs(jump)
	ssh, err := sshPath()
	if !ok || err != nil || !safePath.MatchString(ssh) {
		return "", false
	}
	quoted := []string{quote(ssh)}
	for _, a := range args {
		quoted = append(quoted, quote(a))
	}
	return strings.Join(quoted, " "), true
}

// directProxyCommand is proxyCommand for any system, with ssh options such as
// "BatchMode=yes" for the login to the last hop. OpenSSH for Windows starts a
// ProxyCommand itself, without a shell, so the quotes are the double ones its
// own -J uses; elsewhere a shell reads them, so ssh's path must be a plain one.
func directProxyCommand(ssh, jump string, options ...string) (string, bool) {
	args, ok := hopArgs(jump)
	if !ok || (CanShare && !safePath.MatchString(ssh)) {
		return "", false
	}
	var opts []string
	for _, o := range options {
		opts = append(opts, "-o", strings.ReplaceAll(o, "%", "%%"))
	}
	cmd := `"` + strings.ReplaceAll(ssh, "%", "%%") + `"`
	for _, a := range append(opts, args...) {
		cmd += ` "` + a + `"`
	}
	// Only the quotes added here.
	if strings.Count(cmd, `"`) != 2*(1+len(opts)+len(args)) {
		return "", false
	}
	return cmd, true
}

// hopArgs are the ssh arguments that reach the last hop of a -J list and
// forward stdin/stdout to the server. ssh expands %-tokens in a ProxyCommand:
// %h and %p are the server's, and any other % is escaped.
func hopArgs(jump string) ([]string, bool) {
	hops := strings.Split(jump, ",")
	for i := range hops {
		hops[i] = strings.TrimSpace(hops[i])
		if !hopListRe.MatchString(hops[i]) {
			return nil, false
		}
	}
	user, host, port, ok := splitHop(hops[len(hops)-1])
	if !ok {
		return nil, false
	}
	escape := func(s string) string { return strings.ReplaceAll(s, "%", "%%") }
	var args []string
	if inner := hops[:len(hops)-1]; len(inner) > 0 {
		args = append(args, "-J", escape(strings.Join(inner, ",")))
	}
	if port != "" {
		args = append(args, "-p", port)
	}
	if user != "" {
		args = append(args, "-l", escape(user))
	}
	return append(args, "-W", "[%h]:%p", "--", escape(host)), true
}

// splitHop splits "[user@]host[:port]" (IPv6 as "[addr]:port"). port is ""
// when the hop doesn't name one, so ~/.ssh/config can still pick it.
func splitHop(hop string) (user, host, port string, ok bool) {
	rest := hop
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		user, rest = rest[:i], rest[i+1:]
		if !hopUserRe.MatchString(user) {
			return "", "", "", false
		}
	}
	switch {
	case strings.HasPrefix(rest, "["):
		end := strings.Index(rest, "]")
		if end < 0 {
			return "", "", "", false
		}
		host = rest[1:end]
		after := rest[end+1:]
		if after != "" {
			p, found := strings.CutPrefix(after, ":")
			if !found {
				return "", "", "", false
			}
			port = p
		}
	case strings.Count(rest, ":") == 1:
		host, port, _ = strings.Cut(rest, ":")
	default:
		host = rest
	}
	if !hopHostRe.MatchString(host) || (port != "" && !hopPortRe.MatchString(port)) {
		return "", "", "", false
	}
	return user, host, port, true
}

// quote wraps s in single quotes for the shell ssh runs a ProxyCommand with.
// Callers pass only values without quotes or backslashes (checked above).
func quote(s string) string { return "'" + s + "'" }
