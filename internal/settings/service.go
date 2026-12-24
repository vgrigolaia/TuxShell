package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os/exec"
	"slices"
	"strings"
	"sync"

	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// Bundled fonts are always available, so they're not in the system list.
var bundled = []string{"JetBrains Mono", "JetBrains Mono Variable", "Geist", "Geist Variable", "Space Grotesk", "Space Grotesk Variable"}

// Service exposes the settings to the frontend and to other Go services.
type Service struct {
	path       string
	etcShells  string
	mu         sync.Mutex
	current    Settings
	fileExists bool
	// loadFailed: settings.json exists but couldn't be read, so the defaults are in use. Cloud sync leaves layouts
	// and the group order alone until the user saves (it would push "no layouts" everywhere, or overwrite the file).
	loadFailed bool

	// OnChange, when set, runs after the frontend saved a change to what syncs (layouts, group order).
	OnChange func()
	// replaced is what sync last replaced. A save from a copy older than that sync (older SyncRev) that still
	// carries exactly the replaced value keeps the synced one; a real edit in it still counts.
	replaced *syncedPart
}

// syncedPart is the part of the settings that cloud sync shares between computers.
type syncedPart struct {
	Layouts    []Layout
	GroupOrder []string
}

func partOf(s Settings) syncedPart { return syncedPart{Layouts: s.Layouts, GroupOrder: s.GroupOrder} }

func sameJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// NewService loads settings from path. A broken file is logged and the
// defaults are used until the user saves again.
func NewService(path string) *Service {
	s, exists, err := load(path)
	if err != nil {
		log.Printf("settings: %v (using defaults)", err)
	}
	svc := &Service{path: path, etcShells: "/etc/shells", current: s, fileExists: exists, loadFailed: err != nil}
	// A shell that was removed from /etc/shells falls back to $SHELL.
	if svc.current.Terminal.Shell != "" && !svc.shellAllowed(svc.current.Terminal.Shell) {
		svc.current.Terminal.Shell = ""
	}
	return svc
}

// Loaded is the stored settings plus whether a settings file exists yet
// (the frontend migrates its older saved choices when it doesn't).
type Loaded struct {
	Settings Settings `json:"settings"`
	Saved    bool     `json:"saved"`
}

// Get returns the current settings.
func (s *Service) Get() Loaded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Loaded{Settings: s.current, Saved: s.fileExists}
}

// Save validates and stores settings, returning them as stored
// (out-of-range numbers are clamped).
func (s *Service) Save(in Settings) (Settings, error) {
	in.normalize()
	in.Terminal.Shell = strings.TrimSpace(in.Terminal.Shell)
	if in.Terminal.Shell != "" && !s.shellAllowed(in.Terminal.Shell) {
		return Settings{}, &ValidationError{Field: "shell", Message: "not a login shell listed in /etc/shells"}
	}
	s.mu.Lock()
	if r := s.replaced; r != nil && in.SyncRev != s.current.SyncRev {
		if sameJSON(in.Layouts, r.Layouts) {
			in.Layouts = s.current.Layouts
		}
		if sameJSON(in.GroupOrder, r.GroupOrder) {
			in.GroupOrder = s.current.GroupOrder
		}
	}
	in.SyncRev = s.current.SyncRev
	changed := !sameJSON(partOf(in), partOf(s.current))
	if err := save(s.path, in); err != nil {
		s.mu.Unlock()
		return Settings{}, err
	}
	s.current, s.fileExists, s.loadFailed = in, true, false
	onChange := s.OnChange
	s.mu.Unlock()
	if changed && onChange != nil {
		onChange()
	}
	return in, nil
}

// Synced returns the layouts and group order (for cloud sync). A function, not a method, so it isn't bound to the
// frontend.
func Synced(s *Service) (layouts []Layout, groupOrder []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current.Layouts, s.current.GroupOrder
}

// SyncReady reports whether cloud sync may read and change the layouts and group order: false while a settings file
// that couldn't be read is replaced by the defaults (until the user saves).
func SyncReady(s *Service) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.loadFailed
}

// UpdateSynced lets cloud sync change the layouts and group order and stores the result. It returns the layouts and
// group order as stored (cleaned: ids filled in, bad entries dropped).
func UpdateSynced(s *Service, f func(layouts []Layout, groupOrder []string) ([]Layout, []string)) ([]Layout, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.current
	next.Layouts, next.GroupOrder = f(append([]Layout(nil), s.current.Layouts...), append([]string(nil), s.current.GroupOrder...))
	next.Layouts, next.GroupOrder = cleanLayouts(next.Layouts), cleanGroupOrder(next.GroupOrder)
	next.SyncRev++
	if err := save(s.path, next); err != nil {
		return nil, nil, err
	}
	old := partOf(s.current)
	s.replaced = &old
	s.current, s.fileExists = next, true
	return next.Layouts, next.GroupOrder, nil
}

// Reset restores the defaults.
func (s *Service) Reset() (Settings, error) {
	return s.Save(Defaults())
}

// Shell returns the configured local shell, or "" for $SHELL.
func (s *Service) Shell() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current.Terminal.Shell
}

// File is the settings file, with ~ for the home folder, for Preferences.
func (s *Service) File() string { return platform.Tilde(s.path) }

// Shells lists the login shells from /etc/shells.
func (s *Service) Shells() []string {
	list, err := shells(s.etcShells)
	if err != nil {
		return []string{}
	}
	return list
}

func (s *Service) shellAllowed(sh string) bool {
	return slices.Contains(s.Shells(), sh)
}

// Fonts lists installed monospace font families (via fontconfig), sorted,
// without the bundled ones.
func (s *Service) Fonts(ctx context.Context) []string {
	out, err := exec.CommandContext(ctx, "fc-list", "--format", "%{family[0]}\n", ":spacing=mono").Output()
	if err != nil {
		return []string{}
	}
	return parseFonts(string(out))
}

func parseFonts(out string) []string {
	seen := map[string]bool{}
	list := []string{}
	for _, line := range strings.Split(out, "\n") {
		// fontconfig escapes "-", ",", ":" etc. with a backslash.
		name := strings.TrimSpace(strings.ReplaceAll(line, `\`, ""))
		if name == "" || seen[name] || slices.Contains(bundled, name) || !fontFamilyRe.MatchString(name) {
			continue
		}
		seen[name] = true
		list = append(list, name)
	}
	slices.SortFunc(list, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return list
}
