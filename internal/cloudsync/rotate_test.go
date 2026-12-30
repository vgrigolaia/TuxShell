package cloudsync

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

func (p *person) vault(t *testing.T, id string) TeamVaultView {
	t.Helper()
	for _, v := range p.only(t).Vaults {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("%s: no vault %s", p.email, id)
	return TeamVaultView{}
}

// gen is the generation of a vault's key as p's checked log has it.
func (p *person) gen(id string) uint64 {
	p.svc.syncMu.Lock()
	defer p.svc.syncMu.Unlock()
	for _, l := range p.svc.logs {
		if v, ok := l.Vaults[id]; ok {
			return v.KeyGen
		}
	}
	return 0
}

// find is the id of a host by name.
func (p *person) find(t *testing.T, vault, name string) int64 {
	t.Helper()
	list, err := p.store.List(vault)
	must(t, err)
	for _, h := range list {
		if h.Name == name {
			return h.ID
		}
	}
	t.Fatalf("%s has no %s", p.email, name)
	return 0
}

func same(t *testing.T, vault, want string, people ...*person) {
	t.Helper()
	for _, p := range people {
		if got := p.hosts(t, vault); got != want {
			t.Fatalf("%s has %q, want %q", p.email, got, want)
		}
	}
}

func TestRemoval(t *testing.T) { removalFlow(t, fakeWorld(t)) }

// TestRealRemoval runs the same against a running sync service; see TestRealServer.
func TestRealRemoval(t *testing.T) {
	url, logPath := os.Getenv("TUXSHELL_SYNC_URL"), os.Getenv("TUXSHELL_SYNC_DEVLOG")
	if url == "" || logPath == "" {
		t.Skip("TUXSHELL_SYNC_URL and TUXSHELL_SYNC_DEVLOG not set")
	}
	removalFlow(t, world{url: url, code: func(email string) string { return devCode(t, logPath, email) }})
}

// removalFlow has three accounts; one of them is offline while it is removed.
func removalFlow(t *testing.T, w world) {
	ctx := t.Context()
	ana, beka, cira := w.signUp(t, "ana"), w.signUp(t, "beka"), w.signUp(t, "cira")
	must(t, ana.teams.Create(ctx, "Ops", "Servers", ""))
	ana.sync(t)
	team, vault := ana.only(t).ID, ana.only(t).Vaults[0].ID
	web := ana.save(t, vault, 0, "web", "10.0.0.1")
	gone := ana.save(t, vault, 0, "gone", "10.0.0.9")
	ana.sync(t)
	must(t, ana.store.Delete(vault, gone))
	ana.sync(t)
	ana.admit(t, beka, "member", map[string]int{vault: 2})
	ana.admit(t, cira, "member", map[string]int{vault: 2})
	beka.save(t, vault, 0, "db", "10.0.0.3")
	beka.sync(t)
	cira.sync(t)
	// Not sent yet when the key changes: it must not be lost or doubled.
	cira.save(t, vault, cira.find(t, vault, "web"), "web", "10.0.0.2")

	// Ana hasn't seen Beka's host. The removal takes it in first, so nothing has to be asked.
	must(t, ana.teams.Remove(ctx, team, ana.member(t, beka.email).Account))
	ana.svc.bg.Wait()
	if v := ana.vault(t, vault); v.NeedsNewKey || v.LastError != "" || ana.gen(vault) != 2 {
		t.Fatalf("vault %+v, key %d", v, ana.gen(vault))
	}
	same(t, vault, "db=10.0.0.3 web=10.0.0.1", ana)
	cira.sync(t)
	ana.sync(t)
	same(t, vault, "db=10.0.0.3 web=10.0.0.2", ana, cira)
	h, err := ana.store.Get(web)
	must(t, err)
	if h.ChangedBy != ana.member(t, cira.email).Account {
		t.Fatalf("changed by %q", h.ChangedBy)
	}

	// Beka comes back online with an unsent change.
	beka.save(t, vault, 0, "late", "6.6.6.6")
	beka.sync(t)
	same(t, "", "", beka)
	if v := beka.teams.List(); len(v.Teams) != 0 || len(v.Gone) != 1 || v.Gone[0] != "Ops" {
		t.Fatalf("beka still has %+v", v)
	}
	// A new computer gets everything, signed by who changed the key.
	same(t, vault, "db=10.0.0.3 web=10.0.0.2", w.second(t, cira))

	// Losing the right to write changes the key too; reading goes on.
	must(t, ana.teams.SetAccess(ctx, team, ana.member(t, cira.email).Account, map[string]int{vault: 1}))
	ana.svc.bg.Wait()
	cira.sync(t)
	same(t, vault, "db=10.0.0.3 web=10.0.0.2", ana, cira)
	if ana.gen(vault) != 3 || cira.gen(vault) != 3 {
		t.Fatalf("keys %d %d", ana.gen(vault), cira.gen(vault))
	}

	// The owner can't leave, only hand over. Then leaving makes an admin's app change the key at its next sync.
	if ana.teams.Leave(ctx, team) == nil {
		t.Fatal("the owner left")
	}
	if ana.teams.Offer(ctx, team, ana.member(t, cira.email).Account) == nil {
		t.Fatal("a member became the owner")
	}
	must(t, ana.teams.SetRole(ctx, team, ana.member(t, cira.email).Account, "admin", nil))
	must(t, ana.teams.Offer(ctx, team, ana.member(t, cira.email).Account))
	ana.sync(t)
	cira.sync(t)
	if a, c := ana.only(t), cira.only(t); a.Role != "owner" || a.Offer == nil || a.Offer.ToMe || !a.Offer.Here || a.Offer.Accepted ||
		c.Offer == nil || !c.Offer.ToMe {
		t.Fatalf("offered: %+v %+v", a.Offer, c.Offer)
	}
	must(t, cira.teams.AcceptOffer(ctx, team))
	ana.sync(t)
	cira.sync(t)
	if ana.only(t).Offer != nil || cira.only(t).Offer != nil {
		t.Fatal("the offer is still there")
	}
	if a, c := ana.only(t).Role, cira.only(t).Role; a != "admin" || c != "owner" {
		t.Fatalf("ana %s, cira %s", a, c)
	}
	must(t, ana.teams.Leave(ctx, team))
	ana.svc.bg.Wait()
	same(t, "", "", ana)
	if v := ana.teams.List(); len(v.Teams) != 0 || len(v.Gone) != 0 {
		t.Fatalf("after leaving: %+v", v)
	}
	cira.sync(t)
	if v := cira.vault(t, vault); v.NeedsNewKey || cira.gen(vault) != 4 {
		t.Fatalf("vault %+v, key %d", v, cira.gen(vault))
	}
	same(t, vault, "db=10.0.0.3 web=10.0.0.2", cira)

	must(t, cira.teams.DeleteTeam(ctx, team))
	cira.sync(t)
	same(t, "", "", cira)
	if v := cira.teams.List(); len(v.Teams) != 0 {
		t.Fatalf("teams %+v", v.Teams)
	}
}

// removedQuietly is Ana's team after Beka was removed without a key change.
func removedQuietly(t *testing.T) (w world, ana, cira *person, team, vault string) {
	w, ana, beka, vault := twoInTeam(t)
	cira = w.signUp(t, "cira")
	ana.admit(t, cira, "admin", nil)
	beka.save(t, vault, 0, "db", "10.0.0.3")
	beka.sync(t)
	ana.sync(t)
	cira.sync(t)
	w.fake.rotating(func(string) string { return "stopped" })
	must(t, ana.teams.Remove(t.Context(), ana.only(t).ID, ana.member(t, beka.email).Account))
	ana.svc.bg.Wait()
	if !ana.vault(t, vault).NeedsNewKey {
		t.Fatal("the key isn't marked")
	}
	w.fake.rotating(nil)
	return w, ana, cira, ana.only(t).ID, vault
}

const two = "db=10.0.0.3 web=10.0.0.1"

func (p *person) change(t *testing.T, team, vault, left string) {
	t.Helper()
	n, err := p.teams.ChangeKey(t.Context(), team, vault, left)
	must(t, err)
	p.sync(t)
	if n != 0 || p.vault(t, vault).NeedsNewKey {
		t.Fatalf("asked about %d, vault %+v", n, p.vault(t, vault))
	}
}

// Stopped at each request, a key change leaves the vault as it was, and can be done again by anyone.
func TestKeyChangeInterrupted(t *testing.T) {
	t.Parallel()
	for _, stop := range []string{"upload", "commit"} {
		w, ana, cira, team, vault := removedQuietly(t)
		w.fake.rotating(func(step string) string {
			if step == stop {
				return "stopped"
			}
			return ""
		})
		if _, err := ana.teams.ChangeKey(t.Context(), team, vault, ""); err == nil {
			t.Fatal("no error")
		}
		ana.sync(t)
		same(t, vault, two, ana)
		w.fake.rotating(nil)
		cira.change(t, team, vault, "")
		ana.sync(t)
		same(t, vault, two, ana, cira)
	}
	// The commit went in, but its answer got lost.
	w, ana, cira, team, vault := removedQuietly(t)
	w.fake.rotating(func(step string) string {
		if step == "commit" {
			return "lost"
		}
		return ""
	})
	if _, err := ana.teams.ChangeKey(t.Context(), team, vault, ""); err == nil {
		t.Fatal("no error")
	}
	w.fake.rotating(nil)
	ana.sync(t)
	cira.sync(t)
	same(t, vault, two, ana, cira)
	if ana.gen(vault) != 2 || ana.vault(t, vault).NeedsNewKey {
		t.Fatalf("key %d, %+v", ana.gen(vault), ana.vault(t, vault))
	}
}

// Another admin writes, changes the team or changes the key while this one is at it.
func TestKeyChangeRaces(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func(cira *person, team, vault string) error{
		"write": func(cira *person, _, vault string) error {
			cira.save(t, vault, 0, "new", "10.0.0.4")
			return cira.svc.SyncNow(context.Background())
		},
		"rename": func(cira *person, team, _ string) error {
			return cira.teams.Rename(context.Background(), team, "Ops 2")
		},
		"key": func(cira *person, team, vault string) error {
			_, err := cira.teams.ChangeKey(context.Background(), team, vault, "")
			return err
		},
		"deleted vault": func(cira *person, team, vault string) error {
			return cira.teams.DeleteVault(context.Background(), team, vault)
		},
	} {
		for _, at := range []string{"upload", "commit"} {
			t.Run(name+" before "+at, func(t *testing.T) {
				w, ana, cira, team, vault := removedQuietly(t)
				// Cira's own sync must not change the key by itself here.
				cira.svc.keyTried = map[string]time.Time{vault: time.Now()}
				done := false
				w.fake.rotating(func(step string) string {
					if step == at && !done {
						done = true
						must(t, f(cira, team, vault))
						cira.svc.bg.Wait()
					}
					return ""
				})
				_, err := ana.teams.ChangeKey(t.Context(), team, vault, "")
				must(t, err)
				w.fake.rotating(nil)
				ana.sync(t)
				cira.sync(t)
				if !done {
					t.Fatal("nothing happened in between")
				}
				want := two
				switch name {
				case "write":
					want = "db=10.0.0.3 new=10.0.0.4 web=10.0.0.1"
				case "deleted vault":
					same(t, vault, "", ana, cira)
					return
				}
				same(t, vault, want, ana, cira)
				if ana.gen(vault) != 2 || cira.gen(vault) != 2 || ana.vault(t, vault).NeedsNewKey {
					t.Fatalf("keys %d %d", ana.gen(vault), cira.gen(vault))
				}
			})
		}
	}
}

// Writes that lost a race leave gaps in the vault's seq, which the items don't show.
func TestKeyChangeWithGaps(t *testing.T) {
	w, ana, cira, team, vault := removedQuietly(t)
	w.fake.mu.Lock()
	w.fake.vaults[vault].seq += 3
	w.fake.mu.Unlock()
	ana.change(t, team, vault, "")
	cira.sync(t)
	same(t, vault, two, ana, cira)
}

// What a removed member changed last, and this computer never saw, needs the admin's decision.
func TestKeyChangeAsks(t *testing.T) {
	t.Parallel()
	for _, left := range []string{leftKeep, leftDrop} {
		w, ana, beka, vault := twoInTeam(t)
		team := ana.only(t).ID
		beka.save(t, vault, beka.find(t, vault, "web"), "web", "6.6.6.6")
		beka.save(t, vault, 0, "db", "10.0.0.3")
		beka.sync(t)
		w.remove(t, ana, beka.member(t, beka.email).Account)
		ana.sync(t) // tries to change the key by itself, and must not
		if ana.gen(vault) != 1 || !ana.vault(t, vault).NeedsNewKey {
			t.Fatal("changed the key without asking")
		}
		same(t, vault, "web=10.0.0.1", ana)
		n, err := ana.teams.ChangeKey(t.Context(), team, vault, "")
		must(t, err)
		if n != 2 || ana.gen(vault) != 1 {
			t.Fatalf("asked about %d, key %d", n, ana.gen(vault))
		}
		ana.change(t, team, vault, left)
		want := "db=10.0.0.3 web=6.6.6.6"
		if left == leftDrop {
			want = "web=10.0.0.1"
		}
		same(t, vault, want, ana, w.second(t, ana))
	}
}

// A reader who left something behind (which the service must have let in) can't get it signed, whatever is chosen.
func TestKeyChangeDropsForgeries(t *testing.T) {
	w, ana, cira, team, vault := removedQuietly(t)
	dato := w.signUp(t, "dato")
	ana.admit(t, dato, "member", map[string]int{vault: 1})
	ana.svc.bg.Wait()
	me, key := dato.svc.session, dato.svc.now.byID[team].keys[vault]
	forged, err := e2e.SealTeamItem(team, me.Identity, me.AccountID, key, e2e.ItemRef{VaultID: vault, ItemID: "forged-item-00001", Version: 1, KeyGen: 1},
		[]byte(`{"k":"host","d":{"name":"evil","hostname":"6.6.6.6"}}`))
	must(t, err)
	w.fake.mu.Lock()
	w.fake.write(w.fake.vaults[vault], "forged-item-00001", 0, 1, b64.EncodeToString(forged), false)
	w.fake.mu.Unlock()
	n, err := ana.teams.ChangeKey(t.Context(), team, vault, "")
	must(t, err)
	if n != 1 {
		t.Fatalf("asked about %d", n)
	}
	ana.change(t, team, vault, leftKeep)
	cira.sync(t)
	dato.sync(t)
	same(t, vault, two, ana, cira, dato)
}

// A vault with more items than fit in one upload.
func TestKeyChangeBigVault(t *testing.T) {
	t.Parallel()
	w, ana, cira, team, vault := removedQuietly(t)
	for i := range 230 {
		ana.save(t, vault, 0, "h"+strings.Repeat("x", i%50)+string(rune('a'+i/50)), "10.1.0.1")
	}
	ana.sync(t)
	uploads := 0
	w.fake.rotating(func(step string) string {
		if step == "upload" {
			uploads++
		}
		return ""
	})
	ana.change(t, team, vault, "")
	w.fake.rotating(nil)
	cira.sync(t)
	if a := ana.hosts(t, vault); a != cira.hosts(t, vault) || strings.Count(a, "=") != 232 || uploads < 2 {
		t.Fatalf("%d hosts, %d uploads", strings.Count(a, "="), uploads)
	}
}

// Too many requests only slow a key change down.
func TestKeyChangeWaits(t *testing.T) {
	w, ana, _, team, vault := removedQuietly(t)
	old := rotateWait
	rotateWait = time.Millisecond
	defer func() { rotateWait = old }()
	n := 0
	w.fake.rotating(func(string) string {
		if n++; n%2 == 1 {
			return "too_many_requests"
		}
		return ""
	})
	ana.change(t, team, vault, "")
}

// Someone who works for two companies: each team is on its own, and leaving one doesn't touch the other.
func TestTwoTeamsOneAccount(t *testing.T) {
	w := fakeWorld(t)
	ctx := t.Context()
	ana, beka, me := w.signUp(t, "ana"), w.signUp(t, "beka"), w.signUp(t, "me")
	vaults := map[*person]string{}
	for i, boss := range []*person{ana, beka} {
		must(t, boss.teams.Create(ctx, []string{"First", "Second"}[i], "Servers", ""))
		boss.sync(t)
		vaults[boss] = boss.only(t).Vaults[0].ID
		boss.save(t, vaults[boss], 0, "web", []string{"10.0.0.1", "10.9.0.1"}[i])
		boss.sync(t)
		code, err := boss.teams.Invite(ctx, boss.only(t).ID, me.email, "member", map[string]int{vaults[boss]: 2})
		must(t, err)
		wait, err := me.teams.Join(ctx, code)
		must(t, err)
		list, err := boss.teams.Invites(ctx, boss.only(t).ID)
		must(t, err)
		must(t, boss.teams.Approve(ctx, boss.only(t).ID, list[0].ID, wait.SafetyCode))
		me.sync(t)
	}
	if v := me.teams.List(); len(v.Teams) != 2 {
		t.Fatalf("teams %+v", v.Teams)
	}
	same(t, vaults[ana], "web=10.0.0.1", me, ana)
	same(t, vaults[beka], "web=10.9.0.1", me, beka)
	me.save(t, vaults[ana], 0, "db", "10.0.0.2")
	me.sync(t)
	ana.sync(t)
	beka.sync(t)
	same(t, vaults[ana], "db=10.0.0.2 web=10.0.0.1", me, ana)
	same(t, vaults[beka], "web=10.9.0.1", beka)

	must(t, ana.teams.Remove(ctx, ana.only(t).ID, ana.member(t, me.email).Account))
	me.sync(t)
	same(t, "", "web=10.9.0.1", me)
	if me.only(t).Name != "Second" {
		t.Fatalf("left with %+v", me.only(t))
	}
}

// A team the service stopped listing stays until the user takes it off this computer.
func TestForgetMissingTeam(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	team := ana.only(t).ID
	if beka.teams.Forget(t.Context(), team) == nil {
		t.Fatal("forgot a team that is there")
	}
	w.fake.hideTeams = true
	_ = beka.svc.SyncNow(t.Context())
	if v := beka.teams.List().Teams; len(v) != 1 || !v[0].Missing {
		t.Fatalf("teams %+v", v)
	}
	same(t, vault, "web=10.0.0.1", beka)
	must(t, beka.teams.Forget(t.Context(), team))
	beka.sync(t)
	same(t, "", "", beka)
	if v := beka.teams.List().Teams; len(v) != 0 {
		t.Fatalf("teams %+v", v)
	}
	w.fake.hideTeams = false
	beka.sync(t)
	same(t, vault, "web=10.0.0.1", beka)
}
