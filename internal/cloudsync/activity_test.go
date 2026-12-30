package cloudsync

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// did lists a team's activity as short lines, oldest first; of the team log only with log.
func (p *person) did(t *testing.T, log bool) string {
	t.Helper()
	list, err := p.teams.Activity(p.only(t).ID)
	must(t, err)
	var out []string
	for i := len(list) - 1; i >= 0; i-- {
		v := list[i]
		if (v.Kind == "") != log {
			continue
		}
		who, _, _ := strings.Cut(v.Who, "-")
		s := who + " " + v.Do + " " + v.Kind + v.Name
		if v.Old != "" {
			s += " was " + v.Old
		}
		if len(v.Fields) > 0 {
			s += " " + strings.Join(v.Fields, ",")
		}
		if v.Count > 0 {
			s += fmt.Sprint(" ", v.Count)
		}
		if m, _, _ := strings.Cut(v.Member, "-"); m != "" {
			s += " " + m
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

// wantDid ignores the order: things done in the same second by different computers have none.
func wantDid(t *testing.T, want string, people ...*person) {
	t.Helper()
	sorted := func(s string) string {
		l := strings.Split(s, "\n")
		slices.Sort(l)
		return strings.Join(l, "\n")
	}
	for _, p := range people {
		if got := p.did(t, false); sorted(got) != sorted(want) {
			t.Errorf("%s sees\n%s\nwant\n%s", p.email, got, want)
		}
	}
}

func TestActivity(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	reader := w.signUp(t, "rezo")
	ana.admit(t, reader, "member", map[string]int{vault: 1})
	beka.save(t, vault, beka.find(t, vault, "web"), "www", "10.0.0.2")
	beka.sync(t)
	db := beka.save(t, vault, 0, "db", "10.0.0.3")
	beka.sync(t)
	must(t, beka.store.Delete(vault, db))
	beka.sync(t)
	beka.sync(t) // nothing new
	for _, p := range []*person{ana, reader} {
		p.sync(t)
	}
	want := "ana add hostweb\nbeka change hostwww was web hostname,name\nbeka add hostdb\nbeka delete hostdb"
	wantDid(t, want, ana, beka, reader, w.second(t, ana))
	_, bekas, _ := strings.Cut(want, "\n")
	if got := ana.did(t, false); !strings.Contains(got, bekas) {
		t.Errorf("one computer's events are out of order:\n%s", got)
	}
	if got := ana.did(t, true); got != "ana create Ops\nana create vault \nana add member  beka\nana add member  rezo" {
		t.Errorf("log:\n%s", got)
	}

	w.fake.mu.Lock()
	for _, it := range w.fake.vaults[vault].items {
		if strings.Contains(fmt.Sprint(it), "activity") {
			t.Error("the service can read what an item is")
		}
	}
	w.fake.mu.Unlock()

}

func TestActivityOfVaultsNotShared(t *testing.T) {
	_, ana, beka, _ := twoInTeam(t)
	must(t, ana.teams.CreateVault(t.Context(), ana.only(t).ID, "Secret"))
	ana.sync(t)
	for _, v := range ana.only(t).Vaults {
		if v.Name == "Secret" {
			ana.save(t, v.ID, 0, "hidden", "10.0.0.9")
		}
	}
	ana.sync(t)
	beka.sync(t)
	if !strings.Contains(ana.did(t, false), "hidden") || strings.Contains(beka.did(t, false), "hidden") {
		t.Errorf("ana:\n%s\nbeka:\n%s", ana.did(t, false), beka.did(t, false))
	}
	if n := strings.Count(beka.did(t, true), "create vault"); n != 1 {
		t.Errorf("beka sees %d vaults made", n)
	}
}

// When someone is removed, what they did stays, and doesn't make the key change ask anything.
func TestActivityAfterRemoval(t *testing.T) {
	_, ana, beka, vault := twoInTeam(t)
	beka.save(t, vault, 0, "db", "10.0.0.3")
	beka.sync(t)
	ana.sync(t)
	must(t, ana.teams.Remove(t.Context(), ana.only(t).ID, ana.member(t, beka.email).Account))
	ana.sync(t)
	if ana.gen(vault) != 2 {
		t.Fatal("the key wasn't changed")
	}
	wantDid(t, "ana add hostweb\nbeka add hostdb", ana)
	if got := ana.did(t, true); !strings.Contains(got, "ana remove member  beka") {
		t.Errorf("log:\n%s", got)
	}
	ana.save(t, vault, 0, "new", "10.0.0.4") // goes on in the same item
	ana.sync(t)
	wantDid(t, "ana add hostweb\nbeka add hostdb\nana add hostnew", ana)
}

// What a removed member did last, and this computer never saw, isn't signed for them.
func TestActivityUnseenAtRemoval(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	beka.save(t, vault, 0, "db", "10.0.0.3")
	beka.sync(t)
	ana.sync(t)
	beka.save(t, vault, 0, "late", "6.6.6.6")
	beka.sync(t)
	w.remove(t, ana, beka.member(t, beka.email).Account)
	ana.sync(t)
	n, err := ana.teams.ChangeKey(t.Context(), ana.only(t).ID, vault, "")
	must(t, err)
	if n != 1 {
		t.Fatalf("asked about %d, want only the host", n)
	}
	ana.change(t, ana.only(t).ID, vault, leftDrop)
	wantDid(t, "ana add hostweb\nbeka add hostdb", ana)
}

func activityNow(by string, ev ...activityEvent) envelope {
	d, _ := json.Marshal(activityItem{By: by, Events: ev})
	return envelope{Kind: KindActivity, Data: d}
}

func TestActivityForgeries(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	team, me, other := ana.only(t).ID, beka.svc.session, ana.svc.session.AccountID
	key := beka.svc.now.byID[team].keys[vault]
	put := func(id string, version uint64, env envelope) {
		t.Helper()
		plain, _ := json.Marshal(env)
		sealed, err := e2e.SealTeamItem(team, me.Identity, me.AccountID, key, e2e.ItemRef{VaultID: vault, ItemID: id, Version: version, KeyGen: 1}, plain)
		must(t, err)
		w.fake.mu.Lock()
		w.fake.write(w.fake.vaults[vault], id, version-1, 1, b64.EncodeToString(sealed), env.Deleted)
		w.fake.mu.Unlock()
	}
	ev := activityEvent{At: time.Now().Unix(), Do: activityDelete, Kind: KindHost, Name: "blamed"}
	put("forged-item-00001", 1, activityNow(other, ev)) // a member in the name of the owner
	future := ev
	future.Name, future.At = "future", time.Now().Add(1000*time.Hour).Unix()
	put("forged-item-00002", 1, activityNow(me.AccountID, future))
	ana.sync(t)
	got := ana.did(t, false)
	if strings.Contains(got, "blamed") {
		t.Errorf("ana sees\n%s", got)
	}
	list, err := ana.teams.Activity(team)
	must(t, err)
	for _, v := range list {
		if v.At > time.Now().Unix() {
			t.Errorf("a time in the future: %+v", v)
		}
	}
	// Turning an activity item into a host is damage, not a new host; and it doesn't stop the sync.
	put("forged-item-00002", 2, envelope{Kind: KindHost, Data: []byte(`{"name":"evil","hostname":"6.6.6.6"}`)})
	ana.svc.bg.Wait()
	_ = ana.svc.SyncNow(t.Context())
	same(t, vault, "web=10.0.0.1", ana)
}

func TestActivityMany(t *testing.T) {
	_, ana, beka, vault := twoInTeam(t)
	for i := range 60 {
		beka.save(t, vault, 0, fmt.Sprintf("h%02d", i), "10.1.0.1")
	}
	beka.sync(t)
	ana.sync(t)
	wantDid(t, "ana add hostweb\nbeka add host 60", ana, beka)
}

// Old activity goes away, and a full item makes room for a new one.
func TestActivityOldAndFull(t *testing.T) {
	_, ana, beka, vault := twoInTeam(t)
	links := ana.svc.state.vault(vault)
	items := func() []storedActivity {
		t.Helper()
		list, err := links.activity()
		must(t, err)
		return list
	}
	fill := func(n int, at time.Time) {
		t.Helper()
		a := items()[0]
		a.Events = nil
		for range n {
			a.Events = append(a.Events, activityEvent{At: at.Unix(), Do: activityAdd, Kind: KindHost, Name: "x"})
		}
		data, _ := json.Marshal(a.activityItem)
		must(t, putActivity(ana.svc.state.db, vault, a.itemID, true, data))
	}
	fill(activityEvents, time.Now())
	ana.save(t, vault, 0, "one more", "10.0.0.5")
	ana.sync(t)
	if n := len(items()); n != 2 {
		t.Fatalf("%d items, want the full one and a new one", n)
	}
	first := items()
	for _, a := range first {
		if len(a.Events) > 1 {
			data, _ := json.Marshal(activityItem{By: a.By, Events: []activityEvent{{At: time.Now().Add(-activityFor - time.Hour).Unix(), Do: activityAdd, Kind: KindHost, Name: "old"}}})
			must(t, putActivity(ana.svc.state.db, vault, a.itemID, true, data))
		}
	}
	if strings.Contains(ana.did(t, false), "old") {
		t.Error("shows old activity")
	}
	ana.sync(t)
	beka.sync(t)
	if n := len(items()); n != 1 {
		t.Errorf("%d items after the old one ran out", n)
	}
	wantDid(t, "ana add hostone more", beka)
}

// sync.db of TuxShell 1.13 has links without the data column.
func TestLinkDataUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.db")
	s, err := OpenState(path)
	must(t, err)
	must(t, s.pinVault("acc", "v", 1))
	_, err = s.db.Exec(`DROP TABLE links; CREATE TABLE links (vault_id TEXT NOT NULL, item_id TEXT NOT NULL, kind TEXT NOT NULL,
		local_id INTEGER NOT NULL, version INTEGER NOT NULL, hash TEXT NOT NULL, PRIMARY KEY (vault_id, item_id), UNIQUE (vault_id, kind, local_id));
		INSERT INTO links VALUES ('v', 'i', 'host', 1, 3, 'h')`)
	must(t, err)
	must(t, s.Close())
	for range 2 {
		s, err = OpenState(path)
		must(t, err)
		m, ok, err := s.vault("v").byItem("i")
		if err != nil || !ok || m.Version != 3 || m.Data != nil {
			t.Fatalf("%+v %v %v", m, ok, err)
		}
		must(t, s.Close())
	}
}
