package cloudsync

import (
	"fmt"
	"testing"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// newNames are the hosts marked as new on a member's computer.
func (p *person) newNames(t *testing.T, vault string) string {
	t.Helper()
	list, err := p.store.List(vault)
	must(t, err)
	out := ""
	for _, h := range list {
		if h.New {
			out += h.Name + " "
		}
	}
	return out
}

func (p *person) account() string {
	p.svc.mu.Lock()
	defer p.svc.mu.Unlock()
	return p.svc.session.AccountID
}

func TestNewHostsFromTeammates(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	beka.sync(t)
	if got := beka.newNames(t, vault); got != "web " {
		t.Fatalf("new for the one who joined: %q", got)
	}
	if got := ana.newNames(t, vault); got != "" {
		t.Fatalf("new for the one who shared it: %q", got)
	}
	must(t, beka.store.MarkSeen(vault))

	// A change of a known host isn't a new host; one more host is, with its group.
	list, err := ana.store.List(vault)
	must(t, err)
	ana.save(t, vault, list[0].ID, "web", "10.0.0.2")
	_, _, err = ana.store.SaveShared(vault, 0, hosts.SharedHost{Name: "db", Hostname: "10.0.0.3", Group: "Databases"})
	must(t, err)
	ana.sync(t)
	beka.sync(t)
	if got := beka.newNames(t, vault); got != "db " {
		t.Fatalf("new after a second share: %q", got)
	}
	list, err = beka.store.List(vault)
	must(t, err)
	for _, h := range list {
		if h.Name == "db" && (h.Group != "Databases" || h.ChangedBy == "") {
			t.Fatalf("group or author missing: %+v", h)
		}
	}

	// Who shared a host stays the same when somebody else changes it.
	list, err = beka.store.List(vault)
	must(t, err)
	for _, h := range list {
		if h.Name == "db" {
			beka.save(t, vault, h.ID, "db", "10.0.0.4")
		}
	}
	beka.sync(t)
	ana.sync(t)
	for _, p := range []*person{ana, beka} {
		list, err := p.store.List(vault)
		must(t, err)
		for _, h := range list {
			if h.AddedBy != ana.account() || h.Name == "db" && h.ChangedBy != beka.account() {
				t.Fatalf("%s sees %s shared by %q, changed by %q", p.email, h.Name, h.AddedBy, h.ChangedBy)
			}
		}
	}

	// On her other computer her own hosts aren't news. The one Beka changed is: that computer only sees their version.
	laptop := w.second(t, ana)
	laptop.sync(t)
	if got := laptop.newNames(t, vault); got != "db " {
		t.Fatalf("new on the other computer: %q", got)
	}
}

func TestProgress(t *testing.T) {
	_, a, b := setup(t)
	const n = 7
	for i := range n {
		if _, err := a.store.Save(hosts.Host{Name: fmt.Sprintf("h%d", i), Hostname: "10.0.0.1"}); err != nil {
			t.Fatal(err)
		}
	}
	var seen []Progress
	note := func(p Progress) { seen = append(seen, p) }
	check := func(upload bool) {
		t.Helper()
		last := Progress{}
		for _, p := range seen {
			if p.Upload != upload || p.VaultID != "" {
				t.Fatalf("unexpected %+v", p)
			}
			if p.Total > 0 && (p.Done > p.Total || p.Done < last.Done && last.Total > 0) {
				t.Fatalf("%+v after %+v", p, last)
			}
			last = p
		}
		if last.Total < n || last.Done != last.Total {
			t.Fatalf("ended at %+v", last)
		}
	}
	a.engine.Progress, b.engine.Progress = note, note
	if err := a.engine.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(true)
	if a.engine.Sent < n {
		t.Fatalf("sent %d", a.engine.Sent)
	}
	seen = nil
	if err := b.engine.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(false)
	seen = nil
	if err := b.engine.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 0 || b.engine.Sent != 0 || b.engine.Applied != 0 {
		t.Fatalf("nothing to do, but %+v", seen)
	}
}

func TestFocused(t *testing.T) {
	a := newTeamInstall(t)
	a.add(t, teamVault, "web")
	must(t, a.svc.Focused(t.Context())) // just synced
	a.svc.bg.Wait()
	a.want(t, teamVault, 0)
	a.svc.mu.Lock()
	a.svc.lastRun = time.Now().Add(-focusEvery)
	a.svc.mu.Unlock()
	must(t, a.svc.Focused(t.Context()))
	a.svc.bg.Wait()
	a.want(t, teamVault, 1)
	if st := a.svc.Status(); st.Sent != 1 {
		t.Fatalf("sent %d", st.Sent)
	}
}
