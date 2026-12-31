//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package config

import "os"

func validateSettingsDirectory(info os.FileInfo) error {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return settingsFailure("unsafe")
	}
	return nil
}
func validateSettingsFile(info os.FileInfo) error {
	if info == nil || !info.Mode().IsRegular() {
		return settingsFailure("unsafe")
	}
	return nil
}
func syncSettingsDirectory(*os.Root) error { return nil }
