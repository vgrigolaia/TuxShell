package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

type memKeyring struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKeyring) Set(s, u, p string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[s+"/"+u] = p
	return nil
}

func (k *memKeyring) Get(s, u string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.m[s+"/"+u]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (k *memKeyring) Delete(s, u string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, s+"/"+u)
	return nil
}

type install struct {
	svc    *Service
	store  *hosts.Store
	dir    string
	kit    string // what the open dialog "picks"
	events []string
	mu     sync.Mutex
}

func newInstall(t *testing.T, kr *memKeyring) *install {
	t.Helper()
	in := &install{dir: t.TempDir()}
	store, err := hosts.Open(filepath.Join(in.dir, "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	st, err := OpenState(filepath.Join(in.dir, "sync.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	in.store = store
	in.svc = NewService(AppLocal{Store: store}, st, kr, in.dir,
		func(name string, _ any) { in.mu.Lock(); in.events = append(in.events, name); in.mu.Unlock() },
		func(name string) (string, error) { return filepath.Join(in.dir, name), nil },
		func() (string, error) { return in.kit, nil },
		func(string) error { return nil })
	return in
}

func TestServiceFlow(t *testing.T) {
	f, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	if _, err := a.store.Save(hosts.Host{Name: "web", Hostname: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}

	if err := a.svc.SignUp(ctx, srv.URL, "Ana@Example.com", "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := a.svc.SignUp(ctx, srv.URL, "Ana@Example.com", testPass); err != nil {
		t.Fatal(err)
	}
	st := a.svc.Status()
	if !st.SignedIn || st.Email != "ana@example.com" || !st.KitPending {
		t.Fatalf("status after sign-up: %+v", st)
	}

	// The kit file holds the Secret Key, is private, and the key never shows up in Status.
	path, err := a.svc.SaveEmergencyKit()
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("kit mode %v", info.Mode())
	}
	kit, _ := os.ReadFile(path)
	sk := a.svc.saved.SecretKey
	if !strings.Contains(string(kit), sk) || a.svc.Status().KitPending {
		t.Fatal("kit missing the key, or still pending")
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}

	// A second computer signs in with the typed key (any case, spaces) and gets the host.
	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, "ana@example.com", testPass, strings.ToLower(strings.ReplaceAll(sk, "-", " "))); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ := b.store.List(); len(list) != 1 || list[0].Name != "web" {
		t.Fatalf("b hosts: %+v", list)
	}
	b.mu.Lock()
	gotChanged := strings.Contains(strings.Join(b.events, ","), EventChanged)
	b.mu.Unlock()
	if !gotChanged {
		t.Fatal("no sync:changed event after pulling")
	}

	// Token expired on the server: the next sync signs in again with the saved keys.
	f.mu.Lock()
	f.sessions = map[string]string{}
	f.mu.Unlock()
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatalf("after expiry: %v", err)
	}

	// Restart: the sign-in comes back from the keyring.
	b2 := newInstall(t, kr)
	b2.svc.entry = b.svc.entry
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	Start(cctx, b2.svc)
	if !b2.svc.Status().SignedIn {
		t.Fatal("not signed in after restart")
	}

	// Sign out: keyring entry gone, hosts stay.
	if err := b.svc.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := kr.Get(keyringService, b.svc.entry); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("keyring entry kept")
	}
	if list, _ := b.store.List(); len(list) != 1 {
		t.Fatal("sign-out deleted hosts")
	}
	if err := b.svc.SyncNow(ctx); err == nil {
		t.Fatal("synced while signed out")
	}
}

func TestSignInErrors(t *testing.T) {
	_, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	a := newInstall(t, kr)
	ctx := context.Background()
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, testPass, "TS1-AAAA"); err == nil {
		t.Fatal("mistyped key accepted")
	}
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, "wrong password!", a.svc.saved.SecretKey); err == nil ||
		err.Error() != wrongLoginText {
		t.Fatalf("wrong password: %v", err)
	}
	if err := b.svc.SignUp(ctx, srv.URL, testEmail, testPass); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("taken email: %v", err)
	}
	if b.svc.Status().SignedIn {
		t.Fatal("signed in after errors")
	}
}

