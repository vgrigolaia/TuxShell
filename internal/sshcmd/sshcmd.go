// Package sshcmd builds system ssh invocations for saved hosts and ad-hoc targets.
package sshcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// Args returns ssh's arguments (without the program name) for h.
// h must already be validated, which guarantees no value starts with "-".
func Args(h hosts.Host) []string {
	args := []string{"-p", strconv.Itoa(h.Port)}
	if h.User != "" {
		args = append(args, "-l", h.User)
	}
	if h.ProxyJump != "" {
		args = append(args, "-J", h.ProxyJump)
	}
	if h.IdentityFile != "" {
		file := expandHome(h.IdentityFile)
		args = append(args, "-i", file)
		if alg := postQuantumKey(file); alg != "" {
			// OpenSSH (and Fedora's crypto policy) can make ML-DSA keys but
			// leave them out of the client's default list, so ssh would skip
			// this key. Allow its type for this host only.
			args = append(args, "-o", "PubkeyAcceptedAlgorithms=+"+alg)
		}
	}

	dest := h.Hostname
	if h.Alias != "" {
		// Connect via the alias so the rest of its ssh_config block applies;
		// an edited hostname still wins.
		dest = h.Alias
		if h.Hostname != "" && h.Hostname != h.Alias {
			args = append(args, "-o", "HostName="+h.Hostname)
		}
	}
	return append(args, "--", dest)
}

// ParseTarget turns "[user@]host[:port]" into a validated ad-hoc host.
func ParseTarget(target string) (hosts.Host, error) {
	target = strings.TrimSpace(target)
	h := hosts.Host{Name: target}

	rest := target
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		h.User, rest = rest[:i], rest[i+1:]
	}
	switch {
	case strings.HasPrefix(rest, "["):
		// [ipv6]:port
		end := strings.Index(rest, "]")
		if end < 0 {
			return h, &hosts.ValidationError{Field: "hostname", Message: "Missing ] in IPv6 address"}
		}
		h.Hostname = rest[1:end]
		if port, ok := strings.CutPrefix(rest[end+1:], ":"); ok {
			h.Port, _ = strconv.Atoi(port)
			if h.Port == 0 {
				return h, &hosts.ValidationError{Field: "port", Message: "Port must be a number"}
			}
		}
	case strings.Count(rest, ":") == 1:
		host, port, _ := strings.Cut(rest, ":")
		h.Hostname = host
		h.Port, _ = strconv.Atoi(port)
		if h.Port == 0 {
			return h, &hosts.ValidationError{Field: "port", Message: "Port must be a number"}
		}
	default:
		h.Hostname = rest
	}

	h.Normalize()
	if err := h.Validate(); err != nil {
		return h, err
	}
	return h, nil
}

// Resolver builds ssh commands from the host store.
type Resolver struct {
	Store *hosts.Store
	// Teams has the hosts of team vaults; nil without teams.
	Teams *hosts.TeamStore
	// ControlDir holds ControlMaster sockets; empty disables connection sharing.
	ControlDir string
	// Shells keeps the file panel's logins open where ssh can't share a connection (CanShare); else nil.
	Shells *Shells
	// RemoteCommand, when set, returns a command for interactive sessions to
	// run on the server (from the host's terminal profile), or "".
	RemoteCommand func(h hosts.Host) string
	// Agent, when set, returns an SSH agent socket for ssh to use ("" for
	// the usual one). It is passed as SSH_AUTH_SOCK (so jump hosts use it
	// too), and only to hosts whose ~/.ssh/config doesn't pick an agent:
	// "IdentityAgent SSH_AUTH_SOCK" means the desktop's agent, not ours.
	Agent func() string
}

// env returns the environment for ssh with args (nil: inherit TuxShell's).
func (r Resolver) env(ssh string, args []string) []string {
	if r.Agent == nil {
		return nil
	}
	sock := r.Agent()
	if sock == "" || configPicksAgent(ssh, args) {
		return nil
	}
	return append(os.Environ(), "SSH_AUTH_SOCK="+sock)
}

// configPicksAgent asks ssh (-G: print the settings, connect to nothing)
// whether the user's config sets IdentityAgent for this connection. If ssh
// can't say, the config is left in charge.
func configPicksAgent(ssh string, args []string) bool {
	out, err := platform.NoWindow(exec.Command(ssh, append([]string{"-G"}, args...)...)).Output()
	if err != nil {
		return true
	}
	for line := range strings.Lines(string(out)) {
		if strings.HasPrefix(strings.ToLower(line), "identityagent ") {
			return true
		}
	}
	return false
}

