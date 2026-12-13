package schema

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// A stable lock file survives atomic replacement of the bundle files.
// Closing the handle releases the byte-range lock even on process exit.
func lockCache(dir string, write bool) (*os.File, error) {
	var flags uint32
	if write {
		flags = windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	f, err := os.OpenFile(filepath.Join(dir, "schema.lock"), os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err = windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{}); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
