package settings

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// What cloud sync shares between computers. These are functions, not methods, so none of it is bound to the frontend.

// Look is the synced part of the look: mode, themes, accent and the default terminal profile. Background images are
// files on one computer, so a profile syncs without its own.
type Look struct {
	Theme      string  `json:"theme"`
	DarkTheme  string  `json:"darkTheme"`
	LightTheme string  `json:"lightTheme"`
	Accent     string  `json:"accent"`
	Terminal   Profile `json:"terminal"`
}

// DefaultLook is the look out of the box.
func DefaultLook() Look { return lookOf(Defaults()) }

func lookOf(s Settings) Look {
	l := Look{Theme: s.Theme, DarkTheme: s.DarkTheme, LightTheme: s.LightTheme, Accent: s.Accent, Terminal: s.Terminal.Profile}
	l.Terminal.Background = ""
	return l
}

// SyncedPrefs are the synced preferences, without what stays on this computer.
type SyncedPrefs struct {
	Look         Look
	Profiles     []NamedProfile
	CustomThemes []CustomTheme
	Keybindings  map[string]string
}

func prefsOf(s Settings) SyncedPrefs {
	p := SyncedPrefs{Look: lookOf(s), Profiles: slices.Clone(s.Profiles), CustomThemes: slices.Clone(s.CustomThemes), Keybindings: maps.Clone(s.Keybindings)}
	for i := range p.Profiles {
		p.Profiles[i].Profile.Background = ""
	}
	return p
}

// syncedPart is everything in the settings that syncs.
type syncedPart struct {
	Layouts    []Layout
	GroupOrder []string
	// On is SyncPreferences: turning it on is a change to sync.
	On    bool
	Prefs SyncedPrefs
}

func partOf(s Settings) syncedPart {
	return syncedPart{Layouts: s.Layouts, GroupOrder: s.GroupOrder, On: s.SyncPreferences, Prefs: prefsOf(s)}
}

func sameJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// keep gives the synced value cur back to a stale copy that didn't change it since base.
func keep[T any](in *T, base, cur T) {
	if sameJSON(*in, base) {
		*in = cur
	}
}

// mergeStale brings what sync changed since base into in, a copy made from base. What the user changed in it stays.
func mergeStale(in *Settings, base syncedPart, cur Settings) {
	keep(&in.Layouts, base.Layouts, cur.Layouts)
	keep(&in.GroupOrder, base.GroupOrder, cur.GroupOrder)
	keep(&in.Theme, base.Prefs.Look.Theme, cur.Theme)
	keep(&in.DarkTheme, base.Prefs.Look.DarkTheme, cur.DarkTheme)
	keep(&in.LightTheme, base.Prefs.Look.LightTheme, cur.LightTheme)
	keep(&in.Accent, base.Prefs.Look.Accent, cur.Accent)
	keep(&in.Keybindings, base.Prefs.Keybindings, cur.Keybindings)

	background := in.Terminal.Background
	in.Terminal.Background = ""
	keep(&in.Terminal.Profile, base.Prefs.Look.Terminal, cur.Terminal.Profile)
	in.Terminal.Background = background

	backgrounds := map[string]string{}
	for i := range in.Profiles {
		backgrounds[in.Profiles[i].ID] = in.Profiles[i].Profile.Background
	}
	in.Profiles = mergeList(prefsOf(*in).Profiles, base.Prefs.Profiles, prefsOf(cur).Profiles, func(p NamedProfile) string { return p.ID })
	for i := range in.Profiles {
		in.Profiles[i].Profile.Background = backgrounds[in.Profiles[i].ID]
	}
	in.CustomThemes = mergeList(in.CustomThemes, base.Prefs.CustomThemes, cur.CustomThemes, func(t CustomTheme) string { return t.ID })
}

// mergeList merges in and cur, two lists made from base, entry by entry; where both changed one, in wins.
func mergeList[T any](in, base, cur []T, id func(T) string) []T {
	index := func(list []T) map[string]T {
		m := make(map[string]T, len(list))
		for _, x := range list {
			m[id(x)] = x
		}
		return m
	}
	inBase, inCur, inIn := index(base), index(cur), index(in)
	out := []T{}
	for _, x := range in {
		b, known := inBase[id(x)]
		if known && sameJSON(x, b) {
			c, ok := inCur[id(x)]
			if !ok {
				continue // sync deleted it
			}
			x = c
		}
		out = append(out, x)
	}
	for _, x := range cur {
		_, known := inBase[id(x)]
		if _, here := inIn[id(x)]; !here && !known {
			out = append(out, x) // sync added it
		}
	}
	return out
}

// maxBases is how many replaced versions are kept for stale saves; the frontend is behind by one sync at most.
const maxBases = 200

// update changes the settings for cloud sync and stores them.
func (s *Service) update(f func(next *Settings) error) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.current
	next.Layouts, next.GroupOrder = slices.Clone(next.Layouts), slices.Clone(next.GroupOrder)
	next.Profiles, next.CustomThemes = slices.Clone(next.Profiles), slices.Clone(next.CustomThemes)
	if err := f(&next); err != nil {
		return Settings{}, err
	}
	next.normalize()
	next.SyncRev++
	if err := save(s.path, next); err != nil {
		return Settings{}, err
	}
	if s.bases == nil {
		s.bases = map[int64]syncedPart{}
	}
	s.bases[s.current.SyncRev] = partOf(s.current)
	delete(s.bases, s.current.SyncRev-maxBases)
	s.current, s.fileExists = next, true
	return next, nil
}

// Synced returns the layouts and group order.
func Synced(s *Service) (layouts []Layout, groupOrder []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current.Layouts, s.current.GroupOrder
}

