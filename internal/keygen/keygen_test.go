package keygen

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/files"
)

func testService(t *testing.T) (*Service, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	return &Service{
		dir:        func() (string, error) { return dir, nil },
		home:       func() (string, error) { return home, nil },
		algorithms: sshAlgorithms,
		keygen:     "ssh-keygen",
	}, dir
}

func TestGenerateWithPassphrase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh-keygen needs a terminal; not ported yet")
	}
	s, dir := testService(t)
	const pass = "correct horse battery" // gitleaks:allow
	k, err := s.Generate(Request{Type: "ed25519", Name: "id_test", Comment: "me@test", Passphrase: pass})
	if err != nil {
		t.Fatal(err)
	}
	if k.Path != "~/.ssh/id_test" || k.Type != "ssh-ed25519" || k.Comment != "me@test" || !strings.HasPrefix(k.Fingerprint, "SHA256:") {
		t.Fatalf("unexpected key: %+v", k)
	}
	priv := filepath.Join(dir, "id_test")
	st, err := os.Stat(priv)
	if err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("private key mode: %v %v", st.Mode(), err)
	}
	// The passphrase must open the key, and the key must need it.
	if out, err := exec.Command("ssh-keygen", "-y", "-P", pass, "-f", priv).CombinedOutput(); err != nil { // gitleaks:allow
		t.Fatalf("passphrase doesn't open the key: %v %s", err, out)
	}
	if err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", priv).Run(); err == nil {
		t.Fatal("key opens without its passphrase")
	}
	// Our fingerprint matches ssh-keygen's.
	out, err := exec.Command("ssh-keygen", "-lf", priv+".pub").Output()
	if err != nil || !strings.Contains(string(out), k.Fingerprint) {
		t.Fatalf("fingerprint %s not in %s (%v)", k.Fingerprint, out, err)
	}
}

func TestGenerateNoPassphrase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh-keygen needs a terminal; not ported yet")
	}
	s, dir := testService(t)
	if _, err := s.Generate(Request{Type: "ed25519", Name: "plain"}); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", filepath.Join(dir, "plain")).Run(); err != nil {
		t.Fatalf("key without passphrase doesn't open: %v", err)
	}
}

func TestGeneratePostQuantum(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh-keygen needs a terminal; not ported yet")
	}
	s, _ := testService(t)
	types, err := s.Types()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ty := range types {
		found = found || ty.ID == "mldsa44-ed25519"
	}
	if !found {
		t.Skip("this OpenSSH has no ML-DSA keys")
	}
	k, err := s.Generate(Request{Type: "mldsa44-ed25519", Name: "id_pq", Passphrase: "pq pass phrase"}) // gitleaks:allow
	if err != nil {
		t.Fatal(err)
	}
	if !k.PostQuantum || k.Type != "ssh-mldsa44-ed25519" {
		t.Fatalf("unexpected key: %+v", k)
	}
}

