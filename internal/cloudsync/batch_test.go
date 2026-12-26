package cloudsync

import (
	"context"
	"fmt"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

func saveHosts(t *testing.T, in *install, n int) {
	t.Helper()
	for i := range n {
		h := hosts.Host{Name: fmt.Sprintf("h%d", i), Hostname: fmt.Sprintf("10.0.%d.%d", i/250, i%250+1)}
		if _, err := in.store.Save(h); err != nil {
			t.Fatal(err)
		}
	}
}

// Many records go up in batches of batchItems, not one request each; the other computer gets them all.
func TestPushInBatches(t *testing.T) {
	f, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	saveHosts(t, a, 2*batchItems+5)
	if err := a.svc.SignUp(ctx, srv.URL, "ana@example.com", testPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	puts, batches := f.puts, f.batches
	f.mu.Unlock()
	if puts != 0 || batches != 3 {
		t.Fatalf("puts %d, batches %d; want 0 and 3", puts, batches)
	}

	// Nothing changed: nothing is sent again.
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	again := f.batches
	f.mu.Unlock()
	if again != 3 {
		t.Fatalf("a sync without changes sent %d more batches", again-3)
	}

	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, "ana@example.com", testPass, a.svc.saved.SecretKey); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := b.store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2*batchItems+5 {
		t.Fatalf("other computer has %d hosts", len(list))
	}

	// Deleting a few sends their tombstones in a batch too.
	all, _ := a.store.List()
	for _, h := range all[:2] {
		if err := a.store.Delete(h.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := b.store.List(); len(list) != 2*batchItems+3 {
		t.Fatalf("after deleting 2, the other computer has %d hosts", len(list))
	}
}

// An older server without batch writes gets the records one by one.
func TestPushFallsBackToSingleWrites(t *testing.T) {
	f, srv := newFake(t)
	f.noBatch = true
	ctx := context.Background()
	a := newInstall(t, &memKeyring{m: map[string]string{}})
	saveHosts(t, a, 7)
	if err := a.svc.SignUp(ctx, srv.URL, "ana@example.com", testPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.puts != 7 || f.batches != 0 {
		t.Fatalf("puts %d, batches %d; want 7 and 0", f.puts, f.batches)
	}
}
