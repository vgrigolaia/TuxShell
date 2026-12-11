// Package vstheme turns a VS Code colour theme file into a TuxShell app theme.
// Only "name", "type", "colors" (workbench and terminal colours) and "include"
// (another theme file in the same folder) are read; token colours and the rest
// are ignored. Nothing in the file is run.
package vstheme

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/settings"
)

// MaxSize is the largest theme file accepted.
const MaxSize = 2 << 20

// ErrNotTheme is returned for files without usable VS Code theme colours.
var ErrNotTheme = errors.New("this file isn't a VS Code colour theme (no \"colors\" with an editor background)")

// PickFunc shows a file chooser and returns the chosen path ("" if cancelled).
type PickFunc func() (string, error)

// Service is bound to the frontend.
type Service struct {
	pick PickFunc
}

// NewService asks for files with pick.
func NewService(pick PickFunc) *Service { return &Service{pick: pick} }

// Import asks for a theme file and returns the theme, or nil if the user cancelled.
// The caller saves it in settings.
func (s *Service) Import() (*settings.CustomTheme, error) {
	path, err := s.pick()
	if err != nil || path == "" {
		return nil, err
	}
	return ReadFile(path)
}

// ReadFile reads and converts a theme file.
func ReadFile(path string) (*settings.CustomTheme, error) {
	f, err := readChain(path, filepath.Dir(path), 0)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	name = strings.TrimSuffix(name, "-color-theme")
	t, err := build(f, name)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// maxIncludes limits how many files an "include" chain may read.
const maxIncludes = 4

// readChain reads path and the files it includes (VS Code's built-in themes
// build on each other this way); the including file's colours win. Included
// files must stay inside root.
func readChain(path, root string, depth int) (file, error) {
	data, err := readLimited(path)
	if err != nil {
		return file{}, err
	}
	f, err := parseFile(data)
	if err != nil {
		return file{}, err
	}
	if f.Include == "" || depth >= maxIncludes {
		return f, nil
	}
	inc := filepath.Clean(filepath.Join(filepath.Dir(path), f.Include))
	if rel, err := filepath.Rel(root, inc); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return f, nil
	}
	base, err := readChain(inc, root, depth+1)
	if err != nil {
		return f, nil // a missing include only loses defaults
	}
	for k, v := range f.Colors {
		if base.Colors == nil {
			base.Colors = map[string]any{}
		}
		base.Colors[k] = v
	}
	f.Colors = base.Colors
	if f.Type == "" {
		f.Type = base.Type
	}
	return f, nil
}

func readLimited(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotTheme
	}
	if info.Size() > MaxSize {
		return nil, fmt.Errorf("the file is larger than %d MB", MaxSize>>20)
	}
	return os.ReadFile(path)
}

type file struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Include string         `json:"include"`
	Colors  map[string]any `json:"colors"`
}

func parseFile(data []byte) (file, error) {
	var f file
	if err := json.Unmarshal(StripJSONC(data), &f); err != nil {
		return file{}, fmt.Errorf("couldn't read the theme: %w", err)
	}
	return f, nil
}

// Parse converts one theme file's JSON (comments and trailing commas allowed;
// "include" is not followed); fallbackName is used when the file has no "name".
func Parse(data []byte, fallbackName string) (settings.CustomTheme, error) {
	f, err := parseFile(data)
	if err != nil {
		return settings.CustomTheme{}, err
	}
	return build(f, fallbackName)
}

