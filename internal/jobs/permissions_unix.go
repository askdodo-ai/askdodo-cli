//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package jobs

import (
	"errors"
	"os"
	"syscall"
)

func ownerOnly(info os.FileInfo, mode os.FileMode) error {
	if info == nil || info.Mode().Perm() != mode {
		return errors.New("job data requires owner-only permissions")
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != os.Geteuid() {
		return errors.New("job data must belong to the current user")
	}
	return nil
}

func checkDirectory(info os.FileInfo) error {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("job directory must not be a symbolic link")
	}
	return ownerOnly(info, 0700)
}

func checkRecord(info os.FileInfo) error {
	if info == nil || !info.Mode().IsRegular() {
		return errors.New("job record must be a regular file")
	}
	return ownerOnly(info, 0600)
}

func syncDirectory(root *os.Root) error {
	file, err := root.Open(".")
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}
