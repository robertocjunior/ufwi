package config

import (
	"os"
	"path/filepath"
)

// StateDir returns ufwi's state directory ($XDG_STATE_HOME/ufwi or
// ~/.local/state/ufwi).
func StateDir() string {
	if x := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "ufwi")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "ufwi")
}

// UpdateCheckPath returns the file that caches the last background update check.
func UpdateCheckPath() string {
	d := StateDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "update_check.json")
}
