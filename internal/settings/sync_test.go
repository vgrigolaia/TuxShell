package settings

import (
	"path/filepath"
	"testing"
)

func named(id, name string, size int) NamedProfile {
	p := DefaultProfile()
	p.FontSize = size
	return NamedProfile{ID: id, Name: name, Profile: p}
}

func TestStaleSaveKeepsSyncedPrefs(t *testing.T) {
	s := NewService(filepath.Join(t.TempDir(), "settings.json"))
	cur := s.Get().Settings
	cur.Terminal.Background = "0123456789abcdef.png"
	mine := named("p1", "Mine", 14)
	mine.Profile.Background = "fedcba9876543210.png"
	cur.Profiles = []NamedProfile{mine, named("p2", "Gone", 15)}
	stale, err := s.Save(cur)
	if err != nil {
		t.Fatal(err)
	}

	// One sync makes several changes, each its own SyncRev.
	l := DefaultLook()
	l.Theme, l.Accent, l.Terminal.FontSize = "light", "#112233", 20
	if _, err := PutLook(s, l); err != nil {
		t.Fatal(err)
	}
	if _, err := PutProfile(s, SyncID("p1"), named("p1", "Mine", 18)); err != nil {
		t.Fatal(err)
	}
	if err := RemoveProfile(s, SyncID("p2")); err != nil {
		t.Fatal(err)
	}
	if _, err := PutProfile(s, 0, named("p3", "New", 19)); err != nil {
		t.Fatal(err)
	}
	if _, err := PutKeybindings(s, map[string]string{"files": "Ctrl+E"}); err != nil {
		t.Fatal(err)
	}

	// The window's older copy is saved with an accent of its own and one more profile.
	stale.Accent = "#445566"
	stale.Profiles = append(stale.Profiles, named("p4", "Added", 16))
	got, err := s.Save(stale)
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "light" || got.Accent != "#445566" || got.Terminal.FontSize != 20 || got.Keybindings["files"] != "Ctrl+E" {
		t.Fatalf("merged look %q %q %d %v", got.Theme, got.Accent, got.Terminal.FontSize, got.Keybindings)
	}
	if got.Terminal.Background != "0123456789abcdef.png" {
		t.Fatalf("background %q", got.Terminal.Background)
	}
	sizes := map[string]int{}
	for _, p := range got.Profiles {
		sizes[p.ID] = p.Profile.FontSize
		if p.ID == "p1" && p.Profile.Background != "fedcba9876543210.png" {
			t.Fatalf("profile lost its background: %q", p.Profile.Background)
		}
	}
	if len(sizes) != 3 || sizes["p1"] != 18 || sizes["p3"] != 19 || sizes["p4"] != 16 {
		t.Fatalf("profiles %v", sizes)
	}
}

func TestPutProfile(t *testing.T) {
	s := NewService(filepath.Join(t.TempDir(), "settings.json"))
	if _, err := PutProfile(s, 0, named("p1", "Work", 14)); err != nil {
		t.Fatal(err)
	}
	// Another profile with a taken id and name is kept beside it.
	p, err := PutProfile(s, 0, named("p1", "Work", 15))
	if err != nil || p.ID == "p1" || p.Name != "Work (2)" || len(Prefs(s).Profiles) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, id := range []string{"", "default", "BAD id"} {
		if _, err := PutProfile(s, 0, named(id, "x", 14)); err != ErrNotStored {
			t.Fatalf("id %q: %v", id, err)
		}
	}
	bad := named("p9", "Odd", 5000)
	bad.Profile.Command = "a\nb"
	if p, err := PutProfile(s, 0, bad); err != nil || p.Profile.FontSize != MaxFontSize || p.Profile.Command != "" {
		t.Fatalf("not cleaned: %+v %v", p, err)
	}
}

func TestResetAfterSync(t *testing.T) {
	s := NewService(filepath.Join(t.TempDir(), "settings.json"))
	l := DefaultLook()
	l.Accent = "#112233"
	if _, err := PutLook(s, l); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Reset(); err != nil || got.Accent != "" {
		t.Fatalf("accent after reset %q %v", got.Accent, err)
	}
}
