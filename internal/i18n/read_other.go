//go:build !unix

package i18n

import (
	"errors"
	"io"
	"os"
)

var (
	errFileTooLarge = errors.New("i18n: locale file too large")
	errNotRegular   = errors.New("i18n: locale file is not a regular file")
)

// readRegularFile verifies path is a regular file (not a symlink or special
// file) and reads at most maxBytes.
func readRegularFile(path string, maxBytes int64) ([]byte, error) {
	lfi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !lfi.Mode().IsRegular() {
		return nil, errNotRegular
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errFileTooLarge
	}
	return b, nil
}
