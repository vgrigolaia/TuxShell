package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

func TestShellExecuteInfoSize(t *testing.T) {
	if n := unsafe.Sizeof(shellExecuteInfo{}); n != 112 && unsafe.Sizeof(uintptr(0)) == 8 {
		t.Fatalf("size %d, Windows expects 112", n)
	}
}

func TestMarkDownloaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report, final.docx")
	if err := os.WriteFile(path, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	MarkDownloaded(path)
	mark, err := os.ReadFile(path + ":Zone.Identifier")
	if err != nil || !strings.Contains(string(mark), "ZoneId=3") {
		t.Fatalf("mark %q, %v", mark, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "text" {
		t.Fatalf("the file changed: %q, %v", b, err)
	}
}

func TestOpenMissing(t *testing.T) {
	if err := Open(filepath.Join(t.TempDir(), "gone.txt")); err == nil {
		t.Fatal("no error")
	}
}

// Opens a file whose type has a small command as its app. Only on the build server: it adds that type to the registry.
func TestOpenPassesWholePath(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "" {
		t.Skip("changes the registry")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker.txt")
	const ext, class = `Software\Classes\.tuxshelltest`, `Software\Classes\TuxShell.Test`
	set := func(key, value string) {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = k.Close() }()
		if err := k.SetStringValue("", value); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, k := range []string{ext, class + `\shell\open\command`, class + `\shell\open`, class + `\shell`, class} {
			_ = registry.DeleteKey(registry.CURRENT_USER, k)
		}
	})
	set(ext, "TuxShell.Test")
	set(class+`\shell\open\command`, `"`+SystemTool("cmd")+`" /d /c echo "%1"> "`+marker+`"`)

	path := filepath.Join(dir, "a,b, c.tuxshelltest")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Open(path); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if b, _ := os.ReadFile(marker); strings.Contains(string(b), path) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	b, _ := os.ReadFile(marker)
	t.Fatalf("the app got %q", b)
}
