package platform

import "testing"

func TestRuns(t *testing.T) {
	for name, want := range map[string]bool{
		"deploy.bat": true, "app.JS": true, "x.exe": true, "x.exe. ": true, "run.ps1": true, "a.lnk": true, "share.library-ms": true, "disk.ISO": true,
		"nginx.conf": false, "notes.txt": false, "photo.png": false, "Makefile": false,
	} {
		if got := Runs(name); got != want {
			t.Errorf("Runs(%q) = %v", name, got)
		}
	}
}
