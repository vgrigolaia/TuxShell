package cloudsync

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// secondVault gives c another vault with its own hosts store and the same sync.db.
func secondVault(t *testing.T, f *fakeServer, c *computer, id string, key e2e.VaultKey) *computer {
	t.Helper()
	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	f.mu.Lock()
	if f.vaults[id] == nil {
		f.vaults[id] = &fakeVault{items: map[string]*fakeItem{}}
		f.shared = map[string]bool{id: true}
	}
	f.mu.Unlock()
	return &computer{store: store, prefs: c.prefs, engine: &Engine{Client: c.engine.Client, Session: c.engine.Session,
		Vault: Vault{ID: id, Kind: "team", KeyGen: 1, Key: key}, State: c.engine.State, Local: AppLocal{Store: store}}}
}

func only(t *testing.T, c *computer) mapping {
	t.Helper()
	maps, err := c.engine.links().all(KindHost)
	if err != nil || len(maps) != 1 {
		t.Fatalf("links = %+v, %v; want one", maps, err)
	}
	return maps[0]
}

// An item in one vault with the id of an item in another must not touch the other vault's record: whoever writes to
// a shared vault (or the server) could otherwise change or delete personal hosts.
func TestVaultsDontMix(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	before := only(t, a)

	key, err := e2e.NewVaultKey()
	if err != nil {
		t.Fatal(err)
	}
	team := secondVault(t, f, a, "team-vault-0000001", key)
	// The payload as an app would send it: read back from a store.
	other := secondVault(t, f, a, team.engine.Vault.ID, key)
	other.add(t, "web", "6.6.6.6")
	recs, err := other.engine.Local.Records(KindHost, other.engine.refs())
	if err != nil {
		t.Fatal(err)
	}
	evil := recs[0].Data
	put := func(version uint64, env envelope) {
		t.Helper()
		sealed, err := team.engine.sealEnvelope(before.ItemID, version, env)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := team.engine.Client.putItem(context.Background(), team.engine.Vault.ID, before.ItemID, version-1, 1, sealed, env.Deleted); err != nil {
			t.Fatal(err)
		}
	}
	// A higher version than the personal item's, so it would win if the vaults were mixed up.
	put(1, envelope{Kind: KindHost, Data: evil})
	put(2, envelope{Kind: KindHost, Data: evil})
	team.sync(t)
	equal(t, team.names(t), []string{"web=6.6.6.6"})
	equal(t, a.names(t), []string{"web=10.0.0.1"})
	if got := only(t, a); !reflect.DeepEqual(got, before) {
		t.Fatalf("personal link changed: %+v, was %+v", got, before)
	}

	put(3, envelope{Kind: KindHost, Deleted: true})
	team.sync(t)
	equal(t, team.names(t), nil)
	a.sync(t)
	b.sync(t)
	equal(t, a.names(t), []string{"web=10.0.0.1"})
	equal(t, b.names(t), []string{"web=10.0.0.1"})
}

