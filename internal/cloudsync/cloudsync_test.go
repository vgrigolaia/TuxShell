package cloudsync

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/settings"
)

const (
	testEmail = "ana@example.com"
	testPass  = "correct horse battery staple"
)

// computer is one TuxShell install: its own hosts.db, sync.db and session.
type computer struct {
	store  *hosts.Store
	prefs  *settings.Service
	engine *Engine
}

func newComputer(t *testing.T, url, email string, sk e2e.SecretKey) *computer {
	t.Helper()
	dir := t.TempDir()
	store, err := hosts.Open(filepath.Join(dir, "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	st, err := OpenState(filepath.Join(dir, "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := NewClient(url)
	s, err := Login(context.Background(), c, email, testPass, sk)
	if err != nil {
		t.Fatal(err)
	}
	prefs := settings.NewService(filepath.Join(dir, "settings.json"))
	return &computer{store: store, prefs: prefs, engine: &Engine{Client: c, Session: s, Vault: s.Personal, State: st, Local: AppLocal{Store: store, Settings: prefs}}}
}

func (c *computer) sync(t *testing.T) {
	t.Helper()
	if err := c.engine.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (c *computer) add(t *testing.T, name, addr string) hosts.Host {
	t.Helper()
	h, err := c.store.Save(hosts.Host{Name: name, Hostname: addr, User: "root", Port: 22})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (c *computer) names(t *testing.T) []string {
	t.Helper()
	list, err := c.store.List()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range list {
		out = append(out, h.Name+"="+h.Hostname)
	}
	sort.Strings(out)
	return out
}

func (c *computer) byName(t *testing.T, name string) hosts.Host {
	t.Helper()
	list, _ := c.store.List()
	for _, h := range list {
		if h.Name == name {
			return h
		}
	}
	t.Fatalf("no host %q in %v", name, c.names(t))
	return hosts.Host{}
}

func setup(t *testing.T) (*fakeServer, *computer, *computer) {
	t.Helper()
	f, srv := newFake(t)
	sk, err := SignUp(context.Background(), NewClient(srv.URL), testEmail, testPass)
	if err != nil {
		t.Fatal(err)
	}
	return f, newComputer(t, srv.URL, testEmail, sk), newComputer(t, srv.URL, testEmail, sk)
}

func equal(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestLoginErrors(t *testing.T) {
	_, srv := newFake(t)
	sk, err := SignUp(context.Background(), NewClient(srv.URL), testEmail, testPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SignUp(context.Background(), NewClient(srv.URL), testEmail, testPass); !IsCode(err, "email_taken") {
		t.Fatalf("second sign-up: %v", err)
	}
	other, _ := e2e.NewSecretKey()
	for name, try := range map[string]func() error{
		"wrong password": func() error {
			_, err := Login(context.Background(), NewClient(srv.URL), testEmail, "nope", sk)
			return err
		},
		"wrong Secret Key": func() error {
			_, err := Login(context.Background(), NewClient(srv.URL), testEmail, testPass, other)
			return err
		},
		"unknown email": func() error {
			_, err := Login(context.Background(), NewClient(srv.URL), "x@example.com", testPass, sk)
			return err
		},
	} {
		if err := try(); !errors.Is(err, ErrWrongLogin) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTwoComputers(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web1", "10.0.0.1")
	a.add(t, "web2", "10.0.0.2")
	a.add(t, "db", "10.0.0.3")
	if _, err := a.store.SaveSnippet(hosts.Snippet{Name: "disk", Command: "df -h"}); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	b.sync(t)
	equal(t, b.names(t), []string{"db=10.0.0.3", "web1=10.0.0.1", "web2=10.0.0.2"})
	if sn, _ := b.store.ListSnippets(); len(sn) != 1 || sn[0].Command != "df -h" {
		t.Fatalf("snippets on b: %+v", sn)
	}

	// Edit on b, delete on b; a follows.
	h := b.byName(t, "web1")
	h.Hostname = "10.0.0.11"
	if _, err := b.store.Save(h); err != nil {
		t.Fatal(err)
	}
	if err := b.store.Delete(b.byName(t, "db").ID); err != nil {
		t.Fatal(err)
	}
	b.sync(t)
	a.sync(t)
	equal(t, a.names(t), []string{"web1=10.0.0.11", "web2=10.0.0.2"})

	// Nothing readable reached the server.
	for _, blob := range f.blobs {
		for _, secret := range []string{"web1", "10.0.0", "df -h", "root"} {
			if strings.Contains(blob, secret) {
				t.Fatalf("server saw %q", secret)
			}
		}
	}

	// A second sync with no changes sends nothing.
	n := len(f.blobs)
	a.sync(t)
	b.sync(t)
	if len(f.blobs) != n {
		t.Fatalf("idle sync sent %d blobs", len(f.blobs)-n)
	}
}

func TestConflictKeepsBoth(t *testing.T) {
	_, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	b.sync(t)

	ha := a.byName(t, "web")
	ha.Hostname = "10.0.0.2"
	_, _ = a.store.Save(ha)
	hb := b.byName(t, "web")
	hb.Hostname = "10.0.0.3"
	_, _ = b.store.Save(hb)

	a.sync(t)
	b.sync(t) // b gets a's edit under the name, keeps its own as a copy
	a.sync(t)
	want := []string{"web (conflict)=10.0.0.3", "web=10.0.0.2"}
	equal(t, b.names(t), want)
	equal(t, a.names(t), want)
}

func TestEditBeatsDelete(t *testing.T) {
	_, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	b.sync(t)

	_ = a.store.Delete(a.byName(t, "web").ID)
	hb := b.byName(t, "web")
	hb.Hostname = "10.0.0.9"
	_, _ = b.store.Save(hb)

	a.sync(t)
	b.sync(t)
	a.sync(t)
	equal(t, a.names(t), []string{"web=10.0.0.9"})
	equal(t, b.names(t), []string{"web=10.0.0.9"})
}

func TestNameClashAndLocalOnlyFields(t *testing.T) {
	_, a, b := setup(t)
	ha := a.add(t, "web", "10.0.0.1")
	if err := a.store.SetPasswordSaved(ha.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetRDPCert(ha.ID, strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	b.add(t, "web", "10.9.9.9") // made on b before it ever synced
	a.sync(t)
	b.sync(t)
	equal(t, b.names(t), []string{"web (2)=10.0.0.1", "web=10.9.9.9"})
	got := b.byName(t, "web (2)")
	if got.PasswordSaved || got.RDPCert != "" {
		t.Fatalf("local-only fields synced: %+v", got)
	}
	a.sync(t)
	equal(t, a.names(t), []string{"web (2)=10.9.9.9", "web=10.0.0.1"})
}

func TestStaleVersionRetries(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	b.sync(t)
	// b edits; between b's pull and push, a pushes its own edit. b's push gets 409, pulls again and resolves.
	ha := a.byName(t, "web")
	ha.User = "admin"
	_, _ = a.store.Save(ha)
	hb := b.byName(t, "web")
	hb.Port = 2222
	_, _ = b.store.Save(hb)
	f.beforePut = func() { a.sync(t) }
	b.sync(t)
	if f.conflicts == 0 {
		t.Fatal("the race didn't happen")
	}
	if got := b.byName(t, "web"); got.User != "admin" {
		t.Fatalf("b missed a's edit: %+v", got)
	}
	if got := b.byName(t, "web (conflict)"); got.Port != 2222 {
		t.Fatalf("b's edit lost: %+v", got)
	}
	a.sync(t)
	equal(t, a.names(t), b.names(t))
}

func TestSameHostsOnBothLinkInsteadOfCopy(t *testing.T) {
	_, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.add(t, "db", "10.0.0.2")
	b.add(t, "web", "10.0.0.1") // same host, made separately (for example imported from ~/.ssh/config)
	a.sync(t)
	b.sync(t)
	a.sync(t)
	want := []string{"db=10.0.0.2", "web=10.0.0.1"}
	equal(t, b.names(t), want)
	equal(t, a.names(t), want)

	// Signing in again (state reset) doesn't duplicate either.
	if err := b.engine.State.Reset(); err != nil {
		t.Fatal(err)
	}
	b.sync(t)
	a.sync(t)
	equal(t, b.names(t), want)
	equal(t, a.names(t), want)
}
