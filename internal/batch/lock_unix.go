//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package batch

import (
	"os"
	"syscall"
)

func acquireLock(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
func releaseLock(file *os.File) { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) }
func checkPrivate(info os.FileInfo) error {
	if info.Mode().Perm()&0077 != 0 {
		return os.ErrPermission
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return os.ErrPermission
	}
	return nil
}
func directorySyncRequired() bool { return true }
