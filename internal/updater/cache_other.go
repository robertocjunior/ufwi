//go:build !unix

package updater

import (
	"errors"
	"os"
)

// openCacheFile refuses symlinks and opens the cache for reading.
func openCacheFile(path string) (*os.File, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("updater: cache is a symlink")
	}
	return os.Open(path)
}