// What waits in one vault isn't tried in another.
func TestWaitingPerVault(t *testing.T) {
	_, a, _ := setup(t)
	one, two := a.engine.State.vault("one"), a.engine.State.vault("two")
	if err := one.setPending(RemoteItem{ID: "x", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if err := two.dropPending("x"); err != nil {
		t.Fatal(err)
	}
	if list, _ := two.pendingItems(); len(list) != 0 {
		t.Fatalf("other vault has %v", list)
	}
	if list, _ := one.pendingItems(); len(list) != 1 {
		t.Fatalf("own vault has %v", list)
	}
}

// oldState rewrites sync.db the way TuxShell 1.11 leaves it, and closes it.
func oldState(t *testing.T, s *State) string {
	t.Helper()
	var path string
	if err := s.db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`
		INSERT INTO items SELECT item_id, kind, local_id, version, hash FROM links;
		INSERT INTO pending SELECT item_id, item FROM waiting;
		DELETE FROM meta WHERE key LIKE 'vault:%';
		UPDATE meta SET key = 'vault:' || substr(key, 5) WHERE key LIKE 'pin:%';
		DROP TABLE links; DROP TABLE waiting;`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func reopen(t *testing.T, c *computer, path string) {
	t.Helper()
	st, err := OpenState(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c.engine.State = st
}

// A sync.db from TuxShell 1.11 keeps its links: nothing is sent again, copied, or lost, and edits still sync.
func TestUpgradeFrom111(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.add(t, "db", "10.0.0.2")
	pushRaw(t, a, newID(), 1, "from-the-future", []byte(`{}`)) // waits here
	a.sync(t)
	maps, _ := a.engine.links().all(KindHost)
	path := oldState(t, a.engine.State)

	reopen(t, a, path)
	got, _ := a.engine.links().all(KindHost)
	if len(got) != 2 || len(maps) != 2 {
		t.Fatalf("links after the upgrade %+v, before %+v", got, maps)
	}
	if n := pendingCount(t, a); n != 1 {
		t.Fatalf("waiting = %d, want 1", n)
	}
	f.mu.Lock()
	seq := vaultOf(f, a).seq
	f.mu.Unlock()
	a.sync(t)
	f.mu.Lock()
	after := vaultOf(f, a).seq
	f.mu.Unlock()
	if after != seq {
		t.Fatalf("the first sync after the upgrade wrote something (seq %d, was %d)", after, seq)
	}
	want := []string{"db=10.0.0.2", "web=10.0.0.1"}
	equal(t, a.names(t), want)

	// A host deleted here is still known, so it goes away on the other computer too.
	b.sync(t)
	if err := a.store.Delete(a.byName(t, "db").ID); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	b.sync(t)
	equal(t, b.names(t), []string{"web=10.0.0.1"})

	// Opening it again changes nothing.
	_ = a.engine.State.Close()
	reopen(t, a, path)
	only(t, a)
}

// pin111 is TuxShell 1.11's check of the personal vault, the first thing its sync does.
func pin111(t *testing.T, db *sql.DB, accountID string) string {
	t.Helper()
	var v string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "vault:"+accountID).Scan(&v); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return v
}

// Going back to 1.11 with an upgraded sync.db stops its sync (it can't see the links and would copy every record).
// Signing out and in there works, and coming back later takes over what 1.11 stored.
func TestBackTo111(t *testing.T) {
	_, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	acct, vaultID := a.engine.Session.AccountID, a.engine.Vault.ID
	path := oldState(t, a.engine.State)
	reopen(t, a, path)
	db := a.engine.State.db
	if v := pin111(t, db, acct); v != oldPinMoved {
		t.Fatalf("1.11 would find %q and sync", v)
	}

	// Signed out in 1.11: its Reset doesn't know the new tables. The links left behind are stale.
	const reset111 = `DELETE FROM items; DELETE FROM meta; DELETE FROM pending; DELETE FROM remote;`
	if _, err := db.Exec(reset111); err != nil {
		t.Fatal(err)
	}
	_ = a.engine.State.Close()
	reopen(t, a, path)
	if maps, _ := a.engine.links().all(KindHost); len(maps) != 0 {
		t.Fatalf("stale links kept: %+v", maps)
	}

	// Signed in again in 1.11, which linked the host at version 1.
	db = a.engine.State.db
	b.sync(t)
	m := only(t, b)
	if _, err := db.Exec(`INSERT INTO items VALUES (?, ?, ?, ?, ?)`, m.ItemID, m.Kind, a.byName(t, "web").ID, m.Version, m.Hash); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO meta VALUES (?, ?)`, "vault:"+acct, vaultID+" 1"); err != nil {
		t.Fatal(err)
	}
	_ = a.engine.State.Close()
	reopen(t, a, path)
	if got := only(t, a); got.ItemID != m.ItemID {
		t.Fatalf("link = %+v, want %+v", got, m)
	}
	a.sync(t)
	equal(t, a.names(t), []string{"web=10.0.0.1"})
	b.sync(t)
	equal(t, b.names(t), []string{"web=10.0.0.1"})
}
