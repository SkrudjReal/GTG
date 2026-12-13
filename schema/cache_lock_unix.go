//go:build !windows

package schema

import (
	"os"
	"syscall"
)

// Hold a shared or exclusive lock across all three files. The directory
// itself is stable while atomicWrite replaces individual files.
func lockCache(dir string, write bool) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_SH
	if write {
		mode = syscall.LOCK_EX
	}
	for {
		err = syscall.Flock(int(f.Fd()), mode)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
