package updates

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/platform"
)

// System describes this computer for a bug report. It holds no host names,
// user names, paths or settings.
type System struct {
	// OS is the distribution ("Fedora Linux 43 (Workstation Edition)") or "macOS".
	OS string `json:"os"`
	// Arch is the CPU architecture (amd64, arm64).
	Arch string `json:"arch"`
	// Install says how TuxShell was installed (Flatpak, AppImage, apt repository…).
	Install string `json:"install"`
	// SSH is the first line of `ssh -V`, e.g. "OpenSSH_10.0p2, OpenSSL 3.5.1".
	SSH string `json:"ssh"`
}

// System returns facts about this computer for "Report a problem" and
// "Copy diagnostics".
func (s *Service) System(ctx context.Context) System {
	return System{OS: osName(), Arch: runtime.GOARCH, Install: s.install(), SSH: sshVersion(ctx)}
}

func (s *Service) install() string {
	switch {
	case store != "":
		return "Flathub"
	case platform.Flatpak:
		return "Flatpak bundle"
	case os.Getenv("APPIMAGE") != "":
		return "AppImage"
	case runtime.GOOS == "darwin":
		return "macOS app"
	}
	exe, err := os.Executable()
	if err != nil {
		return "unknown"
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "unins000.exe")); err == nil {
			return "Windows installer"
		}
		return "Windows .exe without the installer"
	}
	return installKind(exe, s.Repo())
}

func installKind(exe, repo string) string {
	switch {
	case repo != "":
		return repo + " repository"
	case exe == Installed:
		return ".deb/.rpm package"
	default:
		return "other (built from source?)"
	}
}

// osName reads PRETTY_NAME from os-release. In a Flatpak, /etc is the
// runtime's, so the host's copy in /run/host is read first.
func osName() string {
	if runtime.GOOS == "darwin" {
		return "macOS"
	}
	if name := windowsName(); name != "" {
		return name
	}
	for _, p := range []string{"/run/host/os-release", "/etc/os-release", "/usr/lib/os-release"} {
		if !platform.Flatpak && p == "/run/host/os-release" {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		name := prettyName(bufio.NewScanner(f))
		_ = f.Close()
		if name != "" {
			return name
		}
	}
	return runtime.GOOS
}

func prettyName(sc *bufio.Scanner) string {
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

func sshVersion(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// ssh -V prints to stderr and exits 0.
	out, err := platform.NoWindow(exec.CommandContext(ctx, platform.SSHTool("ssh"), "-V")).CombinedOutput()
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if err != nil && line == "" {
		return "not found"
	}
	return line
}
