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
		Info map[string]struct{ ProductVersion string }
	}
	read("../../build/windows/info.json", &win)
	if app.Version == "" || win.Fixed.FileVersion != app.Version || win.Info["0000"].ProductVersion != app.Version {
		t.Errorf("build/windows/info.json has %q and %q, the app is %q", win.Fixed.FileVersion, win.Info["0000"].ProductVersion, app.Version)
	}
}
