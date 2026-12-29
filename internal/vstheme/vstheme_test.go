package vstheme

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `// A theme with comments and trailing commas.
{
	"name": "My  Theme",
	"type": "dark",
	/* block
	   comment */
	"colors": {
		"editor.background": "#202020",
		"editor.foreground": "#eeeeee",
		"sideBar.background": "#181818",
		"button.background": "#0e639c",
		"terminal.ansiRed": "#f00",
		"terminal.selectionBackground": "#ffffff80",
		"textLink.foreground": "http://not-a-colour//x",
	},
	"tokenColors": [],
}`

func TestParse(t *testing.T) {
	th, err := Parse([]byte(sample), "file-name")
	if err != nil {
		t.Fatal(err)
	}
	if th.Name != "My Theme" || th.Kind != "dark" || !strings.HasPrefix(th.ID, "vscode-") || len(th.ID) != 19 {
		t.Fatalf("name/kind/id = %q %q %q", th.Name, th.Kind, th.ID)
	}
	c := th.Colors
	if c.Panel != "#202020" || c.Ground != "#181818" || c.Fg != "#eeeeee" || c.Accent != "#0e639c" || c.Danger != "#ff0000" {
		t.Fatalf("colors = %+v", c)
	}
	// 50% white over #202020.
	if th.Terminal.Selection != "#909090" || th.Terminal.Background != "#202020" || len(th.Terminal.Colors) != 16 || th.Terminal.Colors[1] != "#ff0000" {
		t.Fatalf("terminal = %+v", th.Terminal)
	}
	// Same name and kind, same id: importing again replaces the theme.
	again, _ := Parse([]byte(sample), "")
	if again.ID != th.ID {
		t.Fatal("id not stable")
	}
}

func TestParseKindAndName(t *testing.T) {
	th, err := Parse([]byte(`{"colors":{"editor.background":"#fafafa"}}`), "solar-flare-color-theme")
	if err != nil {
		t.Fatal(err)
	}
	if th.Kind != "light" || th.Name != "solar flare color theme" {
		t.Fatalf("kind/name = %q %q", th.Kind, th.Name)
	}
	if th, _ := Parse([]byte(`{"type":"hcLight","colors":{"editor.background":"#000000"}}`), "x"); th.Kind != "light" {
		t.Fatal("hcLight should be light")
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{`{}`, `{"colors":{"editor.background":"red"}}`, `{"colors":{"editor.background":"#00000080"}}`} {
		if _, err := Parse([]byte(in), "x"); !errors.Is(err, ErrNotTheme) {
			t.Errorf("%s: err = %v", in, err)
		}
	}
	if _, err := Parse([]byte(`not json`), "x"); err == nil {
		t.Error("bad JSON accepted")
	}
}

func TestStripJSONC(t *testing.T) {
	in := `{"a": "x // y /* z */", // c
	"b": [1, 2, /* d */ ], /* e */ }`
	got := string(StripJSONC([]byte(in)))
	if !strings.Contains(got, `"x // y /* z */"`) || strings.Contains(got, "c\n") || strings.Contains(got, "2,") {
		t.Fatalf("got %q", got)
	}
}

func TestReadFileInclude(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	os.WriteFile(filepath.Join(dir, "base.json"), []byte(`{"type":"dark","colors":{"editor.background":"#101010","button.background":"#123456"}}`), 0o600)
	os.WriteFile(filepath.Join(dir, "top.json"), []byte(`{"name":"Top","include":"./base.json","colors":{"editor.foreground":"#dddddd"}}`), 0o600)
	os.WriteFile(filepath.Join(outside, "evil.json"), []byte(`{"colors":{"editor.background":"#ffffff"}}`), 0o600)
	os.WriteFile(filepath.Join(dir, "escape.json"), []byte(`{"include":"`+filepath.ToSlash(filepath.Join(outside, "evil.json"))+`","colors":{}}`), 0o600)
	os.WriteFile(filepath.Join(dir, "loop.json"), []byte(`{"include":"loop.json","colors":{"editor.background":"#222222"}}`), 0o600)

	th, err := ReadFile(filepath.Join(dir, "top.json"))
	if err != nil {
		t.Fatal(err)
	}
	if th.Kind != "dark" || th.Colors.Panel != "#101010" || th.Colors.Accent != "#123456" || th.Colors.Fg != "#dddddd" {
		t.Fatalf("include not merged: %+v", th)
	}
	if _, err := ReadFile(filepath.Join(dir, "escape.json")); !errors.Is(err, ErrNotTheme) {
		t.Fatalf("include outside the folder was read: %v", err)
	}
	if _, err := ReadFile(filepath.Join(dir, "loop.json")); err != nil {
		t.Fatalf("include loop: %v", err)
	}
	if _, err := ReadFile(dir); !errors.Is(err, ErrNotTheme) {
		t.Fatalf("folder: %v", err)
	}
}
