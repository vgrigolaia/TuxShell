package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Reveal shows file selected in an Explorer window.
func Reveal(file string) error {
	// Explorer reads its command line its own way: the quotes go around the path only. A file name can't have one.
	if strings.ContainsAny(file, "\"\r\n\x00") {
		return errors.New("not a valid file name")
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(systemDir), "explorer.exe"))
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + file + `"`}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't show %s: %w", file, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
