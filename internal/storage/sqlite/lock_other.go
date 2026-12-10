//go:build !unix && !windows

package sqlite

import (
	"errors"
	"os"
)

// openLocked fails closed where no file lock is available, rather than letting two servers
// share a database.
func openLocked(string) (*os.File, error) {
	return nil, errors.New("database ownership locking is not supported on this platform")
}
