package ui

import (
	"strings"
	"testing"
	"time"
)

// SEC-1: Sanitize removes ESC (so no bubblezone marker ESC[<n>z can be forged),
// C1, every invisible Cf character (except ZWNJ/ZWJ) and line separators.
func TestSecSanitize(t *testing.T) {
	cases := map[string]string{
		"a\x1b[999zb":             "a[999zb", // bubblezone marker
		"a\x1bP1$qm\x1b\\b":       "aP1$qm\\b",
		"a\u009b2Jb\u0090x\u009c": "a2Jbx",
		"a\u061cb\u2060c\ufeffd":  "abcd",
		"a\u00adb\u180ec":         "abc",
		"a\U000E0041b":            "ab", // tag char
		"a\u2028b\u2029c":         "a b c",
		"👩\u200d💻":                "👩\u200d💻",
	}
	for in, want := range cases {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

// SEC-11: Truncate has a bounded cost for huge inputs.
func TestSecTruncateHugeInput(t *testing.T) {
	s := strings.Repeat("abcdefghij", 100000) // 1 MB
	start := time.Now()
	for i := 0; i < 20; i++ {
		if got := Truncate(s, 200); got != s[:199]+"…" {
			t.Fatalf("wrong huge Truncate: %q", got[:20])
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("20 Truncates of 1MB took %v", d)
	}
	zw := strings.Repeat("é", 50000) // combining marks (width 0)
	if got := Truncate(zw, 10); len([]rune(got)) > maxTruncRunes+80+1 {
		t.Errorf("Truncate did not cap the runes: %d", len([]rune(got)))
	}
}
