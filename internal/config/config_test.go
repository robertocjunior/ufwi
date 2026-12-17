package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	c, err := Load(p)
	if err != nil || c != Defaults() {
		t.Fatalf("missing file should give defaults: %+v %v", c, err)
	}
	c.Language, c.SSHGuard, c.DockerCheck = "pt-BR", false, false
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(p)); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", fi.Mode().Perm())
	}
	got, err := Load(p)
	if err != nil || got != c {
		t.Errorf("round trip: %+v %v", got, err)
	}
}

func TestNormalizeAndPartialFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"ssh_guard": false, "accent_color": "red", "double_click_ms": 5, "unknown": 1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	d := Defaults()
	if c.SSHGuard || c.AccentColor != d.AccentColor || c.DoubleClickMs != d.DoubleClickMs || !c.DockerCheck || !c.CheckUpdates {
		t.Errorf("normalize/partial: %+v", c)
	}
	if err := os.WriteFile(p, []byte(`{bad`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(p); err == nil || c != Defaults() {
		t.Error("invalid JSON should return an error and the defaults")
	}
}

func TestDefaultsAreSafe(t *testing.T) {
	d := Defaults()
	if !d.SSHGuard || !d.DockerCheck {
		t.Errorf("guards must be on by default: %+v", d)
	}
}

func TestValidColor(t *testing.T) {
	for s, want := range map[string]bool{"#3582BD": true, "#abcdef": true, "3582BD": false, "#3582B": false, "#GGGGGG": false, "": false} {
		if got := ValidColor(s); got != want {
			t.Errorf("ValidColor(%q) = %v", s, got)
		}
	}
}

func TestLoadRejectsSymlinkAndLargeFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	if err := os.WriteFile(real, []byte(`{"language":"pt-BR"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "config.json")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if _, err := Load(link); err == nil {
		t.Error("a symlinked config must not be followed")
	}
	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, make([]byte, maxConfigFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(big); err == nil {
		t.Error("an oversized config must be rejected")
	}
}

func TestDisabledRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "disabled.json")
	if l, err := LoadDisabled(p); err != nil || l != nil {
		t.Fatalf("missing file: %v %v", l, err)
	}
	in := []DisabledRule{{Spec: []string{"allow", "22"}, Position: 3, To: "22", Action: "ALLOW"}}
	if err := SaveDisabled(p, in); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	out, err := LoadDisabled(p)
	if err != nil || len(out) != 1 || out[0].Position != 3 || out[0].Spec[1] != "22" {
		t.Fatalf("%+v %v", out, err)
	}
	if err := os.WriteFile(p, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDisabled(p); err == nil {
		t.Error("invalid JSON must fail (callers then keep the rules untouched)")
	}
}