// command returns ssh with args and the resolver's environment.
func (r Resolver) command(ssh string, args ...string) *exec.Cmd {
	cmd := exec.Command(ssh, args...)
	cmd.Env = r.env(ssh, args)
	return cmd
}

func (r Resolver) book() hosts.Book { return hosts.Book{Store: r.Store, Teams: r.Teams} }

// host loads and re-validates a saved host (the database may have been edited
// by hand), optionally replacing its login user. Jump hosts that name a saved
// SSH host become its [user@]address[:port], so ssh -J can reach them. A team
// host whose target changed is refused (hosts.TargetChangedError), so nothing
// here connects to it before the member approved it.
func (r Resolver) host(id int64, user *string) (hosts.Host, error) {
	h, _, err := r.book().Connect(id)
	if err != nil {
		return h, err
	}
	switch h.Protocol {
	case hosts.ProtocolRDP:
		return h, fmt.Errorf("%q is a remote desktop host, not SSH", h.Name)
	case hosts.ProtocolSerial:
		return h, fmt.Errorf("%q is a serial console, not SSH", h.Name)
	}
	if user != nil {
		h.User = *user
	}
	h.Normalize()
	if err := h.Validate(); err != nil {
		return h, fmt.Errorf("host %q: %w", h.Name, err)
	}
	return h, nil
}

// HostCommand returns the interactive command for a saved host.
func (r Resolver) HostCommand(id int64) (*exec.Cmd, error) {
	h, err := r.host(id, nil)
	if err != nil {
		return nil, err
	}
	return r.session(h)
}

// HostCommandAs is HostCommand with the login user replaced, for a
// username typed at connect time.
func (r Resolver) HostCommandAs(id int64, user string) (*exec.Cmd, error) {
	h, err := r.host(id, &user)
	if err != nil {
		var ve *hosts.ValidationError
		if errors.As(err, &ve) {
			return nil, ve // keep the field so the login prompt can show it
		}
		return nil, err
	}
	return r.session(h)
}

// TargetCommand returns the interactive command for an ad-hoc "[user@]host[:port]".
func (r Resolver) TargetCommand(target string) (*exec.Cmd, error) {
	h, err := ParseTarget(target)
	if err != nil {
		return nil, err
	}
	return r.session(h)
}

// HostRemote returns a batch runner for a saved host, logging in as user
// when it's non-empty (matching a "Connect as" session).
func (r Resolver) HostRemote(id int64, user string) (Remote, error) {
	var override *string
	if user != "" {
		override = &user
	}
	target := ""
	if r.Shells != nil && r.Shells.Auth != nil {
		target = r.Shells.Auth.Target(id)
	}
	h, err := r.host(id, override)
	if err != nil {
		return Remote{}, err
	}
	remote, err := r.remote(h)
	if err == nil && r.Shells != nil {
		remote.shells = r.Shells
		if user == "" { // a saved password is for the host's own user
			remote.hostID, remote.target = id, target
		}
	}
	return remote, err
}

// DraftRemote returns a batch runner for host values that may not be saved
// yet (the host editor's Test button). They're validated like saved hosts.
// vaultID is the team vault the host is for, or "".
func (r Resolver) DraftRemote(h hosts.Host, vaultID string) (Remote, error) {
	h.Normalize()
	if err := h.Validate(); err != nil {
		return Remote{}, err
	}
	jump, err := r.book().ResolveJumpIn(vaultID, h)
	if err != nil {
		return Remote{}, err
	}
	h.ProxyJump = jump
	return r.remote(h)
}

