// Package keygen makes SSH key pairs with the system ssh-keygen and lists the
// keys in ~/.ssh. The passphrase is typed into ssh-keygen through a PTY, never
// put on its command line or in its environment, and never logged or returned.
package keygen

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/console"
	"github.com/vgrigolaia/tuxshell/internal/files"
	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// KeyType is a kind of key the local ssh-keygen can make.
type KeyType struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Note        string `json:"note"`
	DefaultName string `json:"defaultName"`
	PostQuantum bool   `json:"postQuantum"`
	SecurityKey bool   `json:"securityKey"`
}

// Request asks for a new key pair. Name is a file name in ~/.ssh.
type Request struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	Comment    string `json:"comment"`
	Passphrase string `json:"passphrase"`
	// PIN is the security key's PIN, for FIDO keys that ask for one.
	PIN string `json:"pin"`
}

// Key is a key pair found in (or just written to) ~/.ssh.
type Key struct {
	// Path is the private key, as ~/.ssh/name when it's under the home folder.
	Path        string `json:"path"`
	Type        string `json:"type"`
	Comment     string `json:"comment"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"publicKey"`
	PostQuantum bool   `json:"postQuantum"`
}

// ErrExists is returned when a key file with that name is already there.
var ErrExists = errors.New("a key with that name already exists")

// All types TuxShell offers, in the order shown. A type is offered only when
// `ssh -Q key` lists its algorithm.
var known = []struct {
	KeyType
	alg  string
	args []string
}{
	{KeyType{ID: "ed25519", Label: "Ed25519", Note: "Recommended. Small, fast, and accepted by every current server.", DefaultName: "id_ed25519"},
		"ssh-ed25519", []string{"-t", "ed25519"}},
	{KeyType{ID: "mldsa44-ed25519", Label: "Post-quantum hybrid (ML-DSA-44 + Ed25519)", PostQuantum: true, DefaultName: "id_mldsa44_ed25519",
		Note: "Stays secure even against a future quantum computer. Only servers with a new OpenSSH accept it, so keep an Ed25519 key as well."},
		"ssh-mldsa44-ed25519", []string{"-t", "mldsa44-ed25519"}},
	{KeyType{ID: "rsa", Label: "RSA 4096", Note: "Only for old servers or devices that don't accept Ed25519.", DefaultName: "id_rsa"},
		"ssh-rsa", []string{"-t", "rsa", "-b", "4096"}},
	{KeyType{ID: "ed25519-sk", Label: "Security key (FIDO, Ed25519)", SecurityKey: true, DefaultName: "id_ed25519_sk",
		Note: "The private key stays on your hardware key (YubiKey, Nitrokey…). Plug it in; you touch it to log in."},
		"sk-ssh-ed25519@openssh.com", []string{"-t", "ed25519-sk"}},
}

// Algorithms whose public keys are post-quantum.
func postQuantum(alg string) bool {
	return strings.Contains(alg, "mldsa") || strings.Contains(alg, "mlkem")
}

// Servers reaches servers for AddToServer and TestKey; main wires it to
// files.Authorizer and sshcmd.Resolver.
type Servers interface {
	// Authorize appends a public key line to loc's authorized_keys over the
	// shared connection; false means it was already there.
	Authorize(ctx context.Context, loc files.Location, line string) (bool, error)
	// KeyTest returns a runner that logs in to loc with its own connection,
	// offering keyFile, with ssh -v output on stderr.
	KeyTest(loc files.Location, keyFile string) (Runner, error)
}

// Runner starts a command on a server; satisfied by sshcmd.Remote.
type Runner interface {
	Command(ctx context.Context, script string) *exec.Cmd
}

// Service is bound to the frontend.
type Service struct {
	servers Servers
	// dir is the folder keys are written to and listed from (~/.ssh).
	dir func() (string, error)
	// home is used to show paths as ~/…
	home func() (string, error)
	// algorithms returns what `ssh -Q key` lists.
	algorithms func(ctx context.Context) ([]string, error)
	keygen     string
}

// NewService returns a Service for the user's ~/.ssh.
func NewService(servers Servers) *Service {
	return &Service{
		servers: servers,
		dir: func() (string, error) {
			h, err := os.UserHomeDir()
			return filepath.Join(h, ".ssh"), err
		},
		home:       os.UserHomeDir,
		algorithms: sshAlgorithms,
		keygen:     platform.SSHTool("ssh-keygen"),
	}
}

