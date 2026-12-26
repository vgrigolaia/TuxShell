package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/settings"
)

// pushRaw writes a record the way another (maybe newer) TuxShell would: any kind, any payload.
func pushRaw(t *testing.T, c *computer, itemID string, version uint64, kind string, data []byte) {
	t.Helper()
	sealed, err := c.engine.seal(kind, itemID, version, data)
	if err != nil {
		t.Fatal(err)
	}
	v := c.engine.Session.Personal
	if _, err := c.engine.Client.putItem(context.Background(), v.ID, itemID, version-1, v.KeyGen, sealed, false); err != nil {
		t.Fatal(err)
	}
}

func pendingCount(t *testing.T, c *computer) int {
	t.Helper()
	list, err := c.engine.State.pendingItems()
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func TestStuckCursor(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	f.mu.Lock()
	f.stuckCursor = true
	f.mu.Unlock()
	if err := b.engine.Sync(context.Background()); !errors.Is(err, ErrServerData) {
		t.Fatalf("stuck cursor: %v", err)
	}
}

// A record this TuxShell refuses, or one that points to a host that isn't here yet, waits and is tried again.
func TestPendingItems(t *testing.T) {
	_, a, b := setup(t)
	// A host this version can't store (no address), and a tunnel whose host item doesn't exist yet.
	hostItem, tunnelItem := newID(), newID()
	bad, _ := json.Marshal(hosts.Host{Name: "later"})
	pushRaw(t, a, hostItem, 1, KindHost, bad)
	tun, _ := json.Marshal(syncTunnel{Host: hostItem, Kind: "dynamic", BindPort: 1080})
	pushRaw(t, a, tunnelItem, 1, KindTunnel, tun)
	// And a kind from a newer TuxShell.
	pushRaw(t, a, newID(), 1, "future", []byte(`{"x":1}`))
	b.sync(t)
	if n := pendingCount(t, b); n != 3 {
		t.Fatalf("pending = %d, want 3", n)
	}
	if len(b.names(t)) != 0 || len(b.tunnels(t)) != 0 {
		t.Fatal("refused records were stored")
	}
	// The host is fixed in a newer version: it arrives, and the waiting tunnel with it.
	good, _ := json.Marshal(hosts.Host{Name: "later", Hostname: "10.0.0.9", Port: 22})
	pushRaw(t, a, hostItem, 2, KindHost, good)
	b.sync(t)
	equal(t, b.names(t), []string{"later=10.0.0.9"})
	if ts := b.tunnels(t); len(ts) != 1 || ts[0].HostID != b.byName(t, "later").ID {
		t.Fatalf("tunnels = %+v", ts)
	}
	if n := pendingCount(t, b); n != 1 { // only the unknown kind is left
		t.Fatalf("pending = %d, want 1", n)
	}
}

func TestMassDeleteGuard(t *testing.T) {
	_, a, b := setup(t)
	var ids []int64
	for _, n := range []string{"a1", "a2", "a3", "a4"} {
		ids = append(ids, a.add(t, n, "10.0.0."+n[1:]).ID)
	}
	a.sync(t)
	b.sync(t)
	// One deletion is normal.
	if err := a.store.Delete(ids[0]); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	// Three more of what's left (all of them) stops sync before anything is deleted anywhere.
	for _, id := range ids[1:] {
		if err := a.store.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	err := a.engine.Sync(context.Background())
	var md *MassDeleteError
	if !errors.As(err, &md) || md.Kind != KindHost || md.Count != 3 || md.Total != 3 {
		t.Fatalf("mass delete: %v", err)
	}
	b.sync(t)
	if len(b.names(t)) != 3 {
		t.Fatalf("b lost hosts: %v", b.names(t))
	}
	// "Bring them back".
	if err := RestoreMissing(a.engine.Local, a.engine.State, a.engine.refs(), a.engine.Session.Personal.ID); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	equal(t, a.names(t), []string{"a2=10.0.0.2", "a3=10.0.0.3", "a4=10.0.0.4"})
	// "Delete everywhere".
	list, _ := a.store.List()
	for _, h := range list {
		if err := a.store.Delete(h.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.engine.Sync(context.Background()); !errors.As(err, &md) {
		t.Fatalf("second mass delete: %v", err)
	}
	a.engine.AllowDeletes = true
	a.sync(t)
	b.sync(t)
	if len(b.names(t)) != 0 {
		t.Fatalf("b still has %v", b.names(t))
	}
}

// A settings file that can't be read is replaced by defaults in memory: sync must neither push "no layouts" nor
// overwrite the file.
func TestBrokenSettingsDontSync(t *testing.T) {
	_, a, b := setup(t)
	a.saveLayouts(t, []settings.Layout{{Name: "ops", Tabs: tab(settings.LayoutPane{Kind: "shell"})}})
	if len(a.layouts()) != 1 {
		t.Fatal("layout not saved")
	}
	a.sync(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := settings.NewService(path)
	b.prefs = broken
	b.engine.Local = AppLocal{Store: b.store, Settings: broken}
	b.sync(t)
	if raw, _ := os.ReadFile(path); string(raw) != "{broken" {
		t.Fatalf("settings file overwritten: %q", raw)
	}
	if len(b.layouts()) != 0 || pendingCount(t, b) != 1 {
		t.Fatalf("layouts %v, pending %d", b.layouts(), pendingCount(t, b))
	}
	a.sync(t)
	if len(a.layouts()) != 1 {
		t.Fatal("the broken computer deleted the layout")
	}
	// Once the user saves settings there, layouts sync again.
	if _, err := broken.Save(settings.Defaults()); err != nil {
		t.Fatal(err)
	}
	b.sync(t)
	if len(b.layouts()) != 1 || pendingCount(t, b) != 0 {
		t.Fatalf("after save: layouts %v, pending %d", b.layouts(), pendingCount(t, b))
	}
}

// A redirect would resend the body (with keys) elsewhere: the client doesn't follow it.
func TestNoRedirects(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	_, err := SignUp(context.Background(), NewClient(srv.URL), testEmail, testPass)
	var a *APIError
	if !errors.As(err, &a) || a.Status != http.StatusTemporaryRedirect || hits.Load() != 0 {
		t.Fatalf("redirect: %v, hits %d", err, hits.Load())
	}
}

func TestServiceDeletionCheck(t *testing.T) {
	_, srv := newFake(t)
	ctx := context.Background()
	a := newInstall(t, &memKeyring{m: map[string]string{}})
	for _, n := range []string{"h1", "h2", "h3", "h4"} {
		if _, err := a.store.Save(hosts.Host{Name: n, Hostname: "10.0.0." + n[1:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	// The sync started by signing up must not run in the middle of the deletions below.
	a.svc.bg.Wait()
	deleteAll := func() {
		list, _ := a.store.List()
		for _, h := range list {
			if err := a.store.Delete(h.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	deleteAll()
	err := a.svc.SyncNow(ctx)
	if st := a.svc.Status(); err == nil || !strings.Contains(err.Error(), "4 hosts were deleted") || st.DeleteKind != KindHost || st.DeleteCount != 4 {
		t.Fatalf("err %v, status %+v", err, st)
	}
	if err := a.svc.RestoreDeleted(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.store.List(); len(list) != 4 || a.svc.Status().DeleteKind != "" {
		t.Fatalf("after restore: %d hosts, %+v", len(list), a.svc.Status())
	}
	deleteAll()
	_ = a.svc.SyncNow(ctx)
	if err := a.svc.ConfirmDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	if st := a.svc.Status(); st.DeleteKind != "" || st.LastError != "" {
		t.Fatalf("after confirm: %+v", st)
	}
	// The confirmation was used up: the next mass deletion asks again.
	for _, n := range []string{"n1", "n2", "n3"} {
		if _, err := a.store.Save(hosts.Host{Name: n, Hostname: "10.0.1." + n[1:]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	deleteAll()
	if err := a.svc.SyncNow(ctx); err == nil {
		t.Fatal("second mass deletion went through without asking")
	}
}

// When signing in fails right after the account was made, its Secret Key isn't lost.
func TestSignUpKeyKept(t *testing.T) {
	f, srv := newFake(t)
	ctx := context.Background()
	a := newInstall(t, &memKeyring{m: map[string]string{}})
	f.mu.Lock()
	f.failLogins = 1
	f.mu.Unlock()
	err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass)
	if err == nil || !strings.Contains(err.Error(), "the account was made") || !a.svc.Status().SignUpKey {
		t.Fatalf("err %v, status %+v", err, a.svc.Status())
	}
	if err := a.svc.SignIn(ctx, srv.URL, testEmail, testPass, ""); err != nil {
		t.Fatal(err)
	}
	if st := a.svc.Status(); !st.SignedIn || !st.KitPending || st.SignUpKey {
		t.Fatalf("status after sign-in: %+v", st)
	}
}

func TestFriendlyNewCodes(t *testing.T) {
	for code, want := range map[string]string{
		"verify_locked": "create the account again",
		"email_limit":   "today",
		"vault_full":    "size limit",
	} {
		if got := friendly(&APIError{Status: 400, Code: code}); !strings.Contains(got, want) {
			t.Errorf("%s: %q", code, got)
		}
	}
}
