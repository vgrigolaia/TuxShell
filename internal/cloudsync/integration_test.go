package cloudsync

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/settings"
)

// TestRealServer runs the two-computer flow against a running sync service, for example the server repo's
// `npm run dev` (wrangler dev --local with EMAIL_DEV=log) with its output in a file, which is where the verification
// code is read from:
//
//	npm run dev > /tmp/sync.log 2>&1 &   # in tuxshell-teams
//	TUXSHELL_SYNC_URL=http://localhost:8787 TUXSHELL_SYNC_DEVLOG=/tmp/sync.log go test -run TestRealServer ./internal/cloudsync/
//
// Skipped otherwise.
func TestRealServer(t *testing.T) {
	url, logPath := os.Getenv("TUXSHELL_SYNC_URL"), os.Getenv("TUXSHELL_SYNC_DEVLOG")
	if url == "" || logPath == "" {
		t.Skip("TUXSHELL_SYNC_URL and TUXSHELL_SYNC_DEVLOG not set")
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
	if a.engine.Session.EmailVerified {
		t.Fatal("verified before the code")
	}
	if err := a.engine.Sync(context.Background()); !IsCode(err, "email_unverified") {
		t.Fatalf("sync before verifying: %v", err)
	}
	if err := VerifyEmail(context.Background(), a.engine.Client, a.engine.Session, "000000"); !IsCode(err, "bad_code") && !IsCode(err, "code_expired") {
		t.Fatalf("wrong code: %v", err)
	}
	if err := VerifyEmail(context.Background(), a.engine.Client, a.engine.Session, devCode(t, logPath, email)); err != nil {
		t.Fatal(err)
	}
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

	// A tunnel and a layout point to a host by its item id; b links them to its own copy.
	web := a.byName(t, "webc")
	if _, err := a.store.SaveTunnel(hosts.Tunnel{HostID: web.ID, Kind: "dynamic", BindPort: 1080}); err != nil {
		t.Fatal(err)
	}
	a.saveLayouts(t, []settings.Layout{{Name: "Ops", Tabs: tab(settings.LayoutPane{Kind: "host", HostID: web.ID})}})
	a.sync(t)
	bb.sync(t)
	if tl := bb.tunnels(t); len(tl) != 1 || tl[0].HostID != bb.byName(t, "webc").ID {
		t.Fatalf("b tunnels %+v", tl)
	}
	if p := bb.layout(t, "Ops").Tabs[0].Panes; p[0].HostID != bb.byName(t, "webc").ID {
		t.Fatalf("b layout %+v", p)
	}

	// Change the password on a: b's session ends, the old password stops working, the new one opens the same vault.
	const newPass = "a brand new passphrase"
	if err := ChangePassword(context.Background(), a.engine.Client, a.engine.Session, sk, "wrong password!", newPass); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong current password: %v", err)
	}
	if err := ChangePassword(context.Background(), a.engine.Client, a.engine.Session, sk, testPass, newPass); err != nil {
		t.Fatal(err)
	}
	if err := bb.engine.Sync(context.Background()); !IsCode(err, "no_session") {
		t.Fatalf("b after change: %v", err)
	}
	if _, err := Login(context.Background(), NewClient(url), email, testPass, sk); !errors.Is(err, ErrWrongLogin) {
		t.Fatalf("old password: %v", err)
	}
	s2, err := Login(context.Background(), NewClient(url), email, newPass, sk)
	if err != nil || s2.Personal.ID != a.engine.Session.Personal.ID || s2.Personal.Key != a.engine.Session.Personal.Key {
		t.Fatalf("new password: %v", err)
	}
	a.sync(t)

	// Forgotten: the same computer sets another one with an emailed code.
	const resetPass = "yet another passphrase"
	oldCode := devCode(t, logPath, email)
	if err := RequestPasswordCode(context.Background(), a.engine.Client); err != nil {
		t.Fatal(err)
	}
	code := oldCode
	for i := 0; i < 50 && code == oldCode; i++ {
		time.Sleep(100 * time.Millisecond)
		code = devCode(t, logPath, email)
	}
	if err := ResetPassword(context.Background(), a.engine.Client, a.engine.Session, sk, code, resetPass); err != nil {
		t.Fatal(err)
	}
	if _, err := Login(context.Background(), NewClient(url), email, newPass, sk); !errors.Is(err, ErrWrongLogin) {
		t.Fatalf("forgotten password: %v", err)
	}
	s3, err := Login(context.Background(), NewClient(url), email, resetPass, sk)
	if err != nil || s3.Personal.Key != a.engine.Session.Personal.Key {
		t.Fatalf("reset password: %v", err)
	}
	a.sync(t)

	// Delete the account: the password is checked, then nothing of it is left to sign in to.
	if err := DeleteAccount(context.Background(), a.engine.Client, a.engine.Session, sk, testPass); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("delete with the old password: %v", err)
	}
	if err := DeleteAccount(context.Background(), a.engine.Client, a.engine.Session, sk, resetPass); err != nil {
		t.Fatal(err)
	}
	if _, err := Login(context.Background(), NewClient(url), email, resetPass, sk); !errors.Is(err, ErrWrongLogin) {
		t.Fatalf("login after delete: %v", err)
	}
}

// devCode finds the verification code wrangler dev printed for email (EMAIL_DEV=log).
func devCode(t *testing.T, path, email string) string {
	t.Helper()
	re := regexp.MustCompile(`verification code for ` + regexp.QuoteMeta(email) + `: (\d{6})`)
	for range 50 {
		b, _ := os.ReadFile(path)
		if m := re.FindAllSubmatch(b, -1); len(m) > 0 {
			return string(m[len(m)-1][1])
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("no code for %s in %s", email, path)
	return ""
}
