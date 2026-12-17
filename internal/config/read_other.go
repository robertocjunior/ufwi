//go:build !unix

package config

import (
	"errors"
	"io"
	"os"
)

// errFileTooLarge is returned by readRegularFile when the file exceeds maxBytes.
var errFileTooLarge = errors.New("config: file too large")

// readRegularFile verifies path is a regular file (not a symlink or special
// file) and reads at most maxBytes.
func readRegularFile(path string, maxBytes int64) ([]byte, error) {
	lfi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !lfi.Mode().IsRegular() {
		return nil, errors.New("config: not a regular file")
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