// KeyTestRemote returns a batch runner that logs in to a saved host (id > 0,
// as user when it's set) or an ad-hoc target with its own connection (never
// a shared one, which would succeed whatever key is used), offering keyFile
// first and with -v, so the caller can see whether the server accepts it.
func (r Resolver) KeyTestRemote(id int64, user, target, keyFile string) (Remote, error) {
	if keyFile == "" || strings.HasPrefix(keyFile, "-") || strings.ContainsAny(keyFile, "\r\n\x00") {
		return Remote{}, errors.New("not a valid key file")
	}
	var h hosts.Host
	var err error
	if id > 0 {
		var override *string
		if user != "" {
			override = &user
		}
		h, err = r.host(id, override)
	} else {
		h, err = ParseTarget(target)
	}
	if err != nil {
		return Remote{}, err
	}
	ssh, err := sshPath()
	if err != nil {
		return Remote{}, err
	}
	env := r.env(ssh, Args(h))
	// A jump host may be named only by ~/.ssh/config. Left to ssh (or with
	// -J) it gets -v too, and its answers would be read as the server's.
	jump, saved := h.ProxyJump, h.ProxyJump != ""
	if !saved {
		jump = setting(ssh, "proxyjump", Args(h))
	}
	var proxy []string
	if jump != "" {
		p, err := "", error(nil)
		if CanShare {
			// A new login to the jump host may need a passphrase nobody can
			// type here. Reach the server through the connection its terminal
			// has open instead: the server connects to its own address.
			p, err = r.throughMaster(ssh, h)
		}
		if !CanShare || (err != nil && !saved) {
			// Log in to the jump host too, with its own key or the agent.
			var ok bool
			if p, ok = directProxyCommand(ssh, jump, "BatchMode=yes", "ConnectTimeout=10"); !ok {
				return Remote{}, errors.New("can't test through this jump host: check how it is written")
			}
			err = nil
		}
		if err != nil {
			return Remote{}, err
		}
		proxy = []string{"-o", "ProxyCommand=" + p}
		h.ProxyJump = ""
		if env == nil {
			env = os.Environ()
		}
		env = append(env, "SHELL=/bin/sh") // ssh runs the ProxyCommand with $SHELL
	}
	h.IdentityFile = keyFile
	args := append(append([]string{"-v", "-T",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ControlMaster=no",
		"-o", "ControlPath=none",
		"-o", "IdentitiesOnly=yes",
		"-o", "PreferredAuthentications=publickey",
	}, proxy...), Args(h)...)
	return Remote{ssh: ssh, args: args, env: env}, nil
}

// throughMaster returns a ProxyCommand that opens a stream to h's own address
// (%h:%p) through the shared connection a terminal has open to h. Without
// that connection it fails rather than logging in again.
func (r Resolver) throughMaster(ssh string, h hosts.Host) (string, error) {
	if r.ControlDir == "" {
		return "", errors.New("connection sharing is off")
	}
	cp := controlPath(ssh, append(sessionOptions(r.ControlDir), Args(h)...))
	if cp == "" || !safePath.MatchString(ssh) || !safePath.MatchString(strings.ReplaceAll(cp, "%%", "")) || !hopHostRe.MatchString(dest(h)) {
		return "", errors.New("couldn't find this host's open connection")
	}
	if _, err := os.Stat(strings.ReplaceAll(cp, "%%", "%")); err != nil {
		return "", errors.New("not connected: open a terminal to this host first")
	}
	// The socket path is already %-escaped; ssh fills in %h and %p.
	return strings.Join([]string{quote(ssh), "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
		"-o", "ControlMaster=no", "-o", quote("ControlPath=" + cp), "-W", quote("[%h]:%p"), "--", quote(strings.ReplaceAll(dest(h), "%", "%%"))}, " "), nil
}

// dest is the name Args connects to.
func dest(h hosts.Host) string {
	if h.Alias != "" {
		return h.Alias
	}
	return h.Hostname
}

// Forward is a -L or -D argument pair, e.g. {"-L", "127.0.0.1:5432:db:5432"}.
// Build it with LocalForward or DynamicForward so values are always checked.
type Forward [2]string

// LocalForward forwards 127.0.0.1:bind to target:port as seen from the host.
// Only loopback is bound, so other machines can't use the tunnel.
func LocalForward(bind int, target string, port int) Forward {
	if strings.Contains(target, ":") && !strings.HasPrefix(target, "[") {
		target = "[" + target + "]" // IPv6 literal
	}
	return Forward{"-L", fmt.Sprintf("127.0.0.1:%d:%s:%d", bind, target, port)}
}

// DynamicForward opens a SOCKS proxy on 127.0.0.1:bind.
func DynamicForward(bind int) Forward {
	return Forward{"-D", fmt.Sprintf("127.0.0.1:%d", bind)}
}

// TunnelCommand returns a forward-only ssh process with its own connection
// for a saved host. It needs key or agent auth (it never prompts).
func (r Resolver) TunnelCommand(id int64, f Forward) (*exec.Cmd, error) {
	h, err := r.host(id, nil)
	if err != nil {
		return nil, err
	}
	ssh, err := sshPath()
	if err != nil {
		return nil, err
	}
	args := append(tunnelOptions(), f[0], f[1])
	return platform.NoWindow(r.command(ssh, append(args, Args(h)...)...)), nil
}

