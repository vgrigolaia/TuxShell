package sshcmd

import (
	"errors"
	"os"
)

// canShare: OpenSSH for Windows has no ControlMaster (Win32-OpenSSH issues 405 and 1328), so every ssh logs in itself.
const canShare = false

func tryLock(*os.File) error { return errors.ErrUnsupported }

func ours(os.FileInfo) bool { return false }
