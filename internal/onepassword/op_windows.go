package onepassword

import (
	"os"
	"path/filepath"
)

// candidates are checked when op isn't on PATH: a program started before op was installed has the old PATH. They are
// where winget and 1Password's instructions for installing it by hand put it.
var candidates = func() []string {
	return []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Links", "op.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "WinGet", "Links", "op.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "1Password CLI", "op.exe"),
	}
}
