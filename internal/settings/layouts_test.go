package settings

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCleanLayouts(t *testing.T) {
	host := LayoutPane{Kind: "host", HostID: 3}
	in := []Layout{
		{Name: " Prod ", Startup: true, Tabs: []LayoutTab{
			{Name: "db", Orientation: "grid", Sizes: []float64{0.4, 0.6}, Panes: []LayoutPane{host, {Kind: "shell"}, {Kind: "target", Target: "root@10.0.0.1:2222"}}},
			{Orientation: "diagonal", Sizes: []float64{0.5, 1.5}, Panes: []LayoutPane{{Kind: "host", HostID: 4, User: "admin", Title: "web"}}},
			{Panes: []LayoutPane{{Kind: "evil"}, {Kind: "host"}, {Kind: "target", Target: "-oProxyCommand=x"}, {Kind: "host", HostID: 5, User: "-l"}}},
		}},
		{Name: "prod", Tabs: []LayoutTab{{Panes: []LayoutPane{host}}}},                                   // same name, any case
		{Name: "Lab", Startup: true, Tabs: []LayoutTab{{Panes: []LayoutPane{{Kind: "rdp", HostID: 9}}}}}, // second startup
		{Name: "", Tabs: []LayoutTab{{Panes: []LayoutPane{host}}}},
		{Name: "Empty", Tabs: []LayoutTab{{Panes: []LayoutPane{{Kind: "nope"}}}}},
		{Name: "bad\\nname", Tabs: []LayoutTab{{Panes: []LayoutPane{host}}}},
		{Name: "x\ny", Tabs: []LayoutTab{{Panes: []LayoutPane{host}}}},
	}
	got := cleanLayouts(in)
	ids := map[int64]bool{}
	for i := range got {
		if id := got[i].ID; id <= 0 || id > maxLayoutID || ids[id] {
			t.Fatalf("layout id %d", id)
		}
		ids[got[i].ID] = true
		got[i].ID = 0
	}
	want := []Layout{
		{Name: "Prod", Startup: true, Tabs: []LayoutTab{
			{Name: "db", Orientation: "grid", Sizes: []float64{0.4, 0.6}, Panes: []LayoutPane{host, {Kind: "shell"}, {Kind: "target", Target: "root@10.0.0.1:2222"}}},
			{Orientation: "row", Sizes: []float64{}, Panes: []LayoutPane{{Kind: "host", HostID: 4, User: "admin", Title: "web"}}},
			// HostID 0 = a deleted host; the pane stays (skipped when opening).
			{Orientation: "row", Sizes: []float64{}, Panes: []LayoutPane{{Kind: "host"}}},
		}},
		{Name: "Lab", Tabs: []LayoutTab{{Orientation: "row", Sizes: []float64{}, Panes: []LayoutPane{{Kind: "rdp", HostID: 9}}}}},
		{Name: "bad\\nname", Tabs: []LayoutTab{{Orientation: "row", Sizes: []float64{}, Panes: []LayoutPane{host}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cleanLayouts =\n%+v\nwant\n%+v", got, want)
	}

	// Ids are kept; a repeated or out-of-range one gets a new id.
	keep := cleanLayouts([]Layout{{ID: 42, Name: "A", Tabs: many0()}, {ID: 42, Name: "B", Tabs: many0()}, {ID: -1, Name: "C", Tabs: many0()}})
	if keep[0].ID != 42 || keep[1].ID == 42 || keep[2].ID <= 0 {
		t.Fatalf("ids %d %d %d", keep[0].ID, keep[1].ID, keep[2].ID)
	}

	// A tab keeps at most 8 panes, and a long name is dropped.
	many := Layout{Name: "Many", Tabs: []LayoutTab{{Panes: []LayoutPane{host, host, host, host, host, host, host, host, host}}}}
	if got := cleanLayouts([]Layout{many}); len(got[0].Tabs[0].Panes) != 8 {
		t.Fatalf("panes = %d", len(got[0].Tabs[0].Panes))
	}
	if got := cleanLayouts([]Layout{{Name: strings.Repeat("n", 201), Tabs: many.Tabs}}); len(got) != 0 {
		t.Fatalf("long name kept: %+v", got)
	}
}

func TestCleanLayoutTree(t *testing.T) {
	idx := func(i int) *int { return &i }
	pane := func(i int) *LayoutNode { return &LayoutNode{Pane: idx(i)} }
	shell := LayoutPane{Kind: "shell"}
	good := &LayoutNode{Dir: "row", Ratio: 0.6, A: pane(0), B: &LayoutNode{Dir: "column", Ratio: 0.3, A: pane(1), B: pane(2)}}
	cases := []struct {
		name  string
		tree  *LayoutNode
		panes []LayoutPane
		keep  bool
	}{
		{"valid", good, []LayoutPane{shell, shell, shell}, true},
		{"too few panes", good, []LayoutPane{shell, shell}, false},
		{"repeated pane", &LayoutNode{Dir: "row", Ratio: 0.5, A: pane(0), B: pane(0)}, []LayoutPane{shell, shell}, false},
		{"bad dir", &LayoutNode{Dir: "diagonal", Ratio: 0.5, A: pane(0), B: pane(1)}, []LayoutPane{shell, shell}, false},
		{"bad ratio", &LayoutNode{Dir: "row", Ratio: 1.5, A: pane(0), B: pane(1)}, []LayoutPane{shell, shell}, false},
		{"index out of range", &LayoutNode{Dir: "row", Ratio: 0.5, A: pane(0), B: pane(7)}, []LayoutPane{shell, shell}, false},
		// A dropped pane shifts indexes, so the tree can't be trusted any more.
		{"dropped pane", good, []LayoutPane{shell, {Kind: "host"}, shell, shell}, false},
	}
	for _, c := range cases {
		out := cleanLayouts([]Layout{{Name: "x", Tabs: []LayoutTab{{Tree: c.tree, Panes: c.panes}}}})
		if len(out) != 1 {
			t.Fatalf("%s: layout dropped", c.name)
		}
		if got := out[0].Tabs[0].Tree != nil; got != c.keep {
			t.Errorf("%s: tree kept = %v, want %v", c.name, got, c.keep)
		}
	}
}

func many0() []LayoutTab { return []LayoutTab{{Panes: []LayoutPane{{Kind: "shell"}}}} }

func TestUpdateSyncedAndStaleSave(t *testing.T) {
	s := NewService(filepath.Join(t.TempDir(), "settings.json"))
	changes := 0
	s.OnChange = func() { changes++ }
	cur := s.Get().Settings
	cur.Layouts = []Layout{{Name: "A", Tabs: many0()}}
	cur.Theme = "light"
	stored, err := s.Save(cur)
	if err != nil {
		t.Fatal(err)
	}
	if changes != 1 || stored.Layouts[0].ID == 0 {
		t.Fatalf("changes %d, layouts %+v", changes, stored.Layouts)
	}
	// A change to what stays on this computer isn't a synced change.
	stored.SidebarWidth = 300
	if stored, err = s.Save(stored); err != nil || changes != 1 {
		t.Fatalf("sidebar save: %v, changes %d", err, changes)
	}

	// Sync adds a layout and an order; the frontend still holds the old copy and saves a theme change. An edit to
	// the layouts in a stale copy still counts.
	stale := stored
	ls, order, err := UpdateSynced(s, func(ls []Layout, _ []string) ([]Layout, []string) {
		return append(ls, Layout{Name: "B", Tabs: many0()}), []string{"prod"}
	})
	if err != nil || len(ls) != 2 || ls[1].ID == 0 || !reflect.DeepEqual(order, []string{"prod"}) {
		t.Fatalf("UpdateSynced = %+v %v %v", ls, order, err)
	}
	stale.HostsSidebar = false
	got, err := s.Save(stale)
	if err == nil && got.SyncRev != stale.SyncRev+1 {
		t.Fatalf("SyncRev %d", got.SyncRev)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Layouts) != 2 || !reflect.DeepEqual(got.GroupOrder, []string{"prod"}) || got.HostsSidebar {
		t.Fatalf("stale save lost the synced part: %+v", got)
	}
	if changes != 1 {
		t.Fatalf("changes %d", changes)
	}
	// After the frontend reloaded (it has the new SyncRev), deleting B gives the old list again: a real edit.
	got.Layouts = got.Layouts[:1]
	if got, err = s.Save(got); err != nil || len(got.Layouts) != 1 || changes != 2 {
		t.Fatalf("edit after sync: %+v %v changes %d", got.Layouts, err, changes)
	}
	// Survives a restart.
	if again := NewService(s.path); len(again.Get().Settings.Layouts) != 1 || again.Get().Settings.Layouts[0].ID != got.Layouts[0].ID {
		t.Fatal("layout id not stored")
	}
}

func TestStaleSaveWithRealEdit(t *testing.T) {
	s := NewService(filepath.Join(t.TempDir(), "settings.json"))
	cur := s.Get().Settings
	cur.Layouts = []Layout{{Name: "A", Tabs: many0()}}
	stale, _ := s.Save(cur)
	if _, _, err := UpdateSynced(s, func(ls []Layout, o []string) ([]Layout, []string) {
		return append(ls, Layout{Name: "B", Tabs: many0()}), o
	}); err != nil {
		t.Fatal(err)
	}
	// The user added C in the copy made before the sync: their edit is saved (B comes back with the next sync).
	stale.Layouts = append(stale.Layouts, Layout{Name: "C", Tabs: many0()})
	got, err := s.Save(stale)
	if err != nil || len(got.Layouts) != 2 || got.Layouts[1].Name != "C" {
		t.Fatalf("got %+v %v", got.Layouts, err)
	}
}
