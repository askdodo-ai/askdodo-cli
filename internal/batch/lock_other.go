//go:build !windows && !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package batch

import (
	"fmt"
	"os"
)

func acquireLock(*os.File) error {
	return fmt.Errorf("exclusive batch locking is unsupported on this platform")
}
func releaseLock(*os.File)           {}
func checkPrivate(os.FileInfo) error { return nil }
func directorySyncRequired() bool    { return true }
