//go:build !windows

package sshcmd

import (
	"os"
	"syscall"
)

// CanShare: OpenSSH shares connections through ControlMaster here.
const CanShare = true

// tryLock locks f until it's closed, or fails when another process has it.
func tryLock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

// ours reports whether this user owns the file.
func ours(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
