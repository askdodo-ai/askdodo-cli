//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package config

import (
	"os"
	"syscall"
)

func settingsOwner(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(owner.Uid) == os.Geteuid()
}
func validateSettingsDirectory(info os.FileInfo) error {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 || !settingsOwner(info) {
		return settingsFailure("unsafe")
	}
	return nil
}
func validateSettingsFile(info os.FileInfo) error {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || !settingsOwner(info) {
		return settingsFailure("unsafe")
	}
	return nil
}
func syncSettingsDirectory(root *os.Root) error {
	file, err := root.Open(".")
	if err != nil {
		return settingsFailure("unavailable")
	}
	defer file.Close()
	if file.Sync() != nil {
		return settingsFailure("unavailable")
	}
	return nil
}
