package cloudsync

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

const otherVault = "team-vault-0000002"

// teamInstall is a signed-in app with two team vaults.
type teamInstall struct {
	*install
	srv    *fakeServer
	teams  *hosts.TeamStore
	vaults []Vault
}

func newTeamInstall(t *testing.T) *teamInstall {
	t.Helper()
	f, srv := newFake(t)
	a := &teamInstall{install: newInstall(t, &memKeyring{m: map[string]string{}}), srv: f}
	var err error
	if a.teams, err = hosts.OpenTeams(filepath.Join(a.dir, "teams.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.teams.Close() })
	f.mu.Lock()
	f.shared = map[string]bool{}
	for _, id := range []string{teamVault, otherVault} {
		key, err := e2e.NewVaultKey()
		if err != nil {
			t.Fatal(err)
		}
		f.vaults[id], f.shared[id] = &fakeVault{items: map[string]*fakeItem{}}, true
		a.vaults = append(a.vaults, Vault{ID: id, Kind: "team", KeyGen: 1, Key: key})
	}
	f.mu.Unlock()
	a.svc.teams = func(context.Context, *Client, *Session) ([]vaultSync, error) {
		var out []vaultSync
		for _, v := range a.vaults {
			out = append(out, vaultSync{Vault: v, Local: TeamLocal{Store: a.teams, VaultID: v.ID}})
		}
		return out, nil
	}
	if err := a.svc.SignUp(context.Background(), srv.URL, testEmail, testPass); err != nil {
		t.Fatal(err)
	}
	a.svc.bg.Wait()
	return a
}

func (a *teamInstall) add(t *testing.T, vaultID string, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, _, err := a.teams.SaveShared(vaultID, 0, hosts.SharedHost{Name: n, Hostname: "10.0.0.1"}); err != nil {
			t.Fatal(err)
		}
	}
}

// onServer counts the live items of a vault.
func (a *teamInstall) onServer(vaultID string) int {
	a.srv.mu.Lock()
	defer a.srv.mu.Unlock()
	n := 0
	for _, it := range a.srv.vaults[vaultID].items {
		if !it.deleted {
			n++
		}
	}
	return n
}

func (a *teamInstall) personalID() string {
	a.svc.mu.Lock()
	defer a.svc.mu.Unlock()
	return a.svc.session.Personal.ID
}

func (a *teamInstall) want(t *testing.T, vaultID string, n int) {
	t.Helper()
	if got := a.onServer(vaultID); got != n {
		t.Fatalf("vault %s has %d items on the server, want %d", vaultID, got, n)
	}
}

func (a *teamInstall) clear(t *testing.T, vaultID string) {
	t.Helper()
	list, err := a.teams.List(vaultID)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range list {
		if err := a.teams.Delete(vaultID, h.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEveryVaultSyncs(t *testing.T) {
	a := newTeamInstall(t)
	if _, err := a.store.Save(hosts.Host{Name: "mine", Hostname: "10.0.0.9"}); err != nil {
		t.Fatal(err)
	}
	a.add(t, teamVault, "web", "db")
	a.add(t, otherVault, "web")
	if err := a.svc.SyncNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.want(t, a.personalID(), 1)
	a.want(t, teamVault, 2)
	a.want(t, otherVault, 1)
	if a.svc.teamStatus[teamVault].LastSync == 0 || a.svc.Status().LastSync == 0 {
		t.Fatalf("status %+v, %+v", a.svc.teamStatus, a.svc.Status())
	}
}

// A vault the server broke doesn't stop the ones after it, or the personal one.
func TestBrokenVaultDoesntStopOthers(t *testing.T) {
	a := newTeamInstall(t)
	last := a.svc.teamStatus[teamVault].LastSync // from the sync after signing up
	a.srv.mu.Lock()
	a.srv.vaults[teamVault].seq = 1
	a.srv.vaults[teamVault].items["bad"] = &fakeItem{version: 1, keyGen: 1, data: "AAAA", seq: 1}
	a.srv.mu.Unlock()
	if _, err := a.store.Save(hosts.Host{Name: "mine", Hostname: "10.0.0.9"}); err != nil {
		t.Fatal(err)
	}
	a.add(t, otherVault, "web")
	if err := a.svc.SyncNow(context.Background()); err != nil {
		t.Fatalf("a team vault's trouble was reported as the account's: %v", err)
	}
	a.want(t, a.personalID(), 1)
	a.want(t, otherVault, 1)
	if st := a.svc.teamStatus[teamVault]; st.LastError == "" || st.LastSync != last {
		t.Fatalf("broken vault: %+v", st)
	}
	if st := a.svc.teamStatus[otherVault]; st.LastError != "" || st.LastSync == 0 {
		t.Fatalf("good vault: %+v", st)
	}

	// The other way round: a broken personal vault doesn't stop the teams.
	a.srv.mu.Lock()
	p := a.srv.vaults[a.svc.session.Personal.ID]
	p.seq++
	p.items["bad"] = &fakeItem{version: 1, keyGen: 1, data: "AAAA", seq: p.seq}
	a.srv.mu.Unlock()
	a.add(t, otherVault, "db")
	if err := a.svc.SyncNow(context.Background()); err == nil {
		t.Fatal("a broken personal vault wasn't reported")
	}
	a.want(t, otherVault, 2)
}

// The question before many deletions is asked per vault, and the answer counts for that vault only.
func TestMassDeletePerVault(t *testing.T) {
	a := newTeamInstall(t)
	ctx := context.Background()
	names := []string{"h1", "h2", "h3", "h4"}
	a.add(t, teamVault, names...)
	a.add(t, otherVault, names...)
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	a.clear(t, teamVault)
	a.clear(t, otherVault)
	_ = a.svc.SyncNow(ctx)
	for _, id := range []string{teamVault, otherVault} {
		if st := a.svc.teamStatus[id]; st.DeleteKind != KindHost || st.DeleteCount != 4 {
			t.Fatalf("%s: %+v", id, st)
		}
	}
	if st := a.svc.Status(); st.DeleteKind != "" {
		t.Fatalf("asked about the personal vault: %+v", st)
	}
	// Confirming for the personal vault means nothing for the teams.
	if err := a.svc.ConfirmDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	a.want(t, teamVault, 4)

	a.svc.allowDeletions(teamVault)
	if err := a.svc.restoreDeleted(ctx, otherVault); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	a.want(t, teamVault, 0)
	a.want(t, otherVault, 4)
	if list, _ := a.teams.List(otherVault); len(list) != 4 {
		t.Fatalf("restored %d hosts", len(list))
	}
	if len(a.svc.allowDeletes) != 0 {
		t.Fatalf("confirmations left: %v", a.svc.allowDeletes)
	}
}

// An expired token is renewed once, and every vault still syncs.
func TestTokenExpiresForAllVaults(t *testing.T) {
	a := newTeamInstall(t)
	a.add(t, teamVault, "web")
	a.add(t, otherVault, "web")
	a.srv.mu.Lock()
	clear(a.srv.sessions)
	before := a.srv.tokens
	a.srv.mu.Unlock()
	if err := a.svc.SyncNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.want(t, teamVault, 1)
	a.want(t, otherVault, 1)
	a.srv.mu.Lock()
	defer a.srv.mu.Unlock()
	if n := a.srv.tokens - before; n != 1 {
		t.Fatalf("signed in %d times", n)
	}
}

// A team vault that claims the personal vault's id, or its kind, is left out.
func TestVaultCantPoseAsPersonal(t *testing.T) {
	a := newTeamInstall(t)
	a.vaults[0].ID = a.personalID()
	a.vaults[1].Kind = vaultPersonal
	a.svc.mu.Lock()
	sess := a.svc.session
	a.svc.mu.Unlock()
	if list, err := a.svc.teamVaults(t.Context(), nil, sess); err != nil || len(list) != 0 {
		t.Fatalf("%d vaults, %v", len(list), err)
	}
}

// Without write access nothing is sent, and the vault's version wins over changes made here.
func TestReadOnlyVault(t *testing.T) {
	one, two, _ := team(t)
	id := one.save(t, 0, hosts.SharedHost{Name: "web", Hostname: "10.0.0.1"})
	one.sync(t)
	two.engine.Vault.ReadOnly = true
	two.sync(t)
	two.save(t, two.byName(t, "web").ID, hosts.SharedHost{Name: "web", Hostname: "6.6.6.6"})
	two.save(t, 0, hosts.SharedHost{Name: "extra", Hostname: "10.0.0.7"})
	two.sync(t)
	one.sync(t)
	if list, _ := one.store.List(teamVault); len(list) != 1 || list[0].Hostname != "10.0.0.1" {
		t.Fatalf("a read-only member changed the vault: %+v", list)
	}
	one.save(t, id, hosts.SharedHost{Name: "web", Hostname: "10.0.0.2"})
	one.sync(t)
	two.sync(t)
	if h := two.byName(t, "web"); h.Hostname != "10.0.0.2" {
		t.Fatalf("got %+v", h)
	}
	if list, _ := two.store.List(teamVault); len(list) != 2 {
		t.Fatalf("a conflict copy was made: %+v", list)
	}
}
