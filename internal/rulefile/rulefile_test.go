package rulefile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatParseRoundTrip(t *testing.T) {
	specs := [][]string{
		{"allow", "in", "proto", "tcp", "from", "any", "to", "any", "port", "22", "comment", "ssh"},
		{"allow", "in", "from", "any", "to", "any", "app", "Nginx Full"},
		{"deny", "in", "from", "203.0.113.0/24", "to", "any", "comment", "bad # bots"},
	}
	text := Format(specs, Header("vps", time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)))
	for _, want := range []string{
		"# ufwi rules — exported 2026-12-18 09:00 from vps\n",
		"allow in proto tcp from any to any port 22 comment 'ssh'\n",
		"app 'Nginx Full'\n",
		"comment 'bad # bots'\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	lines, err := Parse(text)
	if err != nil || len(lines) != 3 {
		t.Fatalf("%v %v", lines, err)
	}
	for i, l := range lines {
		if l.Err != nil || strings.Join(l.Spec, "|") != strings.Join(specs[i], "|") {
			t.Errorf("line %d: %q %v", i, l.Spec, l.Err)
		}
	}
	if lines[0].Rule.Comment != "ssh" || lines[0].Num != 5 {
		t.Errorf("display: %+v", lines[0])
	}
}

func TestParseLine(t *testing.T) {
	for _, ok := range []string{"sudo ufw allow 22/tcp", "ufw deny from 10.0.0.1", "limit ssh", "route allow in on eth0 out on eth1"} {
		if l := ParseLine(1, ok); l.Err != nil {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{
		"insert 1 allow 22", "delete 3", "--force reset", "allow --dry-run 22", "reset", "disable",
		"allow 22 comment 'open", "allow 22 comment \"x'y\"", "allow $(id)", "allow 22; reboot`",
	} {
		if l := ParseLine(1, bad); !errors.Is(l.Err, ErrBadLine) {
			t.Errorf("%q accepted: %q", bad, l.Spec)
		}
	}
	lines, _ := Parse("# c\n\n  \r\nallow 80\r\n")
	if len(lines) != 1 || lines[0].Num != 4 {
		t.Fatalf("%+v", lines)
	}
}

func TestReadAndWrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.ufw")
	if err := Write(p, "allow 22\n", nil); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if s, err := Read(p); err != nil || s != "allow 22\n" {
		t.Fatalf("%q %v", s, err)
	}
	// a symbolic link at the target is replaced, not followed
	victim := filepath.Join(dir, "victim")
	os.WriteFile(victim, []byte("keep"), 0o600)
	link := filepath.Join(dir, "link.ufw")
	if err := os.Symlink(victim, link); err == nil {
		if err := Write(link, "allow 80\n", nil); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(victim); string(b) != "keep" {
			t.Error("write followed the symlink")
		}
	}
	if err := Write(dir, "x", nil); !errors.Is(err, ErrNotRegular) {
		t.Errorf("folder target: %v", err)
	}
	if _, err := Read(dir); !errors.Is(err, ErrNotRegular) {
		t.Errorf("read folder: %v", err)
	}
	big := filepath.Join(dir, "big.ufw")
	os.WriteFile(big, []byte(strings.Repeat("#", maxFileSize+1)), 0o600)
	if _, err := Read(big); !errors.Is(err, ErrTooLarge) {
		t.Errorf("big: %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".ufwi-export-*"))
	if len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestWithExt(t *testing.T) {
	if WithExt("rules") != "rules.ufw" || WithExt("rules.txt") != "rules.txt" {
		t.Error("ext")
	}
	if DefaultName(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) != "ufw-rules-2026-12-18.ufw" {
		t.Error("default name")
	}
}