func TestGenerateNeverOverwrites(t *testing.T) {
	s, dir := testService(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"id_a", "id_b.pub"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("keep me"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"id_a", "id_b"} {
		if _, err := s.Generate(Request{Type: "ed25519", Name: name}); !errors.Is(err, ErrExists) {
			t.Fatalf("%s: want ErrExists, got %v", name, err)
		}
	}
	for _, f := range []string{"id_a", "id_b.pub"} {
		if b, _ := os.ReadFile(filepath.Join(dir, f)); string(b) != "keep me" {
			t.Fatalf("%s was changed", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "id_b")); err == nil {
		t.Fatal("id_b was written next to an existing id_b.pub")
	}
}

func TestGenerateChecks(t *testing.T) {
	s := &Service{dir: func() (string, error) { t.Fatal("touched the disk"); return "", nil }}
	for _, r := range []Request{
		{Type: "ed25519", Name: "../x"},
		{Type: "ed25519", Name: "a/b"},
		{Type: "ed25519", Name: "-oops"},
		{Type: "ed25519", Name: ".hidden"},
		{Type: "ed25519", Name: "k.pub"},
		{Type: "ed25519", Name: ""},
		{Type: "ed25519", Name: "ok", Comment: "two\nlines"},
		{Type: "ed25519", Name: "ok", Passphrase: "a\nb"},
		{Type: "dsa", Name: "ok"},
	} {
		if _, err := s.Generate(r); err == nil {
			t.Errorf("%+v: accepted", r)
		}
	}
}

func TestList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh-keygen needs a terminal; not ported yet")
	}
	s, dir := testService(t)
	if keys, err := s.List(); err != nil || len(keys) != 0 {
		t.Fatalf("missing folder: %v %v", keys, err)
	}
	if _, err := s.Generate(Request{Type: "ed25519", Name: "id_one", Comment: "one"}); err != nil {
		t.Fatal(err)
	}
	// A .pub without its private key and other files are not listed.
	_ = os.WriteFile(filepath.Join(dir, "lonely.pub"), []byte("ssh-ed25519 AAAA x\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "config"), []byte("Host *\n"), 0o600)
	keys, err := s.List()
	if err != nil || len(keys) != 1 || keys[0].Path != "~/.ssh/id_one" || keys[0].Comment != "one" {
		t.Fatalf("got %+v %v", keys, err)
	}
}

func TestTypesFollowSSH(t *testing.T) {
	s := &Service{algorithms: func(context.Context) ([]string, error) {
		return []string{"ssh-ed25519", "ssh-rsa"}, nil
	}}
	types, err := s.Types()
	if err != nil || len(types) != 2 || types[0].ID != "ed25519" || types[1].ID != "rsa" {
		t.Fatalf("got %+v %v", types, err)
	}
}

type fakeServers struct {
	added  []string
	loc    files.Location
	script string // what the fake ssh prints on stderr, and its exit code
	file   string
}

func (f *fakeServers) Authorize(_ context.Context, loc files.Location, line string) (bool, error) {
	f.loc = loc
	for _, a := range f.added {
		if a == line {
			return false, nil
		}
	}
	f.added = append(f.added, line)
	return true, nil
}

func (f *fakeServers) KeyTest(loc files.Location, keyFile string) (Runner, error) {
	f.loc, f.file = loc, keyFile
	return fakeRunner(f.script), nil
}

type fakeRunner string

func (r fakeRunner) Command(ctx context.Context, _ string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", string(r))
}

func TestAddToServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh-keygen needs a terminal; not ported yet")
	}
	s, dir := testService(t)
	fs := &fakeServers{}
	s.servers = fs
	k, err := s.Generate(Request{Type: "ed25519", Name: "id_srv"})
	if err != nil {
		t.Fatal(err)
	}
	loc := files.Location{Kind: "host", HostID: 7}
	for i, want := range []bool{true, true} {
		res, err := s.AddToServer(loc, k.Path)
		if err != nil || res.OK != want {
			t.Fatalf("add %d: %+v %v", i, res, err)
		}
	}
	if len(fs.added) != 1 || fs.added[0] != k.PublicKey || fs.loc != loc {
		t.Fatalf("authorize got %+v", fs)
	}
	// Only keys listed in ~/.ssh can be sent; never an arbitrary path.
	if _, err := s.AddToServer(loc, "/etc/passwd"); err == nil {
		t.Fatal("added a file that isn't a listed key")
	}
	// TestKey offers the real file path.
	fs.script = "echo \"debug1: Server accepts key: x ED25519 " + k.Fingerprint + " explicit\" >&2"
	res, err := s.TestKey(loc, k.Path)
	if err != nil || !res.OK || fs.file != filepath.Join(dir, "id_srv") {
		t.Fatalf("test: %+v %v file %s", res, err, fs.file)
	}
}

func TestJudge(t *testing.T) {
	k := Key{Fingerprint: "SHA256:abc", Type: "ssh-mldsa44-ed25519", PostQuantum: true}
	fail := errors.New("exit 255")
	cases := []struct {
		log  string
		err  error
		ok   bool
		want string
	}{
		{"debug1: Server accepts key: /k MLDSA SHA256:abc explicit\n", nil, true, "logged in"},
		{"debug1: Server accepts key: /k MLDSA SHA256:abc explicit\nPermission denied (publickey).\n", fail, true, "passphrase"},
		{"debug1: Server accepts key: /other ED25519 SHA256:zzz\n", nil, false, "another key"},
		{"debug1: send_pubkey_test: no mutual signature algorithm SHA256:abc\nPermission denied (publickey).\n", fail, false, "in common"},
		{"Permission denied (publickey).\n", fail, false, "new OpenSSH"},
		{"ssh: Could not resolve hostname x: Name or service not known\n", fail, false, "resolve"},
		{"debug1: Remote protocol version 2.0, remote software version OpenSSH_9.9\ndebug1: kex_ext_info_client_parse: server-sig-algs=<ssh-ed25519,rsa-sha2-256>\nPermission denied (publickey).\n", fail, false, "(OpenSSH_9.9) doesn't accept ssh-mldsa44-ed25519"},
		{"debug1: kex_ext_info_client_parse: server-sig-algs=<ssh-ed25519,ssh-mldsa44-ed25519>\nPermission denied (publickey).\n", fail, false, "Add it to the server first"},
	}
	for _, c := range cases {
		r := judge(c.log, c.err, k)
		if r.OK != c.ok || !strings.Contains(r.Message, c.want) {
			t.Errorf("%q: got %+v, want ok=%v and %q", c.log, r, c.ok, c.want)
		}
	}
}