func build(f file, fallbackName string) (settings.CustomTheme, error) {
	c := map[string]string{}
	for k, v := range f.Colors {
		if s, ok := v.(string); ok {
			c[k] = s
		}
	}
	editor, ok := parseColor(c["editor.background"])
	if !ok || editor.a < 1 {
		return settings.CustomTheme{}, ErrNotTheme
	}

	kind := "dark"
	switch t := strings.ToLower(f.Type); {
	case strings.Contains(t, "light"):
		kind = "light"
	case t == "dark" || strings.HasPrefix(t, "hc") || t == "vs-dark":
	default:
		if editor.luminance() > 0.4 {
			kind = "light"
		}
	}
	defs := darkDefaults
	if kind == "light" {
		defs = lightDefaults
	}

	// first returns the first key that holds a colour, blended over bg.
	first := func(bg rgba, def string, keys ...string) rgba {
		for _, k := range keys {
			if v, ok := parseColor(c[k]); ok && v.a > 0 {
				return v.over(bg)
			}
		}
		v, _ := parseColor(def)
		return v
	}
	panel := editor
	fgDefault := "#cccccc"
	if kind == "light" {
		fgDefault = "#3b3b3b"
	}
	text := first(panel, fgDefault, "foreground", "editor.foreground", "sideBar.foreground")
	fg := first(panel, text.hex(), "editor.foreground", "foreground")
	groundMix := 0.25
	if kind == "light" {
		groundMix = 0.04
	}
	ground := first(panel, mix(panel, rgba{0, 0, 0, 1}, groundMix).hex(), "sideBar.background", "activityBar.background", "titleBar.activeBackground")
	raised := first(panel, mix(panel, fg, 0.05).hex(), "editorWidget.background", "dropdown.background", "sideBarSectionHeader.background")
	terminalBg := first(panel, panel.hex(), "terminal.background", "panel.background", "editor.background")
	line := first(panel, mix(panel, fg, 0.12).hex(), "panel.border", "sideBar.border", "editorGroup.border", "widget.border", "contrastBorder")
	if line == panel {
		line = mix(panel, fg, 0.12)
	}
	muted := first(panel, mix(text, panel, 0.3).hex(), "descriptionForeground", "tab.inactiveForeground")
	accent := first(panel, defs.accent, "button.background", "focusBorder", "activityBarBadge.background", "textLink.foreground")
	success := first(panel, defs.green, "terminal.ansiGreen", "gitDecoration.addedResourceForeground", "testing.iconPassed")
	warning := first(panel, defs.yellow, "editorWarning.foreground", "list.warningForeground", "terminal.ansiYellow")
	danger := first(panel, defs.red, "editorError.foreground", "terminal.ansiRed", "errorForeground")

	term := settings.Palette{
		Background: terminalBg.hex(),
		Foreground: first(terminalBg, fg.hex(), "terminal.foreground", "editor.foreground", "foreground").hex(),
		Cursor:     first(terminalBg, fg.hex(), "terminalCursor.foreground", "editorCursor.foreground").hex(),
		Selection:  first(terminalBg, defs.selection, "terminal.selectionBackground", "editor.selectionBackground").hex(),
		Colors:     make([]string, 16),
	}
	for i, n := range ansiNames {
		term.Colors[i] = first(terminalBg, defs.ansi[i], "terminal.ansi"+n).hex()
	}

	name := strings.Join(strings.Fields(f.Name), " ")
	if name == "" {
		name = strings.Join(strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(fallbackName)), " ")
	}
	if name == "" {
		name = "Imported theme"
	}
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	sum := sha256.Sum256([]byte(kind + "\x00" + strings.ToLower(name)))
	return settings.CustomTheme{
		ID:   "vscode-" + hex.EncodeToString(sum[:6]),
		Name: name,
		Kind: kind,
		Colors: settings.ThemeColors{
			Ground: ground.hex(), Panel: panel.hex(), Raised: raised.hex(), Field: terminalBg.hex(), Line: line.hex(),
			Fg: fg.hex(), Text: text.hex(), Muted: muted.hex(), Accent: accent.hex(),
			Success: success.hex(), Warning: warning.hex(), Danger: danger.hex(),
		},
		Terminal: term,
	}, nil
}

var ansiNames = []string{"Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White",
	"BrightBlack", "BrightRed", "BrightGreen", "BrightYellow", "BrightBlue", "BrightMagenta", "BrightCyan", "BrightWhite"}

