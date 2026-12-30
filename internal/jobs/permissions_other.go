//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package jobs

import (
	"errors"
	"os"
)

// Windows access is controlled by ACLs, not Unix permission bits.
func checkDirectory(info os.FileInfo) error {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("job directory must not be a symbolic link")
	}
	return nil
}

func checkRecord(info os.FileInfo) error {
	if info == nil || !info.Mode().IsRegular() {
		return errors.New("job record must be a regular file")
	}
	return nil
}

// Directory handles cannot be fsynced through os.File on Windows. Each record
// is synced before its atomic rename or link publishes the replacement.
func syncDirectory(*os.Root) error { return nil }