// SyncReady reports whether cloud sync may read and change the settings: false while a settings file that couldn't be
// read is replaced by the defaults (until the user saves).
func SyncReady(s *Service) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.loadFailed
}

// SyncsPrefs reports whether the user lets the preferences sync on this computer.
func SyncsPrefs(s *Service) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current.SyncPreferences
}

// Prefs returns the synced preferences.
func Prefs(s *Service) SyncedPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return prefsOf(s.current)
}

// UpdateSynced lets cloud sync change the layouts and group order and stores the result. It returns the layouts and
// group order as stored (cleaned: ids filled in, bad entries dropped).
func UpdateSynced(s *Service, f func(layouts []Layout, groupOrder []string) ([]Layout, []string)) ([]Layout, []string, error) {
	next, err := s.update(func(next *Settings) error {
		next.Layouts, next.GroupOrder = f(next.Layouts, next.GroupOrder)
		return nil
	})
	return next.Layouts, next.GroupOrder, err
}

// PutLook stores a synced look and returns it as stored. The background image stays this computer's own.
func PutLook(s *Service, l Look) (Look, error) {
	next, err := s.update(func(next *Settings) error {
		next.Theme, next.DarkTheme, next.LightTheme, next.Accent = l.Theme, l.DarkTheme, l.LightTheme, l.Accent
		l.Terminal.Background = next.Terminal.Background
		next.Terminal.Profile = l.Terminal
		return nil
	})
	return lookOf(next), err
}

// PutKeybindings stores synced shortcuts and returns them as stored.
func PutKeybindings(s *Service, keys map[string]string) (map[string]string, error) {
	next, err := s.update(func(next *Settings) error {
		next.Keybindings = keys
		return nil
	})
	return next.Keybindings, err
}

// ErrNotStored means a synced profile or theme isn't valid here, or there are too many already.
var ErrNotStored = errors.New("settings: can't store this entry")

// SyncID is the number cloud sync knows a profile or theme by on this computer.
func SyncID(id string) int64 {
	h := sha256.Sum256([]byte(id))
	return int64(binary.LittleEndian.Uint64(h[:8])&maxLayoutID) | 1
}

func randomHex() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// freeName adds " (2)", " (3)"… to name while it is taken.
func freeName(name string, taken func(string) bool) string {
	out := name
	for n := 2; taken(out); n++ {
		out = fmt.Sprintf("%s (%d)", name, n)
	}
	return out
}

// PutProfile stores a synced profile over the one with this SyncID, or as a new one when id is 0 (under another id
// and name when they are taken by a different profile). It returns the profile as stored.
func PutProfile(s *Service, id int64, p NamedProfile) (NamedProfile, error) {
	p.Profile.Background = ""
	next, err := s.update(func(next *Settings) error {
		if i := slices.IndexFunc(next.Profiles, func(x NamedProfile) bool { return SyncID(x.ID) == id }); i >= 0 {
			p.ID, p.Profile.Background = next.Profiles[i].ID, next.Profiles[i].Profile.Background
			next.Profiles[i] = p
			return nil
		}
		if !profileIDRe.MatchString(p.ID) || p.ID == DefaultProfileID || len(next.Profiles) >= MaxProfiles {
			return ErrNotStored
		}
		if slices.ContainsFunc(next.Profiles, func(x NamedProfile) bool { return x.ID == p.ID }) {
			p.ID = "p" + randomHex()
		}
		p.Name = freeName(p.Name, func(n string) bool {
			return slices.ContainsFunc(next.Profiles, func(x NamedProfile) bool { return strings.EqualFold(x.Name, n) })
		})
		next.Profiles = append(next.Profiles, p)
		return nil
	})
	if err != nil {
		return NamedProfile{}, err
	}
	for _, x := range prefsOf(next).Profiles {
		if x.ID == p.ID {
			return x, nil
		}
	}
	return NamedProfile{}, ErrNotStored
}

// PutTheme stores a synced imported theme, like PutProfile.
func PutTheme(s *Service, id int64, t CustomTheme) (CustomTheme, error) {
	if len(cleanCustomThemes([]CustomTheme{t})) == 0 {
		return CustomTheme{}, ErrNotStored
	}
	next, err := s.update(func(next *Settings) error {
		if i := slices.IndexFunc(next.CustomThemes, func(x CustomTheme) bool { return SyncID(x.ID) == id }); i >= 0 {
			t.ID = next.CustomThemes[i].ID
			next.CustomThemes[i] = t
			return nil
		}
		if len(next.CustomThemes) >= MaxCustomThemes {
			return ErrNotStored
		}
		if slices.ContainsFunc(next.CustomThemes, func(x CustomTheme) bool { return x.ID == t.ID }) {
			t.ID = "vscode-" + randomHex()
		}
		next.CustomThemes = append(next.CustomThemes, t)
		return nil
	})
	if err != nil {
		return CustomTheme{}, err
	}
	for _, x := range next.CustomThemes {
		if x.ID == t.ID {
			return x, nil
		}
	}
	return CustomTheme{}, ErrNotStored
}

// RemoveProfile deletes the profile with this SyncID; hosts that used it fall back to the default profile.
func RemoveProfile(s *Service, id int64) error {
	_, err := s.update(func(next *Settings) error {
		next.Profiles = slices.DeleteFunc(next.Profiles, func(x NamedProfile) bool { return SyncID(x.ID) == id })
		return nil
	})
	return err
}

// RemoveTheme deletes the imported theme with this SyncID.
func RemoveTheme(s *Service, id int64) error {
	_, err := s.update(func(next *Settings) error {
		next.CustomThemes = slices.DeleteFunc(next.CustomThemes, func(x CustomTheme) bool { return SyncID(x.ID) == id })
		return nil
	})
	return err
}