// JumpTunnelCommand returns a forward-only ssh through jump, a ProxyJump
// list ("[user@]host[:port],..."): it connects to the last hop, through the
// others. Like TunnelCommand it needs key or agent auth.
func (r Resolver) JumpTunnelCommand(jump string, f Forward) (*exec.Cmd, error) {
	hops := strings.Split(strings.TrimSpace(jump), ",")
	if len(hops) == 0 || strings.TrimSpace(hops[len(hops)-1]) == "" {
		return nil, errors.New("no jump host")
	}
	h, err := ParseTarget(hops[len(hops)-1])
	if err != nil {
		return nil, fmt.Errorf("jump host: %w", err)
	}
	h.ProxyJump = strings.Join(hops[:len(hops)-1], ",")
	h.Normalize()
	if err := h.Validate(); err != nil {
		return nil, fmt.Errorf("jump host: %w", err)
	}
	ssh, err := sshPath()
	if err != nil {
		return nil, err
	}
	args := append(tunnelOptions(), f[0], f[1])
	return platform.NoWindow(r.command(ssh, append(args, Args(h)...)...)), nil
}

// ControlCommand asks the host's shared connection (an open terminal) to
// "check", "forward" or "cancel" f, so password-only hosts can tunnel too.
func (r Resolver) ControlCommand(id int64, op string, f Forward) (*exec.Cmd, error) {
	if r.ControlDir == "" {
		return nil, errors.New("ssh connection sharing is off")
	}
	switch op {
	case "check", "forward", "cancel":
	default:
		return nil, fmt.Errorf("unknown control operation %q", op)
	}
	h, err := r.host(id, nil)
	if err != nil {
		return nil, err
	}
	ssh, err := sshPath()
	if err != nil {
		return nil, err
	}
	args := []string{"-o", "ControlPath=" + filepath.Join(r.ControlDir, "cm-%C"), "-O", op}
	if op != "check" {
		args = append(args, f[0], f[1])
	}
	return r.command(ssh, append(args, Args(h)...)...), nil
}

// SharedPath returns the socket of the shared connection an ssh command from
// this package makes or uses, or "" if it has none. Two saved hosts with the
// same address share one, so this, not the host, tells connections apart.
//
// Where ssh can't share, it is the key of the host's Shells logins.
func SharedPath(cmd *exec.Cmd) string {
	for _, kv := range cmd.Env {
		if key, ok := strings.CutPrefix(kv, EnvShared+"="); ok {
			return key
		}
	}
	path := ""
	for _, a := range cmd.Args {
		if v, ok := strings.CutPrefix(a, "ControlPath="); ok {
			path = v
			break // ssh: the first value wins
		}
	}
	if path == "" || path == "none" {
		return ""
	}
	if strings.Contains(strings.ReplaceAll(path, "%%", ""), "%") {
		path = controlPath(cmd.Path, cmd.Args[1:]) // ssh fills in %C
	}
	return strings.ReplaceAll(path, "%%", "%")
}

// CloseShared returns an ssh command that closes the shared connection at a
// SharedPath (-O exit). The control folder belongs to this run only
// (InstanceDir), so no other TuxShell's sessions use that connection.
func CloseShared(path string) (*exec.Cmd, error) {
	ssh, err := sshPath()
	if err != nil {
		return nil, err
	}
	// The socket says it all: no config is needed, and the name isn't used.
	return exec.Command(ssh, "-F", "/dev/null", "-o", "ControlPath="+strings.ReplaceAll(path, "%", "%%"), "-O", "exit", "--", "tuxshell"), nil
}

// Endpoint is where ssh would connect for a saved host.
type Endpoint struct {
	Hostname string
	Port     int
	// Proxied is true when ssh goes through a jump host or a ProxyCommand.
	Proxied bool
}

// Endpoint asks `ssh -G` (reads the config, connects to nothing) where the
// host's connection would go, ~/.ssh/config included.
func (r Resolver) Endpoint(ctx context.Context, id int64) (Endpoint, error) {
	h, err := r.host(id, nil)
	if err != nil {
		return Endpoint{}, err
	}
	ssh, err := sshPath()
	if err != nil {
		return Endpoint{}, err
	}
	out, err := platform.NoWindow(exec.CommandContext(ctx, ssh, append([]string{"-G"}, Args(h)...)...)).Output()
	if err != nil {
		return Endpoint{}, fmt.Errorf("ssh -G: %w", err)
	}
	return parseEndpoint(string(out)), nil
}

