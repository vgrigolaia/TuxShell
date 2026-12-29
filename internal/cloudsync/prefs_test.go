package cloudsync

import (
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/settings"
)

func (c *computer) edit(t *testing.T, f func(*settings.Settings)) {
	t.Helper()
	s := c.prefs.Get().Settings
	s.Profiles = append([]settings.NamedProfile(nil), s.Profiles...)
	f(&s)
	if _, err := c.prefs.Save(s); err != nil {
		t.Fatal(err)
	}
}

func (c *computer) now() settings.Settings { return c.prefs.Get().Settings }

func work(size int) settings.NamedProfile {
	p := settings.DefaultProfile()
	p.FontSize = size
	return settings.NamedProfile{ID: "pwork", Name: "Work", Profile: p}
}

func theme(id string) settings.CustomTheme {
	c := "#101112"
	return settings.CustomTheme{ID: id, Name: "Night", Kind: "dark", Terminal: settings.DefaultPalette(),
		Colors: settings.ThemeColors{Ground: c, Panel: c, Raised: c, Field: c, Line: c, Fg: c, Text: c, Muted: c, Accent: c, Success: c, Warning: c, Danger: c}}
}

func TestPrefsSync(t *testing.T) {
	_, a, b := setup(t)
	// b, untouched, syncs first: its defaults must not become everyone's.
	b.sync(t)
	a.edit(t, func(s *settings.Settings) {
		s.Theme, s.DarkTheme, s.Accent = "system", "vscode-0123456789ab", "#aabbcc"
		s.CustomThemes = []settings.CustomTheme{theme("vscode-0123456789ab")}
		s.Terminal.FontFamily, s.Terminal.Background = "Fira Code", "0123456789abcdef.png"
		s.Profiles = []settings.NamedProfile{work(16)}
		s.Keybindings = map[string]string{"files": "Ctrl+E"}
		s.SidebarWidth, s.SavePasswords = 400, false
		s.Terminal.ServerCopy = false
	})
	a.sync(t)
	b.sync(t)
	got := b.now()
	if got.Theme != "system" || got.DarkTheme != "vscode-0123456789ab" || got.Accent != "#aabbcc" || len(got.CustomThemes) != 1 ||
		got.Terminal.FontFamily != "Fira Code" || len(got.Profiles) != 1 || got.Profiles[0].Profile.FontSize != 16 || got.Keybindings["files"] != "Ctrl+E" {
		t.Fatalf("b got %+v", got)
	}
	if got.Terminal.Background != "" || got.SidebarWidth != 0 || !got.SavePasswords || !got.Terminal.ServerCopy {
		t.Fatal("something that belongs to one computer synced")
	}
	// Nothing more to send once both agree.
	b.sync(t)
	a.sync(t)
	if a.engine.Sent != 0 || b.engine.Sent != 0 {
		t.Fatalf("still sending: %d, %d", a.engine.Sent, b.engine.Sent)
	}

	// Back to the defaults, and a deleted profile and theme, on the other computer too; a's image stays.
	b.edit(t, func(s *settings.Settings) {
		d := settings.Defaults()
		s.Theme, s.DarkTheme, s.Accent, s.Terminal, s.Profiles, s.CustomThemes, s.Keybindings = d.Theme, d.DarkTheme, d.Accent, d.Terminal, nil, nil, nil
	})
	b.sync(t)
	a.sync(t)
	got = a.now()
	if got.Theme != "dark" || got.Accent != "" || got.Terminal.FontFamily != "" || len(got.Profiles)+len(got.CustomThemes)+len(got.Keybindings) != 0 {
		t.Fatalf("a got %+v", got)
	}
	if got.Terminal.Background != "0123456789abcdef.png" {
		t.Fatal("a lost its background image")
	}
}

func TestPrefsBothChangedBeforeFirstSync(t *testing.T) {
	_, a, b := setup(t)
	a.edit(t, func(s *settings.Settings) { s.Accent, s.Profiles = "#111111", []settings.NamedProfile{work(16)} })
	other := work(20)
	other.ID, other.Name = "pother", "Other"
	b.edit(t, func(s *settings.Settings) {
		s.Accent, s.Profiles = "#222222", []settings.NamedProfile{work(18), other} // the same profile id, changed (a copied settings file)
	})
	for range 3 {
		a.sync(t)
		b.sync(t)
	}
	if a.now().Accent != b.now().Accent {
		t.Fatalf("accents differ: %s, %s", a.now().Accent, b.now().Accent)
	}
	// No profile is lost, and hosts on each computer keep the profile they name.
	if len(a.now().Profiles) != 3 || len(b.now().Profiles) != 3 {
		t.Fatalf("profiles %d, %d", len(a.now().Profiles), len(b.now().Profiles))
	}
	if a.now().ProfileFor("pwork").FontSize != 16 || b.now().ProfileFor("pwork").FontSize != 18 {
		t.Fatal("a host's profile changed")
	}
	if a.engine.Sent != 0 || b.engine.Sent != 0 {
		t.Fatalf("still sending: %d, %d", a.engine.Sent, b.engine.Sent)
	}
}

func TestPrefsOff(t *testing.T) {
	_, a, b := setup(t)
	b.edit(t, func(s *settings.Settings) { s.SyncPreferences, s.Accent = false, "#222222" })
	a.edit(t, func(s *settings.Settings) { s.Accent, s.Profiles = "#111111", []settings.NamedProfile{work(16)} })
	a.sync(t)
	b.sync(t)
	b.sync(t)
	a.sync(t)
	if b.now().Accent != "#222222" || len(b.now().Profiles) != 0 || a.now().Accent != "#111111" || !a.now().SyncPreferences {
		t.Fatalf("a %q, b %q", a.now().Accent, b.now().Accent)
	}
	// Turned on: what waited comes in.
	b.edit(t, func(s *settings.Settings) { s.SyncPreferences = true })
	b.sync(t)
	if b.now().Accent != "#111111" || len(b.now().Profiles) != 1 {
		t.Fatalf("after turning on: %q, %d profiles", b.now().Accent, len(b.now().Profiles))
	}
}

func TestShortcutsPerSystem(t *testing.T) {
	_, a, mac := setup(t)
	a.engine.Local = AppLocal{Store: a.store, Settings: a.prefs, OS: "linux"}
	mac.engine.Local = AppLocal{Store: mac.store, Settings: mac.prefs, OS: "darwin"}
	a.edit(t, func(s *settings.Settings) { s.Keybindings, s.Accent = map[string]string{"files": "Ctrl+E"}, "#111111" })
	mac.sync(t)
	mac.edit(t, func(s *settings.Settings) { s.Keybindings = map[string]string{"files": "Cmd+E"} })
	for range 2 {
		a.sync(t)
		mac.sync(t)
	}
	if a.now().Keybindings["files"] != "Ctrl+E" || mac.now().Keybindings["files"] != "Cmd+E" || mac.now().Accent != "#111111" {
		t.Fatalf("%v, %v, %q", a.now().Keybindings, mac.now().Keybindings, mac.now().Accent)
	}
}
