//go:build !windows

package store

import (
	"fmt"
	"os"
	"syscall"
)

// lockMigration serializes destructive database rewrites across processes.
func lockMigration(path string) (func() error, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open migration lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, fmt.Errorf("acquire migration lock: %w", err)
	}
	return func() error {
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_UN); err != nil {
			file.Close()
			return fmt.Errorf("release migration lock: %w", err)
		}
		return file.Close()
	}, nil
}
