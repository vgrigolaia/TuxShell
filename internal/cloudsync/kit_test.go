package cloudsync

import (
	"path/filepath"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// An Emergency Kit is read back with its key, in the current "TS2" form and in the older "TS1" form.
func TestReadKitBothForms(t *testing.T) {
	sk, err := e2e.NewSecretKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "kit.html")
	if err := writeKit(path, testEmail, "https://sync.example", sk.String()); err != nil {
		t.Fatal(err)
	}
	got, info, err := readKit(path)
	if err != nil || got != sk || info.Email != testEmail {
		t.Fatalf("TS2 kit: %v %+v %v", got == sk, info, err)
	}

	// A kit from the first test builds: the same page with a TS1 key (this one is bytes 3, 10, 17, … in both forms).
	var fixed e2e.SecretKey
	for i := range fixed {
		fixed[i] = byte(i*7 + 3)
	}
	const ts1 = "TS1-AMFB-CGA7-EYWT-IO2C-JFIF-OXTF-NRZX-VAMI-R6LJ-3JFL-WK44-BR6O-2XOG-2LI"
	if fixed.String() != "TS2-AMFB-CGA7-EYWT-IO2C-JFIF-OXTF-NRZX-VAMI-R6LJ-3JFL-WK44-BR6O-2XOH-I2Q" {
		t.Fatalf("TS2 text changed: %s", fixed.String())
	}
	if err := writeKit(path, testEmail, "https://sync.example", ts1); err != nil {
		t.Fatal(err)
	}
	if got, _, err := readKit(path); err != nil || got != fixed {
		t.Fatalf("TS1 kit: %v %v", got == fixed, err)
	}
}