func TestCheckServer(t *testing.T) {
	for in, want := range map[string]string{
		"":                          DefaultURL,
		"https://sync.example.com/": "https://sync.example.com",
		"http://127.0.0.1:8787":     "http://127.0.0.1:8787",
		"http://localhost:8787":     "http://localhost:8787",
		"http://[::1]:8787":         "http://[::1]:8787",
	} {
		if got, err := checkServer(in); err != nil || got != want {
			t.Errorf("checkServer(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"http://sync.example.com", "ftp://x", "https://u:p@x.com", "https://x.com/path", "https://x.com?a=1", "nonsense"} {
		if _, err := checkServer(bad); err == nil {
			t.Errorf("checkServer(%q) accepted", bad)
		}
	}
}

func TestLoadEmergencyKit(t *testing.T) {
	_, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	kitPath, err := a.svc.SaveEmergencyKit()
	if err != nil {
		t.Fatal(err)
	}
	sk := a.svc.saved.SecretKey

	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, testPass, ""); err == nil {
		t.Fatal("signed in without a key")
	}
	// Cancelled dialog.
	if info, err := b.svc.LoadEmergencyKit(); err != nil || info.File != "" {
		t.Fatalf("cancel: %+v %v", info, err)
	}
	// The kit gives the email and server; the key stays in Go.
	b.kit = kitPath
	info, err := b.svc.LoadEmergencyKit()
	if err != nil {
		t.Fatal(err)
	}
	if info.Email != testEmail || info.Server != srv.URL || info.File != filepath.Base(kitPath) {
		t.Fatalf("kit info %+v", info)
	}
	if raw, _ := json.Marshal(info); strings.Contains(string(raw), sk[4:12]) {
		t.Fatal("kit info carries the key")
	}
	if err := b.svc.SignIn(ctx, info.Server, info.Email, testPass, ""); err != nil {
		t.Fatal(err)
	}
	if b.svc.kitKey != nil {
		t.Fatal("loaded key kept after sign-in")
	}

	write := func(name, body string) string {
		p := filepath.Join(b.dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// A note in a password manager export: lower case, spaces instead of dashes, no email.
	b.kit = write("note.txt", "tuxshell sync\nkey: "+strings.ToLower(strings.ReplaceAll(sk, "-", " "))+"\n")
	if info, err := b.svc.LoadEmergencyKit(); err != nil || info.Email != "" || b.svc.kitKey == nil {
		t.Fatalf("note: %+v %v", info, err)
	}
	b.svc.ForgetEmergencyKit()
	if b.svc.kitKey != nil {
		t.Fatal("ForgetEmergencyKit kept the key")
	}
	b.kit = write("empty.txt", "nothing here")
	if _, err := b.svc.LoadEmergencyKit(); !errors.Is(err, errNoKitKey) {
		t.Fatalf("no key: %v", err)
	}
	typo := []byte(sk)
	if typo[10] == 'A' {
		typo[10] = 'B'
	} else {
		typo[10] = 'A'
	}
	b.kit = write("typo.txt", string(typo))
	if _, err := b.svc.LoadEmergencyKit(); !errors.Is(err, e2e.ErrSecretKeyTypo) {
		t.Fatalf("typo: %v", err)
	}
	other, _ := e2e.NewSecretKey()
	b.kit = write("two.txt", sk+"\n"+other.String())
	if _, err := b.svc.LoadEmergencyKit(); !errors.Is(err, errManyKitKeys) {
		t.Fatalf("two keys: %v", err)
	}
	if b.svc.kitKey != nil {
		t.Fatal("a failed load left a key behind")
	}
}

func TestChangePassword(t *testing.T) {
	_, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	if _, err := a.store.Save(hosts.Host{Name: "web", Hostname: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	sk := a.svc.saved.SecretKey
	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, testPass, sk); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}

	const newPass = "a brand new passphrase"
	for _, c := range []struct{ cur, next, want string }{
		{"wrong password!", newPass, "password is wrong"},
		{testPass, "short", "at least"},
		{testPass, testPass, "same as the current"},
	} {
		if err := a.svc.ChangePassword(ctx, c.cur, c.next); err == nil || !strings.Contains(strings.ToLower(err.Error()), c.want) {
			t.Fatalf("ChangePassword(%q, %q) = %v, want %q", c.cur, c.next, err, c.want)
		}
	}
	if err := a.svc.ChangePassword(ctx, testPass, newPass); err != nil {
		t.Fatal(err)
	}
	// This computer keeps syncing, also after a restart (the keyring has the new keys).
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatalf("a after change: %v", err)
	}
	a2 := newInstall(t, kr)
	a2.svc.entry = a.svc.entry
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	Start(cctx, a2.svc)
	if err := a2.svc.run(ctx); err != nil {
		t.Fatalf("a after restart: %v", err)
	}

	// The other computer is asked for the new password and doesn't keep retrying the old keys.
	if err := b.svc.SyncNow(ctx); err == nil {
		t.Fatal("b synced with the old keys")
	}
	if st := b.svc.Status(); !st.NeedsPassword || !st.SignedIn || st.LastError != passwordChangedText {
		t.Fatalf("b status %+v", st)
	}
	if err := b.svc.run(ctx); !errors.Is(err, errNeedsPassword) {
		t.Fatalf("b retried: %v", err)
	}
	if err := b.svc.SignInAgain(ctx, testPass); err == nil || err.Error() != wrongLoginText {
		t.Fatalf("old password: %v", err)
	}
	if err := b.svc.SignInAgain(ctx, newPass); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if st := b.svc.Status(); st.NeedsPassword || st.LastError != "" {
		t.Fatalf("b status after sign-in %+v", st)
	}
	if list, _ := b.store.List(); len(list) != 1 {
		t.Fatalf("b hosts after signing in again: %+v", list)
	}
	// The old password no longer opens the account anywhere.
	c := newInstall(t, kr)
	if err := c.svc.SignIn(ctx, srv.URL, testEmail, testPass, sk); err == nil {
		t.Fatal("old password still signs in")
	}
}

// TestResetPassword: a signed-in computer sets a new password without the old one, and the account stays the same.
func TestResetPassword(t *testing.T) {
	f, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	if _, err := a.store.Save(hosts.Host{Name: "web", Hostname: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.ResetPassword(ctx, "123456", "a brand new passphrase"); !errors.Is(err, errSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	sk, vault := a.svc.saved.SecretKey, a.svc.session.Personal
	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, testPass, sk); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}

	f.mu.Lock()
	clear(f.sessions) // an expired session is renewed on the way
	f.mu.Unlock()
	if err := a.svc.RequestPasswordCode(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	code := f.accounts[testEmail].resetCode
	f.mu.Unlock()
	const newPass = "a brand new passphrase"
	for _, c := range []struct{ code, next, want string }{
		{"12", newPass, "6 digits"},
		{code, "short", "at least"},
		{"000000", newPass, "code is wrong"},
	} {
		if err := a.svc.ResetPassword(ctx, c.code, c.next); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("ResetPassword(%q, %q) = %v, want %q", c.code, c.next, err, c.want)
		}
	}
	if err := a.svc.ResetPassword(ctx, code[:3]+" "+code[3:], newPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatalf("a after the reset: %v", err)
	}
	// The keyring has the new keys: a restart stays signed in.
	a2 := newInstall(t, kr)
	a2.svc.entry = a.svc.entry
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	Start(cctx, a2.svc)
	if err := a2.svc.run(ctx); err != nil {
		t.Fatalf("a after restart: %v", err)
	}
	// The other computer asks for the new password. A new one opens the same vault with the same Secret Key.
	if err := b.svc.SyncNow(ctx); err == nil || !b.svc.Status().NeedsPassword {
		t.Fatalf("b: %v, %+v", err, b.svc.Status())
	}
	c := newInstall(t, kr)
	if err := c.svc.SignIn(ctx, srv.URL, testEmail, testPass, sk); err == nil {
		t.Fatal("the forgotten password still signs in")
	}
	if err := c.svc.SignIn(ctx, srv.URL, testEmail, newPass, sk); err != nil {
		t.Fatal(err)
	}
	if p := c.svc.session.Personal; p.ID != vault.ID || p.Key != vault.Key {
		t.Fatal("another vault after the reset")
	}
	// Deleting the account works with the new password.
	if err := a.svc.DeleteAccount(ctx, newPass); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteAccount(t *testing.T) {
	f, srv := newFake(t)
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	if _, err := a.store.Save(hosts.Host{Name: "web", Hostname: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, testPass, a.svc.saved.SecretKey); err != nil {
		t.Fatal(err)
	}

	if err := a.svc.DeleteAccount(ctx, "wrong password!"); err == nil || err.Error() != "The password is wrong." {
		t.Fatalf("wrong password: %v", err)
	}
	if err := a.svc.DeleteAccount(ctx, testPass); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	_, kept := f.accounts[testEmail]
	f.mu.Unlock()
	if kept {
		t.Fatal("account still on the server")
	}
	if a.svc.Status().SignedIn {
		t.Fatal("still signed in")
	}
	if _, err := kr.Get(keyringService, a.svc.entry); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("keyring entry kept")
	}
	if list, _ := a.store.List(); len(list) != 1 {
		t.Fatal("hosts deleted on this computer")
	}
	// The other computer stops and can sign out; its hosts stay too.
	if err := b.svc.SyncNow(ctx); !errors.Is(err, errNeedsPassword) {
		t.Fatalf("b after delete: %v", err)
	}
	if err := b.svc.SignOut(ctx); err != nil || b.svc.Status().SignedIn {
		t.Fatalf("b sign-out: %v", err)
	}
}

func TestFriendlyTooMany(t *testing.T) {
	if got := friendly(&APIError{Status: 429, Code: "too_many_requests"}); !strings.HasPrefix(got, "Too many attempts") {
		t.Fatal(got)
	}
}

func TestEmailVerification(t *testing.T) {
	f, srv := newFake(t)
	f.requireVerify = true
	kr := &memKeyring{m: map[string]string{}}
	ctx := context.Background()
	a := newInstall(t, kr)
	if _, err := a.store.Save(hosts.Host{Name: "web", Hostname: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SignUp(ctx, srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	if st := a.svc.Status(); !st.NeedsVerify || st.CodeNotSent {
		t.Fatalf("status after sign-up %+v", st)
	}
	// Sync waits: the service keeps the vault closed.
	if err := a.svc.SyncNow(ctx); err == nil || err.Error() != verifyText {
		t.Fatalf("sync before verifying: %v", err)
	}
	if st := a.svc.Status(); !st.NeedsVerify {
		t.Fatal("NeedsVerify cleared by a failed sync")
	}
	for _, bad := range []string{"12345", "abcdef"} {
		if err := a.svc.VerifyEmail(ctx, bad); err == nil || !strings.Contains(err.Error(), "6 digits") {
			t.Fatalf("VerifyEmail(%q) = %v", bad, err)
		}
	}
	if err := a.svc.VerifyEmail(ctx, "999999"); err == nil || !strings.Contains(err.Error(), "code is wrong") {
		t.Fatalf("wrong code: %v", err)
	}
	// A new code replaces the old one.
	f.mu.Lock()
	old := f.accounts[testEmail].code
	f.mu.Unlock()
	if err := a.svc.ResendCode(ctx); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	code := f.accounts[testEmail].code
	f.mu.Unlock()
	if code == old {
		t.Fatal("no new code")
	}
	if err := a.svc.VerifyEmail(ctx, old); err == nil {
		t.Fatal("old code accepted")
	}
	if err := a.svc.VerifyEmail(ctx, code[:3]+" "+code[3:]); err != nil {
		t.Fatal(err)
	}
	if st := a.svc.Status(); st.NeedsVerify {
		t.Fatalf("status after verifying %+v", st)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}

	// Verified on one computer counts on the other: b signs in and syncs right away.
	b := newInstall(t, kr)
	if err := b.svc.SignIn(ctx, srv.URL, testEmail, testPass, a.svc.saved.SecretKey); err != nil {
		t.Fatal(err)
	}
	if err := b.svc.SyncNow(ctx); err != nil || b.svc.Status().NeedsVerify {
		t.Fatalf("b: %v %+v", err, b.svc.Status())
	}
	if list, _ := b.store.List(); len(list) != 1 {
		t.Fatalf("b hosts %+v", list)
	}
}