type defaults struct {
	accent, green, yellow, red, selection string
	ansi                                  []string
}

// VS Code's own terminal colours, used for keys a theme leaves out.
var (
	darkDefaults = defaults{
		accent: "#0078d4", green: "#89d185", yellow: "#cca700", red: "#f14c4c", selection: "#264f78",
		ansi: []string{"#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5",
			"#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#e5e5e5"},
	}
	lightDefaults = defaults{
		accent: "#005fb8", green: "#388a34", yellow: "#bf8803", red: "#e51400", selection: "#add6ff",
		ansi: []string{"#000000", "#cd3131", "#107c10", "#949800", "#0451a5", "#bc05bc", "#0598bc", "#555555",
			"#666666", "#cd3131", "#14ce14", "#b5ba00", "#0451a5", "#bc05bc", "#0598bc", "#a5a5a5"},
	}
)

// --- colours ---

type rgba struct{ r, g, b, a float64 }

// parseColor reads #rgb, #rgba, #rrggbb or #rrggbbaa.
func parseColor(s string) (rgba, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return rgba{}, false
	}
	h := s[1:]
	if len(h) == 3 || len(h) == 4 {
		var b strings.Builder
		for _, ch := range h {
			b.WriteRune(ch)
			b.WriteRune(ch)
		}
		h = b.String()
	}
	if len(h) != 6 && len(h) != 8 {
		return rgba{}, false
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return rgba{}, false
	}
	if len(h) == 6 {
		n = n<<8 | 0xff
	}
	return rgba{float64(n >> 24 & 255), float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n&255) / 255}, true
}

// over blends c onto an opaque background.
func (c rgba) over(bg rgba) rgba {
	if c.a >= 1 {
		return c
	}
	return rgba{bg.r + (c.r-bg.r)*c.a, bg.g + (c.g-bg.g)*c.a, bg.b + (c.b-bg.b)*c.a, 1}
}

func (c rgba) hex() string {
	v := func(x float64) int { return int(math.Round(math.Min(255, math.Max(0, x)))) }
	return fmt.Sprintf("#%02x%02x%02x", v(c.r), v(c.g), v(c.b))
}

func (c rgba) luminance() float64 {
	ch := func(x float64) float64 {
		x /= 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.r) + 0.7152*ch(c.g) + 0.0722*ch(c.b)
}

func mix(a, b rgba, t float64) rgba {
	return rgba{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t, 1}
}

// StripJSONC removes // and /* */ comments, then trailing commas, outside strings.
func StripJSONC(in []byte) []byte {
	return scan(scan(in, true), false)
}

// scan copies in, dropping comments (comments=true) or trailing commas (false).
func scan(in []byte, comments bool) []byte {
	out := make([]byte, 0, len(in))
	inStr, esc := false, false
	for i := 0; i < len(in); i++ {
		ch := in[i]
		if inStr {
			out = append(out, ch)
			switch {
			case esc:
				esc = false
			case ch == '\\':
				esc = true
			case ch == '"':
				inStr = false
			}
			continue
		}
		switch {
		case ch == '"':
			inStr = true
			out = append(out, ch)
		case comments && ch == '/' && i+1 < len(in) && in[i+1] == '/':
			for i < len(in) && in[i] != '\n' {
				i++
			}
			if i < len(in) {
				out = append(out, '\n')
			}
		case comments && ch == '/' && i+1 < len(in) && in[i+1] == '*':
			i += 2
			for i+1 < len(in) && (in[i] != '*' || in[i+1] != '/') {
				i++
			}
			i++
			out = append(out, ' ')
		case !comments && ch == ',':
			j := i + 1
			for j < len(in) && strings.ContainsRune(" \t\r\n", rune(in[j])) {
				j++
			}
			if j < len(in) && (in[j] == '}' || in[j] == ']') {
				continue
			}
			out = append(out, ch)
		default:
			out = append(out, ch)
		}
	}
	return out
}
