//go:build unix

package sqlite

import (
	"os"
	"syscall"
)

// openLocked opens path with a non-blocking exclusive flock that the OS drops when the
// file is closed or the process dies.
func openLocked(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
