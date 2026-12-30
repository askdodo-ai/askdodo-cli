//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package config

import "os"

// Unix permission bits do not model Windows ACLs. The user chooses the file,
// and regular-file/symlink/identity checks remain enforced on every platform.
func checkPermissions(os.FileInfo) error { return nil }