func parseEndpoint(out string) Endpoint {
	var e Endpoint
	for line := range strings.Lines(out) {
		key, val, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch strings.ToLower(key) {
		case "hostname":
			e.Hostname = val
		case "port":
			e.Port, _ = strconv.Atoi(val)
		case "proxyjump", "proxycommand":
			if val != "" && val != "none" {
				e.Proxied = true
			}
		}
	}
	return e
}

// TargetRemote returns a batch runner for an ad-hoc target.
func (r Resolver) TargetRemote(target string) (Remote, error) {
	h, err := ParseTarget(target)
	if err != nil {
		return Remote{}, err
	}
	remote, err := r.remote(h)
	remote.shells = r.Shells
	return remote, err
}

func (r Resolver) session(h hosts.Host) (*exec.Cmd, error) {
	ssh, err := sshPath()
	if err != nil {
		return nil, err
	}
	args := sessionOptions(r.ControlDir)
	log := ""
	if h.ProxyJump != "" {
		log = newJumpLog(r.ControlDir)
	}
	command := ""
	if r.RemoteCommand != nil {
		command = r.RemoteCommand(h)
	}
	dest, logged := sessionArgs(h, log)
	if logged && r.ControlDir != "" {
		// OpenSSH 9.6+ puts the jump host into %C, so without -J this session's
		// master would get another socket than the file panel, -O exit and
		// other callers look for (they pass -J). Use the socket -J would get.
		if cp := controlPath(ssh, append(sessionOptions(r.ControlDir), Args(h)...)); cp != "" {
			args = append([]string{"-o", "ControlPath=" + cp}, args...) // ssh: the first value wins
		} else {
			dest, logged = Args(h), false
		}
	}
	if command == "" {
		args = append(args, dest...)
	} else {
		// A remote command gets no terminal unless asked for. It goes after
		// the destination as one argument; the server's shell runs it.
		args = append(append(append(args, "-t"), dest...), command)
	}
	cmd := r.command(ssh, args...)
	if logged {
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		// ssh runs the ProxyCommand with $SHELL; the user's could be one
		// that doesn't understand 2>> (nushell, xonsh).
		cmd.Env = append(cmd.Env, EnvJumpLog+"="+log, "SHELL=/bin/sh")
	} else if log != "" {
		_ = os.Remove(log)
	}
	if r.Shells != nil {
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, EnvShared+"="+connectionKey(Args(h)))
	}
	return cmd, nil
}

// JumpLog returns the jump host error file of a session command from
// HostCommand, HostCommandAs or TargetCommand, or "".
func JumpLog(cmd *exec.Cmd) string {
	for _, kv := range slices.Backward(cmd.Env) {
		if v, ok := strings.CutPrefix(kv, EnvJumpLog+"="); ok {
			return v
		}
	}
	return ""
}

func (r Resolver) remote(h hosts.Host) (Remote, error) {
	ssh, err := sshPath()
	if err != nil {
		return Remote{}, err
	}
	args := append(batchOptions(r.ControlDir), Args(h)...)
	return Remote{ssh: ssh, args: args, env: r.env(ssh, args), key: connectionKey(Args(h))}, nil
}

func sshPath() (string, error) {
	ssh, err := exec.LookPath(platform.SSHTool("ssh"))
	if err != nil {
		if runtime.GOOS == "windows" {
			return "", fmt.Errorf("ssh not found; add OpenSSH Client in Windows Settings → System → Optional features: %w", err)
		}
		return "", fmt.Errorf("ssh not found; install openssh-clients: %w", err)
	}
	return ssh, nil
}

func expandHome(path string) string {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok && runtime.GOOS == "windows" {
		rest, ok = strings.CutPrefix(path, `~\`)
	}
	if ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

// pqKeyType matches the post-quantum key types ssh may leave out by default.
var pqKeyType = regexp.MustCompile(`^ssh-mldsa[0-9]+-[a-z0-9]+$`)

// postQuantumKey returns the key type of file's public key when it is a
// post-quantum one, else "".
func postQuantumKey(file string) string {
	f, err := os.Open(file + ".pub")
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 64)
	n, _ := io.ReadFull(f, buf)
	alg, _, _ := strings.Cut(string(buf[:n]), " ")
	if pqKeyType.MatchString(alg) {
		return alg
	}
	return ""
}
