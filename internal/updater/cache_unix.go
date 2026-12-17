//go:build unix

package updater

import (
	"os"
	"syscall"
)

// openCacheFile opens the cache without following symlinks and without
// blocking on FIFOs/devices (consistent with config.readRegularFile).
func openCacheFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
