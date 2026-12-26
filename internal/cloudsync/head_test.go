package cloudsync

import (
	"context"
	"errors"
	"testing"
)

// snapshot copies a vault as the fake server holds it (a backup the server could serve later).
func snapshot(v *fakeVault) *fakeVault {
	c := &fakeVault{seq: v.seq, head: v.head, items: map[string]*fakeItem{}}
	for id, it := range v.items {
		cp := *it
		c.items[id] = &cp
	}
	return c
}

func vaultOf(f *fakeServer, c *computer) *fakeVault { return f.vaults[c.engine.Session.Personal.ID] }

// A sync that writes signs the vault; the other computer checks it, and a sync with no changes signs nothing.
func TestHeadSignedAndChecked(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.add(t, "db", "10.0.0.2")
	a.sync(t)
	f.mu.Lock()
	v := vaultOf(f, a)
	heads, head := v.heads, v.head
	f.mu.Unlock()
	if heads != 1 || head == "" {
		t.Fatalf("heads %d after the first sync", heads)
	}
	a.sync(t)
	b.sync(t)
	equal(t, b.names(t), []string{"db=10.0.0.2", "web=10.0.0.1"})
	f.mu.Lock()
	heads = v.heads
	f.mu.Unlock()
	if heads != 1 {
		t.Fatalf("syncs without changes signed again: %d heads", heads)
	}
	if b.engine.headSeq == 0 {
		t.Fatal("the other computer didn't see the head")
	}

	// b edits; its head covers a's items too, and a accepts it.
	h := b.byName(t, "web")
	h.Hostname = "10.0.0.9"
	if _, err := b.store.Save(h); err != nil {
		t.Fatal(err)
	}
	b.sync(t)
	a.sync(t)
	equal(t, a.names(t), []string{"db=10.0.0.2", "web=10.0.0.9"})
}

// A server that goes back to an older copy (with its older, validly signed head) is caught.
func TestHeadRollback(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	f.mu.Lock()
	old := snapshot(vaultOf(f, a))
	f.mu.Unlock()
	a.add(t, "db", "10.0.0.2")
	a.sync(t)
	b.sync(t)

	f.mu.Lock()
	f.vaults[a.engine.Session.Personal.ID] = old
	f.mu.Unlock()
	for name, c := range map[string]*computer{"a": a, "b": b} {
		if err := c.engine.Sync(context.Background()); !errors.Is(err, ErrRollback) {
			t.Fatalf("%s after a rollback: %v", name, err)
		}
	}
	if friendly(ErrRollback) == friendly(ErrServerData) {
		t.Error("a rollback gets the generic message")
	}
}

// The head can't be removed once seen.
func TestHeadRemoved(t *testing.T) {
	f, a, _ := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	f.mu.Lock()
	vaultOf(f, a).head = ""
	f.mu.Unlock()
	if err := a.engine.Sync(context.Background()); !errors.Is(err, ErrRollback) {
		t.Fatalf("head removed: %v", err)
	}
}

// Dropping an item (here a deletion, so the host would come back) doesn't match the signed digest.
func TestHeadCatchesDroppedItem(t *testing.T) {
	f, srv := newFake(t)
	sk, err := SignUp(context.Background(), NewClient(srv.URL), testEmail, testPass)
	if err != nil {
		t.Fatal(err)
	}
	a := newComputer(t, srv.URL, testEmail, sk)
	a.add(t, "web", "10.0.0.1")
	a.add(t, "db", "10.0.0.2")
	a.add(t, "mail", "10.0.0.3")
	a.sync(t)
	if err := a.store.Delete(a.byName(t, "web").ID); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	a.add(t, "dns", "10.0.0.4")
	a.sync(t)

	f.mu.Lock()
	v := vaultOf(f, a)
	for id, it := range v.items {
		if it.deleted {
			delete(v.items, id)
		}
	}
	f.mu.Unlock()
	// A new computer reads everything from the start and compares with the head.
	c := newComputer(t, srv.URL, testEmail, sk)
	if err := c.engine.Sync(context.Background()); !errors.Is(err, ErrServerData) {
		t.Fatalf("dropped tombstone: %v", err)
	}
}

// A head the account didn't sign, or for another vault, is refused.
func TestHeadForged(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	f.mu.Lock()
	vaultOf(f, a).head = "eyJ2IjoxfQ" // {"v":1}
	f.mu.Unlock()
	if err := b.engine.Sync(context.Background()); !errors.Is(err, ErrServerData) {
		t.Fatalf("garbage head: %v", err)
	}

	// A real head of another account.
	f2, x, _ := setup(t)
	x.add(t, "other", "10.9.9.9")
	x.sync(t)
	f2.mu.Lock()
	foreign := vaultOf(f2, x).head
	f2.mu.Unlock()
	f.mu.Lock()
	vaultOf(f, a).head = foreign
	f.mu.Unlock()
	if err := b.engine.Sync(context.Background()); !errors.Is(err, ErrServerData) {
		t.Fatalf("another account's head: %v", err)
	}
}

// A computer that synced before heads existed pulls once from the start and then checks heads like the others.
func TestHeadUpgrade(t *testing.T) {
	f, a, _ := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	v := a.engine.Session.Personal.ID
	if _, err := a.engine.State.db.Exec(`DELETE FROM remote; DELETE FROM meta WHERE key LIKE 'remote:%' OR key LIKE 'head:%'`); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	vaultOf(f, a).head = ""
	f.mu.Unlock()
	a.add(t, "db", "10.0.0.2")
	a.sync(t)
	if ok, _ := a.engine.State.remoteReady(v); !ok {
		t.Fatal("remote table not rebuilt")
	}
	f.mu.Lock()
	head := vaultOf(f, a).head
	f.mu.Unlock()
	if head == "" {
		t.Fatal("no head after the upgrade")
	}
}
