package cloudsync

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
)

// TestRealServer runs the two-computer flow against a running sync service, for example the server repo's
// `npm run dev` (wrangler dev --local): TUXSHELL_SYNC_URL=http://localhost:8787 go test ./internal/cloudsync/
// Skipped otherwise.
func TestRealServer(t *testing.T) {
	url := os.Getenv("TUXSHELL_SYNC_URL")
	if url == "" {
		t.Skip("TUXSHELL_SYNC_URL not set")
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	email := "test-" + hex.EncodeToString(b) + "@example.com"
	sk, err := SignUp(context.Background(), NewClient(url), email, testPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Login(context.Background(), NewClient(url), email, "wrong", sk); !errors.Is(err, ErrWrongLogin) {
		t.Fatalf("wrong password: %v", err)
	}
	a, bb := newComputer(t, url, email, sk), newComputer(t, url, email, sk)
	for i := range 5 { // more than one page on the fake; the real page is 500
		a.add(t, "web"+string(rune('a'+i)), "10.0.0.1")
	}
	a.sync(t)
	bb.sync(t)
	equal(t, bb.names(t), a.names(t))

	h := bb.byName(t, "weba")
	h.Hostname = "10.0.0.99"
	_, _ = bb.store.Save(h)
	_ = bb.store.Delete(bb.byName(t, "webb").ID)
	bb.sync(t)
	a.sync(t)
	equal(t, a.names(t), bb.names(t))
	if err := a.engine.Client.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
}
