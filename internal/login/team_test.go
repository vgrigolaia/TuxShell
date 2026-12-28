package login

import (
	"path/filepath"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/askpass"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

const vaultID = "vault-a"

// teamSetup is setup with f.host in a team vault and a password saved for it.
func teamSetup(t *testing.T) *fixture {
	t.Helper()
	f := setup(t)
	teams, err := hosts.OpenTeams(filepath.Join(t.TempDir(), "teams.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = teams.Close() })
	f.svc.hosts.Teams = teams
	f.share(t, 0, "10.0.0.7")
	if err := f.svc.setPassword(f.host.ID, "right", f.svc.Target(f.host.ID)); err != nil {
		t.Fatal(err)
	}
	return f
}

// share is a teammate saving the host with that address.
func (f *fixture) share(t *testing.T, id int64, address string) {
	t.Helper()
	id, _, err := f.svc.hosts.Teams.SaveShared(vaultID, id, hosts.SharedHost{Name: "db", Hostname: address, User: "root"})
	if err != nil {
		t.Fatal(err)
	}
	if f.host, err = f.svc.hosts.Get(id); err != nil {
		t.Fatal(err)
	}
}

// answer types pw into the next password box and returns the box.
func (f *fixture) answer(pw string, remember bool) <-chan PasswordRequest {
	box := make(chan PasswordRequest, 1)
	go func() {
		r := <-f.asked
		box <- r
		_ = f.svc.sendAnswer(r.RequestID, pw, remember)
	}()
	return box
}

func TestTeamPassword(t *testing.T) {
	f := teamSetup(t)
	token, end := f.session(t)
	defer end()
	if r := f.prompt(token, "root@10.0.0.7's password: ", 4242); r.Action != askpass.ActionAnswer || r.Answer != "right" {
		t.Fatalf("%+v", r)
	}
}

// A session for the changed address never gets the password saved for the old one.
func TestTeamPasswordAfterChange(t *testing.T) {
	f := teamSetup(t)
	f.share(t, f.host.ID, "6.6.6.6")
	token, end := f.session(t)
	defer end()
	f.answer("typed", false)
	if r := f.prompt(token, "root@6.6.6.6's password: ", 4242); r.Answer == "right" {
		t.Fatal("the saved password went to the changed address")
	}
}

// The host changes, and the change is approved with a new password, while an old session still asks. That session goes to
// the old address, so it must not get the new password, and what is typed for it isn't kept for the new address.
func TestTeamChangeDuringSession(t *testing.T) {
	f := teamSetup(t)
	token, end := f.session(t)
	defer end()
	f.share(t, f.host.ID, "10.0.0.8")
	target := f.svc.Target(f.host.ID)
	if err := f.svc.hosts.Teams.Approve(f.host.ID, target); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.setPassword(f.host.ID, "for the new one", target); err != nil {
		t.Fatal(err)
	}
	asked := f.answer("typed", true)
	r := f.prompt(token, "root@10.0.0.7's password: ", 4242)
	if r.Answer != "typed" {
		t.Fatalf("answered %+v", r)
	}
	if req := <-asked; req.CanSave {
		t.Error("offered to save a password for a target the host doesn't have any more")
	}
	if pw, _ := f.svc.secrets.Get(f.host.ID); pw == "typed" {
		t.Error("kept the old target's password for the new one")
	}
}

func TestSetTeamPasswordForStaleTarget(t *testing.T) {
	f := teamSetup(t)
	old := f.svc.Target(f.host.ID)
	f.share(t, f.host.ID, "6.6.6.6")
	if err := f.svc.Service().SetTeamPassword(f.host.ID, "x", old); err == nil {
		t.Fatal("saved for a target that changed")
	}
	if err := f.svc.Service().SetPassword(f.host.ID, "x"); err == nil {
		t.Fatal("saved without a target")
	}
}

// "Forget all" also removes passwords that are held back.
func TestForgetAllHeldBack(t *testing.T) {
	f := teamSetup(t)
	f.share(t, f.host.ID, "6.6.6.6")
	if st, err := f.svc.status(); err != nil || st.Saved != 1 {
		t.Fatalf("%+v, %v", st, err)
	}
	if n, err := f.svc.forgetAll(); err != nil || n != 1 || len(f.kr) != 0 {
		t.Fatalf("%d, %v, keyring %v", n, err, len(f.kr))
	}
}
