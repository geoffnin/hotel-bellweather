//go:build !unix

package sqlite

import "os"

// lockFile does not enforce single-server ownership on platforms without flock.
func lockFile(*os.File) error { return nil }
