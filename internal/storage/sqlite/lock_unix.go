//go:build unix

package sqlite

import (
	"os"
	"syscall"
)

// lockFile takes a non-blocking exclusive lock that the OS releases if the process dies.
func lockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }
