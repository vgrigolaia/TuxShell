package cloudsync

import (
	"context"
	"errors"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// A server that knows the user's encryption public key can wrap a key of its own to it. The client refuses any
// vault key its own identity didn't sign.
func TestServerCantSwapVaultKey(t *testing.T) {
	f, srv := newFake(t)
	ctx := context.Background()
	sk, err := SignUp(ctx, NewClient(srv.URL), testEmail, testPass)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	a := f.accounts[testEmail]
	pub, _ := b64.DecodeString(a.pubEnc)
	evil, _ := e2e.NewVaultKey()
	wrapped, err := e2e.WrapVaultKey(pub, a.vaultID, 1, evil)
	if err != nil {
		f.mu.Unlock()
		t.Fatal(err)
	}
	origWrapped, origSig := a.wrapped, a.sig
	a.wrapped = b64.EncodeToString(wrapped)
	f.mu.Unlock()
	if _, err := Login(ctx, NewClient(srv.URL), testEmail, testPass, sk); !errors.Is(err, ErrServerData) {
		t.Fatalf("swapped key: %v", err)
	}
	// A missing signature is refused too.
	f.mu.Lock()
	a.wrapped, a.sig = origWrapped, ""
	f.mu.Unlock()
	if _, err := Login(ctx, NewClient(srv.URL), testEmail, testPass, sk); !errors.Is(err, ErrServerData) {
		t.Fatalf("no signature: %v", err)
	}
	f.mu.Lock()
	a.sig = origSig
	f.mu.Unlock()
	if _, err := Login(ctx, NewClient(srv.URL), testEmail, testPass, sk); err != nil {
		t.Fatalf("genuine key: %v", err)
	}
}

// The server can't delete records by saying so: a deletion must be a sealed tombstone.
func TestServerCantFakeDeletion(t *testing.T) {
	f, a, b := setup(t)
	a.add(t, "web", "10.0.0.1")
	a.sync(t)
	b.sync(t)
	maps, _ := b.engine.links().all(KindHost)
	if len(maps) != 1 {
		t.Fatalf("maps %+v", maps)
	}
	f.mu.Lock()
	v := f.vaults[b.engine.Session.Personal.ID]
	v.seq++
	v.items[maps[0].ItemID] = &fakeItem{version: 99, keyGen: 1, data: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", deleted: true, seq: v.seq}
	f.mu.Unlock()
	if err := b.engine.Sync(context.Background()); !errors.Is(err, ErrServerData) {
		t.Fatalf("fake deletion: %v", err)
	}
	if list, _ := b.store.List(); len(list) != 1 {
		t.Fatal("host deleted on the server's word")
	}
}

// A real deletion still works end to end.
func TestSealedDeletion(t *testing.T) {
	f, a, b := setup(t)
	h := a.add(t, "web", "10.0.0.1")
	a.sync(t)
	b.sync(t)
	if err := a.store.Delete(h.ID); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	f.mu.Lock()
	for _, it := range f.vaults[a.engine.Session.Personal.ID].items {
		if it.deleted && it.data == "" {
			f.mu.Unlock()
			t.Fatal("deletion without a sealed tombstone")
		}
	}
	f.mu.Unlock()
	b.sync(t)
	if list, _ := b.store.List(); len(list) != 0 {
		t.Fatalf("b hosts %+v", list)
	}
}

func TestPinVault(t *testing.T) {
	_, a, _ := setup(t)
	st := a.engine.State
	if err := st.pinVault("acct", "vaultA00000000000000001", 2); err != nil {
		t.Fatal(err)
	}
	if err := st.pinVault("acct", "vaultA00000000000000001", 3); err != nil {
		t.Fatalf("newer generation: %v", err)
	}
	if err := st.pinVault("acct", "vaultA00000000000000001", 2); !errors.Is(err, ErrServerData) {
		t.Fatalf("older generation: %v", err)
	}
	if err := st.pinVault("acct", "vaultB00000000000000001", 3); !errors.Is(err, ErrServerData) {
		t.Fatalf("other vault: %v", err)
	}
	if err := st.pinVault("other", "vaultB00000000000000001", 1); err != nil {
		t.Fatalf("other account: %v", err)
	}
}

// The client sealed the item for version n+1; a service answering another number is refused.
func TestServerVersionMustMatch(t *testing.T) {
	f, a, _ := setup(t)
	a.add(t, "web", "10.0.0.1")
	f.mu.Lock()
	f.lieVersion = true
	f.mu.Unlock()
	if err := a.engine.Sync(context.Background()); !errors.Is(err, ErrServerData) {
		t.Fatalf("lying version: %v", err)
	}
}
