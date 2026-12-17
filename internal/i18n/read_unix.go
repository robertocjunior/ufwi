//go:build unix

package i18n

import (
	"errors"
	"io"
	"os"
	"syscall"
)

var (
	errFileTooLarge = errors.New("i18n: locale file too large")
	errNotRegular   = errors.New("i18n: locale file is not a regular file")
)

// readRegularFile opens path without following symlinks and without blocking on
// FIFOs/devices, verifies it is a regular file, and reads at most maxBytes.
func readRegularFile(path string, maxBytes int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, errNotRegular
		}
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errNotRegular
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errFileTooLarge
	}
	return b, nil
}
