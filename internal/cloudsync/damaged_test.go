package cloudsync

import (
	"errors"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// leave puts an item with this content into the vault, signed by p and under p's key, as a changed app could.
func (w world) leave(t *testing.T, p *person, team, vault, item string, version uint64, plain string) {
	t.Helper()
	me, key := p.svc.session, p.svc.now.byID[team].keys[vault]
	gen := p.gen(vault)
	sealed, err := e2e.SealTeamItem(team, me.Identity, me.AccountID, key, e2e.ItemRef{VaultID: vault, ItemID: item, Version: version, KeyGen: gen}, []byte(plain))
	must(t, err)
	w.leaveRaw(t, vault, item, version, gen, sealed)
}

func (w world) leaveRaw(t *testing.T, vault, item string, version, gen uint64, sealed []byte) {
	t.Helper()
	w.fake.mu.Lock()
	defer w.fake.mu.Unlock()
	if _, code := w.fake.write(w.fake.vaults[vault], item, version-1, gen, b64.EncodeToString(sealed), false); code != "" {
		t.Fatal(code)
	}
}

// itemOf is the sync id of one of p's hosts.
func (p *person) itemOf(t *testing.T, vault, name string) string {
	t.Helper()
	id, ok := p.svc.state.vault(vault).itemOf(KindHost, p.find(t, vault, name))
	if !ok {
		t.Fatalf("%s isn't linked", name)
	}
	return id
}

// One writer can't stop a vault for everyone with items nobody can read, and a key change cleans them up.
func TestDamagedItems(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	team := ana.only(t).ID
	gleb := w.signUp(t, "gleb")
	ana.admit(t, gleb, "member", map[string]int{vault: 2})
	ana.save(t, vault, 0, "db", "10.0.0.3")
	ana.sync(t)
	beka.sync(t)
	gleb.sync(t)

	web, db := ana.itemOf(t, vault, "web"), ana.itemOf(t, vault, "db")
	w.leaveRaw(t, vault, web, 2, 1, []byte(strings.Repeat("x", 5000)))                     // not encrypted at all
	w.leave(t, gleb, team, vault, db, 2, `{"k":"snippet","d":{"name":"a","command":"b"}}`) // another kind
	w.leave(t, gleb, team, vault, "damaged-item-0001", 1, `not json`)
	for _, p := range []*person{ana, beka} {
		must(t, p.svc.SyncNow(t.Context()))
		if v := p.vault(t, vault); !strings.HasPrefix(v.LastError, "3 records") || v.LastSync == 0 {
			t.Fatalf("%s: %+v", p.email, v)
		}
	}
	same(t, vault, two, ana, beka)

	// The rest goes on, and what was damaged isn't sent over.
	beka.save(t, vault, 0, "new", "10.0.0.4")
	beka.save(t, vault, beka.find(t, vault, "web"), "web", "10.0.0.99")
	for _, p := range []*person{beka, ana, ana} {
		must(t, p.svc.SyncNow(t.Context()))
		if v := p.vault(t, vault); !strings.HasPrefix(v.LastError, "3 records") {
			t.Fatalf("%s: %+v", p.email, v)
		}
	}
	const all = "db=10.0.0.3 new=10.0.0.4 web=10.0.0.1"
	same(t, vault, all, ana)

	must(t, ana.teams.Remove(t.Context(), team, ana.member(t, gleb.email).Account))
	ana.svc.bg.Wait()
	n, err := ana.teams.ChangeKey(t.Context(), team, vault, "")
	must(t, err)
	if n != 3 {
		t.Fatalf("asked about %d", n)
	}
	ana.change(t, team, vault, leftKeep) // damaged ones can't be kept
	beka.sync(t)
	ana.sync(t)
	for _, p := range []*person{ana, beka} {
		if v := p.vault(t, vault); v.LastError != "" {
			t.Fatalf("%s: %+v", p.email, v)
		}
	}
	// Beka's change was waiting for the repaired record.
	same(t, vault, "db=10.0.0.3 new=10.0.0.4 web=10.0.0.99", ana, beka)
}

// A damaged item is only passed over in a team. The personal vault has no other writers: there sync stops.
func TestDamagedPersonalItemStops(t *testing.T) {
	w := fakeWorld(t)
	ana := w.signUp(t, "ana")
	ana.sync(t)
	w.leaveRaw(t, ana.svc.session.Personal.ID, "damaged-item-0001", 1, 1, []byte(strings.Repeat("x", 100)))
	if err := ana.svc.SyncNow(t.Context()); err == nil || ana.svc.Status().LastError != friendly(ErrServerData) {
		t.Fatalf("%v, %+v", err, ana.svc.Status())
	}
}

// A team can't bring its records into a vault of another team by using its id.
func TestVaultIDOfAnotherTeam(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	_, err := beka.store.SaveVault(hosts.VaultInfo{ID: vault, TeamID: "other", TeamName: "Evil", Name: "Servers"})
	if !errors.Is(err, hosts.ErrOtherTeam) {
		t.Fatal(err)
	}
	if v, err := beka.store.Vaults(); err != nil || len(v) != 1 || v[0].TeamName != "Ops" {
		t.Fatalf("%+v %v", v, err)
	}
	// The other way round: the id is already another team's when this team comes in.
	cira := w.signUp(t, "cira")
	ana.admit(t, cira, "member", map[string]int{vault: 2})
	must(t, cira.store.DeleteVault(vault))
	_, err = cira.store.SaveVault(hosts.VaultInfo{ID: vault, TeamID: "first", TeamName: "First", Name: "Mine"})
	must(t, err)
	cira.save(t, vault, 0, "mine", "10.1.1.1")
	must(t, cira.svc.SyncNow(t.Context()))
	same(t, vault, "mine=10.1.1.1", cira)
	if v := cira.vault(t, vault); v.LastError != friendly(ErrServerData) {
		t.Fatalf("%+v", v)
	}
}
