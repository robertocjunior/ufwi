// Package config holds the user settings (~/.config/ufwi/config.json).
//
// The active settings are read with Get(); main loads them once at startup
// with Load and installs them with Set. Unknown or invalid values fall back
// to the defaults, so a hand-edited file can never break ufwi.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Config is the full set of user settings. JSON names are the file format.
type Config struct {
	// Appearance
	Language    string `json:"language"`     // "auto" or a language code ("en", "pt-BR", …)
	AccentColor string `json:"accent_color"` // hex color, e.g. "#3582BD"

	// Behavior
	MouseHover    bool `json:"mouse_hover"`     // track mouse movement (menu hover)
	DoubleClickMs int  `json:"double_click_ms"` // double-click interval (200–1000)
	SSHGuard      bool `json:"ssh_guard"`       // warn before actions that can lock out the SSH session
	DockerCheck   bool `json:"docker_check"`    // list Docker ports published outside UFW's control

	// System
	CheckUpdates bool `json:"check_updates"` // silently check GitHub Releases on startup
}

// Defaults returns the factory settings.
func Defaults() Config {
	return Config{
		Language:      "auto",
		AccentColor:   "#3582BD",
		MouseHover:    true,
		DoubleClickMs: 500,
		SSHGuard:      true,
		DockerCheck:   true,
		CheckUpdates:  true,
	}
}

var (
	mu  sync.RWMutex
	cur = Defaults()
)

// Get returns the active settings.
func Get() Config {
	mu.RLock()
	defer mu.RUnlock()
	return cur
}

// Set installs c (normalized) as the active settings.
func Set(c Config) {
	mu.Lock()
	defer mu.Unlock()
	cur = c.Normalize()
}

// Dir returns ufwi's configuration directory ($XDG_CONFIG_HOME/ufwi or
// ~/.config/ufwi).
func Dir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "ufwi")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "ufwi")
}

// Path returns the settings file path.
func Path() string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "config.json")
}

// maxConfigFile bounds how much of config.json is read.
const maxConfigFile = 256 << 10

// Load reads the settings from path. A missing file returns the defaults
// without error; fields absent from the file keep their defaults.
func Load(path string) (Config, error) {
	c := Defaults()
	if path == "" {
		return c, nil
	}
	b, err := readRegularFile(path, maxConfigFile)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Defaults(), err
	}
	return c.Normalize(), nil
}

// Save writes c to path atomically (temporary file + rename), mode 0600.
func Save(path string, c Config) error {
	if path == "" {
		return errors.New("config: no path")
	}
	b, err := json.MarshalIndent(c.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(b, '\n'))
}

// writeAtomic writes data to path through a temporary file in the same
// directory (mode 0600) and a rename, creating the directory with mode 0700.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() && fi.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(dir, 0o700)
	}
	tmp, err := os.CreateTemp(dir, ".ufwi-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Normalize replaces invalid values with the defaults.
func (c Config) Normalize() Config {
	d := Defaults()
	if c.Language == "" {
		c.Language = d.Language
	}
	if !ValidColor(c.AccentColor) {
		c.AccentColor = d.AccentColor
	}
	if c.DoubleClickMs < 200 || c.DoubleClickMs > 1000 {
		c.DoubleClickMs = d.DoubleClickMs
	}
	return c
}

// ValidColor reports whether s is a #RRGGBB hex color.
func ValidColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}
