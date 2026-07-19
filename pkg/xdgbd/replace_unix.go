//go:build !windows

package xdgbd

import "os"

// replaceFile atomically replaces an existing destination on Unix systems.
func replaceFile(source, destination string) error {
	return os.Rename(source, destination)
}
