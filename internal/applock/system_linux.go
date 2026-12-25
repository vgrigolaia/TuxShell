package applock

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// Unlocking with the computer's own login on Linux: polkit asks for this user's password (or a fingerprint, where
// the system's login takes one) through the desktop's authentication dialog. The action ships with the .deb and .rpm
// (build/linux/polkit) and asks every time (auth_self, never kept). Not in the Flatpak or AppImage, which can't
// install a polkit action.

const (
	polkitAction = "io.github.vgrigolaia.TuxShell.unlock"
	polkitPolicy = "/usr/share/polkit-1/actions/" + polkitAction + ".policy" // build/linux/polkit
	pkcheck      = "/usr/bin/pkcheck"                                        // a fixed path: never one found through PATH
)

func systemUnlockKind() string {
	if platform.Flatpak {
		return ""
	}
	if _, err := os.Stat(polkitPolicy); err != nil {
		return ""
	}
	if _, err := os.Stat(pkcheck); err != nil {
		return ""
	}
	return SystemLogin
}

// processSubject is "pid,start-time" for polkit, so the check can't be about another process that reused the pid.
func processSubject() string {
	pid := strconv.Itoa(os.Getpid())
	raw, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return pid
	}
	// The command name in parentheses may hold spaces; the fields after the last ")" start at field 3.
	s := string(raw)
	fields := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(fields) < 20 {
		return pid
	}
	return pid + "," + fields[19] // field 22: start time
}

func systemAuth(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, pkcheck, "--action-id", polkitAction, "--process", processSubject(), "--allow-user-interaction")
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &exit) && exit.ExitCode() == 3:
		return errSystemCancelled
	case errors.As(err, &exit) && exit.ExitCode() == 2:
		return errors.New("no authentication dialog is available on this desktop; use the app lock password")
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return errors.New("the computer's login wasn't confirmed")
	default:
		return errors.New("couldn't ask for the computer's login; use the app lock password")
	}
}
