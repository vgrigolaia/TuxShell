package cloudsync

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/settings"
)

func (c *computer) layouts() []settings.Layout {
	l, _ := settings.Synced(c.prefs)
	return l
}

func (c *computer) layout(t *testing.T, name string) settings.Layout {
	t.Helper()
	for _, l := range c.layouts() {
		if l.Name == name {
			return l
		}
	}
	t.Fatalf("no layout %q in %+v", name, c.layouts())
	return settings.Layout{}
}

// saveLayouts stores layouts the way the frontend does (a whole settings save).
func (c *computer) saveLayouts(t *testing.T, ls []settings.Layout) {
	t.Helper()
	s := c.prefs.Get().Settings
	s.Layouts = ls
	if _, err := c.prefs.Save(s); err != nil {
		t.Fatal(err)
	}
}

func (c *computer) tunnels(t *testing.T) []hosts.Tunnel {
	t.Helper()
	list, err := c.store.ListTunnels()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func tab(panes ...settings.LayoutPane) []settings.LayoutTab {
	return []settings.LayoutTab{{Orientation: "row", Sizes: []float64{}, Panes: panes}}
}

func TestTunnelsAndLayoutsFollowHosts(t *testing.T) {
	_, a, b := setup(t)
	// Different local ids on the two computers.
	for _, n := range []string{"x1", "x2", "x3"} {
		b.add(t, n, "10.9.9.9")
	}
	web := a.add(t, "web", "10.0.0.1")
	gone := a.add(t, "gone", "10.0.0.2")
	if _, err := a.store.SaveTunnel(hosts.Tunnel{Name: "pg", HostID: web.ID, Kind: "local", BindPort: 5432, TargetHost: "db", TargetPort: 5432}); err != nil {
		t.Fatal(err)
	}
	a.saveLayouts(t, []settings.Layout{{Name: "Prod", Startup: true, Tabs: tab(
		settings.LayoutPane{Kind: "host", HostID: web.ID, User: "admin"},
		settings.LayoutPane{Kind: "shell"},
		settings.LayoutPane{Kind: "rdp", HostID: gone.ID},
	)}})
	if err := a.store.Delete(gone.ID); err != nil { // the layout keeps a pane for a deleted host
		t.Fatal(err)
	}
	a.sync(t)
	b.sync(t)

	bweb := b.byName(t, "web")
	if bweb.ID == web.ID {
		t.Fatal("test needs different local ids")
	}
	if tl := b.tunnels(t); len(tl) != 1 || tl[0].HostID != bweb.ID || tl[0].TargetHost != "db" || tl[0].BindPort != 5432 {
		t.Fatalf("b tunnels %+v", tl)
	}
	l := b.layout(t, "Prod")
	if l.Startup {
		t.Fatal("open at startup synced")
	}
	p := l.Tabs[0].Panes
	if p[0].HostID != bweb.ID || p[0].User != "admin" || p[1].Kind != "shell" || p[2].HostID != 0 {
		t.Fatalf("b panes %+v", p)
	}

	a.sync(t) // takes b's own hosts (x1–x3)

	// Open at startup stays per computer and sends nothing.
	l.Startup = true
	b.saveLayouts(t, []settings.Layout{l})
	b.sync(t)
	a.sync(t)
	if a.engine.Applied != 0 || !a.layout(t, "Prod").Startup {
		t.Fatalf("startup change reached a (applied %d)", a.engine.Applied)
	}

	// A rename on b is a rename on a (same layout, not a copy); a keeps its startup mark.
	l = b.layout(t, "Prod")
	l.Name = "Production"
	b.saveLayouts(t, []settings.Layout{l})
	b.sync(t)
	a.sync(t)
	if ls := a.layouts(); len(ls) != 1 || ls[0].Name != "Production" || !ls[0].Startup {
		t.Fatalf("a layouts after rename %+v", ls)
	}

	// Edit and delete a tunnel on a; deleting the host on a clears it from b's layout.
	tl := a.tunnels(t)[0]
	tl.BindPort = 15432
	if _, err := a.store.SaveTunnel(tl); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	b.sync(t)
	if got := b.tunnels(t); len(got) != 1 || got[0].BindPort != 15432 {
		t.Fatalf("b tunnels after edit %+v", got)
	}
	if err := a.store.Delete(web.ID); err != nil { // also deletes its tunnel here
		t.Fatal(err)
	}
	a.sync(t)
	b.sync(t)
	if got := b.tunnels(t); len(got) != 0 {
		t.Fatalf("b tunnels after host delete %+v", got)
	}
	if p := b.layout(t, "Production").Tabs[0].Panes; p[0].HostID != 0 {
		t.Fatalf("b pane still points to the deleted host: %+v", p)
	}
}

// A host edited after the tunnel and layout that use it comes later in the change list; a new computer still links
// them, because hosts are applied first.
func TestHostChangedAfterItsTunnel(t *testing.T) {
	_, a, b := setup(t)
	web := a.add(t, "web", "10.0.0.1")
	if _, err := a.store.SaveTunnel(hosts.Tunnel{HostID: web.ID, Kind: "dynamic", BindPort: 1080}); err != nil {
		t.Fatal(err)
	}
	a.saveLayouts(t, []settings.Layout{{Name: "One", Tabs: tab(settings.LayoutPane{Kind: "host", HostID: web.ID})}})
	a.sync(t)
	web.Hostname = "10.0.0.2"
	if _, err := a.store.Save(web); err != nil {
		t.Fatal(err)
	}
	a.sync(t)

	b.sync(t)
	bweb := b.byName(t, "web")
	if tl := b.tunnels(t); len(tl) != 1 || tl[0].HostID != bweb.ID {
		t.Fatalf("b tunnels %+v", tl)
	}
	if p := b.layout(t, "One").Tabs[0].Panes; p[0].HostID != bweb.ID {
		t.Fatalf("b pane %+v", p)
	}
}

func TestLayoutNameClash(t *testing.T) {
	_, a, b := setup(t)
	a.saveLayouts(t, []settings.Layout{{Name: "Dev", Tabs: tab(settings.LayoutPane{Kind: "shell"})}})
	b.saveLayouts(t, []settings.Layout{{Name: "dev", Tabs: tab(settings.LayoutPane{Kind: "target", Target: "pi@10.0.0.5"})}})
	a.sync(t)
	b.sync(t)
	a.sync(t)
	for _, c := range []*computer{a, b} {
		if ls := c.layouts(); len(ls) != 2 {
			t.Fatalf("layouts %+v", ls)
		}
	}
	if b.layout(t, "Dev (2)").Tabs[0].Panes[0].Kind != "shell" {
		t.Fatal("a's layout not renamed on b")
	}
}

func TestGroupOrder(t *testing.T) {
	_, a, b := setup(t)
	set := func(c *computer, order ...string) {
		s := c.prefs.Get().Settings
		s.GroupOrder = order
		if _, err := c.prefs.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	order := func(c *computer) []string { _, o := settings.Synced(c.prefs); return o }

	// Both set an order before seeing each other's: they end up with the same one, linked to one item.
	set(a, "prod", "dev")
	set(b, "lab")
	a.sync(t)
	b.sync(t)
	a.sync(t)
	b.sync(t)
	if !slices.Equal(order(a), order(b)) {
		t.Fatalf("orders differ: %v / %v", order(a), order(b))
	}
	set(b, "dev", "prod", "lab")
	b.sync(t)
	a.sync(t)
	if got := order(a); !slices.Equal(got, []string{"dev", "prod", "lab"}) {
		t.Fatalf("a order %v", got)
	}
	for _, c := range []*computer{a, b} {
		if maps, _ := c.engine.links().all(KindGroupOrder); len(maps) != 1 {
			t.Fatalf("group order links %+v", maps)
		}
	}
	// Clearing it clears it on the other computer.
	set(a)
	a.sync(t)
	b.sync(t)
	if got := order(b); len(got) != 0 {
		t.Fatalf("b order after clearing %v", got)
	}
}

func TestTunnelWithoutHostIsLeftOut(t *testing.T) {
	_, a, b := setup(t)
	web := a.add(t, "web", "10.0.0.1")
	if _, err := a.store.SaveTunnel(hosts.Tunnel{HostID: web.ID, Kind: "dynamic", BindPort: 1080}); err != nil {
		t.Fatal(err)
	}
	a.sync(t)
	// A tunnel whose host item b doesn't know (b hasn't synced the host) is skipped, not an error.
	l := AppLocal{Store: b.store, Settings: b.prefs}
	data, _ := tunnelPayload(a.tunnels(t)[0], a.engine.refs())
	if _, err := l.Put(KindTunnel, 0, data, b.engine.refs()); err != ErrSkip {
		t.Fatalf("Put = %v, want ErrSkip", err)
	}
	b.sync(t)
	if len(b.tunnels(t)) != 1 {
		t.Fatal("tunnel missing after a normal sync")
	}
}

// Changes made together are all kept or none, and the file waits for the disk less often.
func TestStateTogether(t *testing.T) {
	s, err := OpenState(filepath.Join(t.TempDir(), "sync #1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var mode string
	if err := s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal mode %q, %v", mode, err)
	}
	broken := errors.New("broken")
	add := func(id string, after error) error {
		return s.together(func(tx execer) error {
			return errors.Join(putLink(tx, "v", mapping{ItemID: id, Kind: KindHost, LocalID: int64(len(id)), Version: 1}), after)
		})
	}
	if err := add("a", nil); err != nil {
		t.Fatal(err)
	}
	if err := add("bb", broken); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if list, err := s.vault("v").all(KindHost); err != nil || len(list) != 1 || list[0].ItemID != "a" {
		t.Errorf("links %+v, %v", list, err)
	}
}