func sshAlgorithms(ctx context.Context) ([]string, error) {
	out, err := platform.NoWindow(exec.CommandContext(ctx, platform.SSHTool("ssh"), "-Q", "key")).Output()
	if err != nil {
		return nil, fmt.Errorf("ssh -Q key: %w", err)
	}
	return strings.Fields(string(out)), nil
}

// Types returns the key types the local OpenSSH can make.
func (s *Service) Types() ([]KeyType, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	algs, err := s.algorithms(ctx)
	if err != nil {
		return nil, err
	}
	var types []KeyType
	for _, k := range known {
		if slices.Contains(algs, k.alg) {
			types = append(types, k.KeyType)
		}
	}
	if len(types) == 0 {
		return nil, errors.New("ssh-keygen can't make any of the key types TuxShell offers")
	}
	return types, nil
}

var (
	validName    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._@+-]{0,99}$`)
	passPrompt   = regexp.MustCompile(`(?i)enter (same )?passphrase`)
	pinPrompt    = regexp.MustCompile(`(?i)enter pin`)
	overwriteAsk = regexp.MustCompile(`(?i)overwrite \(y/n\)`)
)

func checkRequest(r Request) error {
	if !validName.MatchString(r.Name) || strings.Contains(r.Name, "..") || strings.HasSuffix(r.Name, ".pub") {
		return errors.New("use a file name with letters, digits, dots, dashes or underscores (for example id_ed25519_work)")
	}
	if strings.ContainsAny(r.Comment, "\r\n\x00") || len(r.Comment) > 200 {
		return errors.New("the comment must be one line, up to 200 characters")
	}
	if strings.ContainsAny(r.Passphrase+r.PIN, "\r\n\x00") {
		return errors.New("the passphrase can't contain line breaks")
	}
	return nil
}

// Generate makes a new key pair in ~/.ssh. It never overwrites a file.
func (s *Service) Generate(r Request) (Key, error) {
	if err := applock.Guard(); err != nil {
		return Key{}, err
	}
	if err := checkRequest(r); err != nil {
		return Key{}, err
	}
	var args []string
	security := false
	for _, k := range known {
		if k.ID == r.Type {
			args, security = k.args, k.SecurityKey
		}
	}
	if args == nil {
		return Key{}, errors.New("unknown key type")
	}
	dir, err := s.dir()
	if err != nil {
		return Key{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Key{}, err
	}
	path := filepath.Join(dir, r.Name)
	for _, p := range []string{path, path + ".pub"} {
		if _, err := os.Lstat(p); err == nil {
			return Key{}, ErrExists
		}
	}
	timeout := 30 * time.Second
	if security {
		timeout = 2 * time.Minute // waits for the user to touch the key
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	args = append(slices.Clone(args), "-f", path)
	if r.Comment != "" {
		args = append(args, "-C", r.Comment)
	}
	if err := s.run(ctx, args, r); err != nil {
		// Don't leave half a pair behind (but never delete what was there before:
		// both names were checked to be free above).
		if _, perr := os.Stat(path + ".pub"); perr != nil {
			_ = os.Remove(path)
		}
		return Key{}, err
	}
	return s.read(path)
}

// run starts ssh-keygen in a terminal of its own, so it asks for the passphrase there (it
// reads it only from a terminal), and answers its prompts.
func (s *Service) run(ctx context.Context, args []string, r Request) error {
	cmd := exec.Command(s.keygen, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	con, err := console.Start(cmd, 200, 24) // wide, so prompts don't wrap
	if err != nil {
		return fmt.Errorf("couldn't start ssh-keygen: %w", err)
	}
	defer func() { _ = con.Close() }()
	defer context.AfterFunc(ctx, func() { _ = con.HangUp() })()

	var out bytes.Buffer
	pass, pins, refused := 0, 0, false
	buf := make([]byte, 4096)
	for {
		n, rerr := con.Read(buf)
		out.Write(buf[:n])
		text := plain(out.String())
		// Answer each prompt once; scanning all output handles prompts split
		// across reads.
		for c := len(passPrompt.FindAllStringIndex(text, -1)); pass < c; pass++ {
			_, _ = io.WriteString(con, r.Passphrase+enter)
		}
		for c := len(pinPrompt.FindAllStringIndex(text, -1)); pins < c; pins++ {
			if r.PIN == "" {
				_ = con.HangUp()
				refused = true
				break
			}
			_, _ = io.WriteString(con, r.PIN+enter)
		}
		if overwriteAsk.MatchString(text) && !refused {
			_, _ = io.WriteString(con, "n"+enter)
			refused = true
		}
		if rerr != nil {
			break // EIO once ssh-keygen exits
		}
	}
	code := con.Wait()
	switch text := plain(out.String()); {
	case ctx.Err() != nil:
		return errors.New("ssh-keygen took too long (for a security key: plug it in and touch it when it blinks)")
	case pins > 0 && r.PIN == "":
		return errors.New("your security key needs its PIN: enter it and try again")
	case overwriteAsk.MatchString(text):
		return ErrExists
	case code != 0:
		return fmt.Errorf("ssh-keygen failed: %s", lastLine(text, r))
	}
	return nil
}

// enter is what the Enter key sends; Windows programs don't take a line feed for it.
var enter = map[bool]string{true: "\r", false: "\n"}[runtime.GOOS == "windows"]

// escapes are terminal control sequences: Windows' pseudo console adds its own to every program's output.
var escapes = regexp.MustCompile("\x1b(\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\))")

func plain(s string) string { return escapes.ReplaceAllString(s, "") }

// lastLine returns ssh-keygen's last meaningful output line, for errors. It
// can't contain the passphrase (ssh-keygen turns echo off) but is checked anyway.
func lastLine(out string, r Request) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || passPrompt.MatchString(l) || pinPrompt.MatchString(l) {
			continue
		}
		if (r.Passphrase != "" && strings.Contains(l, r.Passphrase)) || (r.PIN != "" && strings.Contains(l, r.PIN)) {
			return "(output hidden)"
		}
		return l
	}
	return "no output"
}

// List returns the key pairs in ~/.ssh: every .pub file with its private key
// next to it. A missing folder is an empty list.
func (s *Service) List() ([]Key, error) {
	dir, err := s.dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Key{}, nil
	}
	if err != nil {
		return nil, err
	}
	keys := []Key{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".pub") {
			continue
		}
		priv := filepath.Join(dir, strings.TrimSuffix(name, ".pub"))
		if st, err := os.Stat(priv); err != nil || !st.Mode().IsRegular() {
			continue
		}
		if k, err := s.read(priv); err == nil {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Path < keys[j].Path })
	return keys, nil
}

// read parses path's .pub file (a public key is not a secret).
func (s *Service) read(path string) (Key, error) {
	b, err := os.ReadFile(path + ".pub")
	if err != nil {
		return Key{}, err
	}
	if len(b) > 64<<10 {
		return Key{}, errors.New("public key file too large")
	}
	line := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
	f := strings.SplitN(line, " ", 3)
	if len(f) < 2 {
		return Key{}, errors.New("not a public key")
	}
	blob, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		return Key{}, errors.New("not a public key")
	}
	sum := sha256.Sum256(blob)
	k := Key{
		Path:        s.short(path),
		Type:        f[0],
		Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]),
		PublicKey:   line,
		PostQuantum: postQuantum(f[0]),
	}
	if len(f) == 3 {
		k.Comment = f[2]
	}
	return k, nil
}

func (s *Service) short(path string) string {
	if h, err := s.home(); err == nil && h != "" {
		if rel, err := filepath.Rel(h, path); err == nil && !strings.HasPrefix(rel, "..") {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return path
}

// ServerResult is the outcome of AddToServer or TestKey.
type ServerResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// find returns the listed key at path (as List shows it) and its file.
func (s *Service) find(path string) (Key, string, error) {
	keys, err := s.List()
	if err != nil {
		return Key{}, "", err
	}
	for _, k := range keys {
		if k.Path == path {
			file := path
			if rest, ok := strings.CutPrefix(path, "~/"); ok {
				h, err := s.home()
				if err != nil {
					return Key{}, "", err
				}
				file = filepath.Join(h, rest)
			}
			return k, file, nil
		}
	}
	return Key{}, "", errors.New("that key isn't in ~/.ssh any more")
}

// AddToServer puts the public key of the key at path (one from List) into
// loc's ~/.ssh/authorized_keys, over the connection the user has open there.
// Only the user's click calls it.
func (s *Service) AddToServer(loc files.Location, path string) (ServerResult, error) {
	if err := applock.Guard(); err != nil {
		return ServerResult{}, err
	}
	k, _, err := s.find(path)
	if err != nil {
		return ServerResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	added, err := s.servers.Authorize(ctx, loc, k.PublicKey)
	if err != nil {
		return ServerResult{}, err
	}
	if !added {
		return ServerResult{OK: true, Message: "The key was already in the server's authorized_keys; nothing changed."}, nil
	}
	return ServerResult{OK: true, Message: "Added to ~/.ssh/authorized_keys on the server."}, nil
}

// TestKey logs in to loc with a separate connection, offering only this key
// (and ~/.ssh/config's), and tells whether the server accepts it. A key with
// a passphrase is still checked: the server says it accepts a key before
// ssh needs the private part.
func (s *Service) TestKey(loc files.Location, path string) (ServerResult, error) {
	if err := applock.Guard(); err != nil {
		return ServerResult{}, err
	}
	k, file, err := s.find(path)
	if err != nil {
		return ServerResult{}, err
	}
	if loc.Kind == "local" {
		return ServerResult{}, errors.New("choose a server, not this computer")
	}
	r, err := s.servers.KeyTest(loc, file)
	if err != nil {
		return ServerResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := r.Command(ctx, "true")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return ServerResult{Message: "Timed out after 20 s"}, nil
	}
	return judge(stderr.String(), runErr, k), nil
}

// judge reads ssh -v output for what the server said about key k.
func judge(log string, runErr error, k Key) ServerResult {
	ours := func(l string) bool { return strings.Contains(l, k.Fingerprint) }
	accepted, unsupported := false, false
	var last, version string
	var sigAlgs []string
	for _, l := range strings.Split(strings.ReplaceAll(log, "\r", ""), "\n") {
		if _, v, ok := strings.Cut(l, "remote software version "); ok {
			version = strings.TrimSpace(v)
		}
		if _, v, ok := strings.Cut(l, "server-sig-algs=<"); ok {
			sigAlgs = strings.Split(strings.TrimSuffix(strings.TrimSpace(v), ">"), ",")
		}
		switch {
		case strings.Contains(l, "Server accepts key:") && ours(l):
			accepted = true
		case strings.Contains(l, "no mutual signature algorithm") && ours(l):
			unsupported = true
		}
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "debug") && !strings.HasPrefix(t, "OpenSSH_") {
			last = t
		}
	}
	pq := ""
	if k.PostQuantum {
		pq = " Post-quantum keys need a new OpenSSH on the server."
	}
	server := "The server"
	if version != "" {
		server += " (" + version + ")"
	}
	// The server lists the key types it accepts (server-sig-algs). Only
	// checked for post-quantum keys: RSA keys sign as rsa-sha2-*, not ssh-rsa.
	knowsType := !k.PostQuantum || len(sigAlgs) == 0 || slices.Contains(sigAlgs, k.Type)
	switch {
	case accepted && runErr == nil:
		return ServerResult{OK: true, Message: "The server accepts this key: logged in with it."}
	case accepted:
		return ServerResult{OK: true, Message: "The server accepts this key. You'll be asked for its passphrase when you connect (or your ssh agent gives it)."}
	case unsupported:
		return ServerResult{Message: "This computer and the server have no signature algorithm in common for this key." + pq}
	case !knowsType:
		return ServerResult{Message: server + " doesn't accept " + k.Type + " keys, so it can't use this one even when it's in authorized_keys. " +
			"Use an Ed25519 key for this server until its OpenSSH supports post-quantum keys."}
	case runErr == nil:
		return ServerResult{Message: "Logged in, but with another key from your ~/.ssh/config, not this one."}
	case strings.Contains(log, "Permission denied") && version == "" && strings.Contains(log, "Executing proxy command"):
		return ServerResult{Message: "The jump host refused the login, so the key wasn't tried on the server. " +
			"This test can't ask for a password: the jump host needs a key or an SSH agent."}
	case strings.Contains(log, "Permission denied"):
		return ServerResult{Message: server + " didn't accept this key. Add it to the server first." + pq}
	case strings.Contains(log, "Host key verification failed"):
		return ServerResult{Message: "Host key not trusted yet: connect once in a terminal to accept it."}
	case strings.Contains(log, "Could not resolve hostname"):
		return ServerResult{Message: "Could not resolve the host name."}
	case strings.Contains(log, "Connection refused"):
		return ServerResult{Message: "Connection refused."}
	case strings.Contains(log, "timed out"):
		return ServerResult{Message: "Connection timed out."}
	case last != "":
		return ServerResult{Message: last}
	}
	return ServerResult{Message: "The test login failed."}
}
