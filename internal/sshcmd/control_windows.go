package sshcmd

import (
	"errors"
	"os"
)

// CanShare: OpenSSH for Windows has no ControlMaster (Win32-OpenSSH issues 405 and 1328), so every ssh logs in itself.
const CanShare = false

func tryLock(*os.File) error { return errors.ErrUnsupported }

func ours(os.FileInfo) bool { return false }
