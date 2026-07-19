//go:build windows

package store

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// lockMigration serializes destructive database rewrites across processes.
func lockMigration(path string) (func() error, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open migration lock: %w", err)
	}
	overlapped := new(windows.Overlapped)
	handle := windows.Handle(file.Fd())
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, overlapped); err != nil {
		file.Close()
		return nil, fmt.Errorf("acquire migration lock: %w", err)
	}
	return func() error {
		if err := windows.UnlockFileEx(handle, 0, 1, 0, overlapped); err != nil {
			file.Close()
			return fmt.Errorf("release migration lock: %w", err)
		}
		return file.Close()
	}, nil
}
