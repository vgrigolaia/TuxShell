package updates

import (
	"encoding/json"
	"os"
	"testing"
)

// The Windows program and its installer take their version from info.json, the app from package.json.
func TestWindowsVersion(t *testing.T) {
	read := func(path string, v any) {
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, v)
		}
		if err != nil {
			t.Fatal(path, err)
		}
	}
	var app struct{ Version string }
	read("../../frontend/package.json", &app)
	var win struct {
		Fixed struct {
			FileVersion string `json:"file_version"`
		}
		Info map[string]struct{ FileVersion, ProductVersion string }
	}
	read("../../build/windows/info.json", &win)
	// Without the FileVersion text, PowerShell and other .NET programs show none of the texts.
	info := win.Info["0000"]
	if app.Version == "" || win.Fixed.FileVersion != app.Version || info.FileVersion != app.Version || info.ProductVersion != app.Version {
		t.Errorf("build/windows/info.json has %q, %q and %q, the app is %q", win.Fixed.FileVersion, info.FileVersion, info.ProductVersion, app.Version)
	}
}
