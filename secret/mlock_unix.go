//go:build unix

package secret

import "syscall"

func lockMemory(parts ...[]byte) bool {
	ok := true
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		if err := syscall.Mlock(part); err != nil {
			ok = false
		}
	}
	return ok
}

func unlockMemory(parts ...[]byte) {
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		_ = syscall.Munlock(part)
	}
}
