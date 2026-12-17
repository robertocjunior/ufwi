package config

import (
	"path/filepath"
	"testing"
)

func TestGetSetNormalizesInvalidValues(t *testing.T) {
	orig := Get()
	t.Cleanup(func() { Set(orig) })

	bad := Defaults()
	bad.AccentColor = "not-a-color"
	bad.DoubleClickMs = 5
	Set(bad)

	got := Get()
	d := Defaults()
	if got.AccentColor != d.AccentColor {
		t.Errorf("AccentColor = %q, want default %q", got.AccentColor, d.AccentColor)
	}
	if got.DoubleClickMs != d.DoubleClickMs {
		t.Errorf("DoubleClickMs = %d, want default %d", got.DoubleClickMs, d.DoubleClickMs)
	}
}

func TestXDGConfigAndStatePaths(t *testing.T) {
	home := t.TempDir()
	xdgCfg := filepath.Join(t.TempDir(), "xdg-cfg")
	xdgState := filepath.Join(t.TempDir(), "xdg-state")
	t.Setenv("HOME", home)

	// Absolute XDG paths take precedence.
	t.Setenv("XDG_CONFIG_HOME", xdgCfg)
	t.Setenv("XDG_STATE_HOME", xdgState)
	if got, want := Dir(), filepath.Join(xdgCfg, "ufwi"); got != want {
		t.Errorf("Dir() = %q, want %q", got, want)
	}
	if got, want := Path(), filepath.Join(xdgCfg, "ufwi", "config.json"); got != want {
		t.Errorf("Path() = %q, want %q", got, want)
	}
	if got, want := StateDir(), filepath.Join(xdgState, "ufwi"); got != want {
		t.Errorf("StateDir() = %q, want %q", got, want)
	}
	if got, want := UpdateCheckPath(), filepath.Join(xdgState, "ufwi", "update_check.json"); got != want {
		t.Errorf("UpdateCheckPath() = %q, want %q", got, want)
	}

	// Relative XDG paths must be ignored per XDG Base Directory spec.
	t.Setenv("XDG_CONFIG_HOME", "relative/cfg")
	t.Setenv("XDG_STATE_HOME", "relative/state")
	if got, want := Dir(), filepath.Join(home, ".config", "ufwi"); got != want {
		t.Errorf("relative XDG_CONFIG_HOME: Dir() = %q, want %q", got, want)
	}
	if got, want := StateDir(), filepath.Join(home, ".local", "state", "ufwi"); got != want {
		t.Errorf("relative XDG_STATE_HOME: StateDir() = %q, want %q", got, want)
	}
}
