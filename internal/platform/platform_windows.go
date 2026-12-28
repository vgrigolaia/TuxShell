package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

const opener = "explorer.exe"

// toolDirs has Windows' own ssh, in case it's missing from PATH.
var toolDirs = []string{filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH")}

// DataDir is %LOCALAPPDATA%\\TuxShell, which only this user (and administrators) can read.
func DataDir() (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "TuxShell"), nil
}

// ConfigDir is the same folder as DataDir.
func ConfigDir() (string, error) { return DataDir() }

// RuntimeDir is "": Windows has no folder that is cleared at logout.
func RuntimeDir() string { return "" }

// SocketTempDir is the user's temporary folder.
func SocketTempDir() string { return os.TempDir() }

// DownloadsDir is the user's Downloads folder, wherever it was moved.
func DownloadsDir() (string, error) { return windows.KnownFolderPath(windows.FOLDERID_Downloads, 0) }

// DisplayServer names the desktop, for the status bar.
func DisplayServer() string { return "Windows" }

// Shell is the program for local tabs and its arguments: shell when it's set, else PowerShell 7, Windows PowerShell or
// cmd.
func Shell(shell string) (string, []string) {
	if shell != "" {
		return shell, nil
	}
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, []string{"-NoLogo"}
		}
	}
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), nil
}

// NoWindow keeps a console program run in the background from opening a console window, and returns cmd.
func NoWindow(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// Detach makes a background command unable to ask on a terminal; without a console window it can't.
func Detach(cmd *exec.Cmd) *exec.Cmd { return NoWindow(cmd) }

// Terminate ends a process. Windows has no signal that asks a windowless program to stop.
func Terminate(p *os.Process) error { return p.Kill() }
