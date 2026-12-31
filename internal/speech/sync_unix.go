//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package speech

import "os"

func syncOutputDirectory(root *os.Root) error {
	file, err := root.Open(".")
	if err != nil {
		return outputError()
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return outputError()
	}
	return nil
}
