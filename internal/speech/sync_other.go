//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris

package speech

import "os"

// Windows ACLs govern privacy and os.File cannot fsync a directory handle.
func syncOutputDirectory(*os.Root) error { return nil }
