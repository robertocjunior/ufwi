package ui

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// qaBug skips tests that reproduce known bugs. To check whether the bug still
// exists (or whether the fix worked): QA_RUN_BUGS=1 go test ./...
func qaBug(t *testing.T, msg string) {
	t.Helper()
	if os.Getenv("QA_RUN_BUGS") == "" {
		t.Skip(msg)
	}
}

// hasUnsafe reports whether s contains a control byte/rune (C0, DEL or C1).
func hasUnsafe(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	for _, r := range s {
		if r >= 0x80 && r <= 0x9f {
			return true
		}
	}
	return false
}

func TestQASanitize(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"lone ESC", "a\x1bb", "ab"},
		{"CSI color", "\x1b[31mred\x1b[0m", "[31mred[0m"},
		{"CSI clear screen", "x\x1b[2Jy", "x[2Jy"},
		{"OSC title BEL", "\x1b]0;hacked\x07ok", "]0;hackedok"},
		{"OSC 8 hyperlink", "\x1b]8;;http://evil\x1b\\click\x1b]8;;\x1b\\", "]8;;http://evil\\click]8;;\\"},
		{"C1 CSI U+009B", "a\u009b31mb", "a31mb"},
		{"C1 OSC U+009D", "a\u009d0;x\u009cb", "a0;xb"},
		{"raw byte 0x9b (invalid UTF-8)", "a\x9b31m", "a?31m"},
		{"bidi RLO U+202E", "abc‮def", "abcdef"},
		{"bidi isolates", "a⁦b⁧c⁨d⁩e", "abcde"},
		{"LRM/RLM", "a‎b‏c", "abc"},
		{"zero-width space", "a​b", "ab"},
		{"invalid UTF-8", "a\xffb\xc3", "a?b?"},
		{"DEL", "a\x7fb", "ab"},
		{"NUL and BEL", "a\x00b\x07c", "abc"},
		{"tab/CR/LF become spaces", "a\tb\rc\nd", "a b c d"},
		{"accents", "ação ñ ü Ç", "ação ñ ü Ç"},
		{"simple emoji", "🎉 ✓ 🚀", "🎉 ✓ 🚀"},
		{"CJK", "日本語テキスト", "日本語テキスト"},
		{"empty", "", ""},
	}
	for _, c := range cases {
		got := Sanitize(c.in)
		if got != c.want {
			t.Errorf("%s: Sanitize(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if hasUnsafe(got) {
			t.Errorf("%s: output with control: %q", c.name, got)
		}
		if !utf8.ValidString(got) {
			t.Errorf("%s: output is not valid UTF-8: %q", c.name, got)
		}
	}
}

// Regression BUG QA-1 (fixed): other invisible format characters (Cf) must be removed.
func TestQASanitizeOtherInvisibles(t *testing.T) {
	for _, r := range []rune{0x061C, 0x2060, 0xFEFF, 0x180E, 0x00AD, 0x2061, 0x2064} {
		in := "a" + string(r) + "b"
		if got := Sanitize(in); got != "ab" {
			t.Errorf("U+%04X: Sanitize(%q) = %q, want %q", r, in, got, "ab")
		}
	}
}

// Regression BUG QA-2 (fixed): ZWJ (U+200D) composite emoji must be preserved.
func TestQASanitizeEmojiZWJ(t *testing.T) {
	for _, s := range []string{"👨‍👩‍👧", "🏳️‍🌈", "👩‍💻"} {
		if got := Sanitize(s); got != s {
			t.Errorf("ZWJ emoji changed: %q -> %q (width %d -> %d)", s, got, lipgloss.Width(s), lipgloss.Width(got))
		}
	}
}

func TestQATruncate(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"abc", 0, ""},
		{"abc", -3, ""},
		{"", 5, ""},
		{"a", 1, "a"},
		{"abc", 1, "…"},
		{"abc", 2, "a…"},
		{"abc", 3, "abc"},
		{"abcdef", 4, "abc…"},
		{"中文字", 6, "中文字"},
		{"中文字", 5, "中文…"},
		{"中文字", 4, "中…"},
		{"中文字", 3, "中…"},
		{"中文字", 2, "…"},
		{"中文字", 1, "…"},
		{"🎉🎉🎉", 3, "🎉…"},
		{"ação", 3, "aç…"},
	}
	for _, c := range cases {
		got := Truncate(c.in, c.width)
		if got != c.want {
			t.Errorf("Truncate(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
		if c.width >= 0 && lipgloss.Width(got) > c.width {
			t.Errorf("Truncate(%q, %d): width %d exceeds", c.in, c.width, lipgloss.Width(got))
		}
	}
	// property over several sizes with mixed strings
	ss := []string{"日本語とEnglish混在🎉✓ação", strings.Repeat("🚀", 30), strings.Repeat("x", 100), "ééé", "🇧🇷🇧🇷🇧🇷"}
	for _, s := range ss {
		for w := 0; w <= lipgloss.Width(s)+2; w++ {
			if got := Truncate(s, w); lipgloss.Width(got) > w {
				t.Errorf("Truncate(%q, %d) = %q with width %d", s, w, got, lipgloss.Width(got))
			}
		}
	}
}

// Regression BUG QA-3 (fixed): Truncate was O(n²); a huge commit subject froze
// rendering.
func TestQATruncatePerformance(t *testing.T) {
	s := strings.Repeat("abcdefghij", 100000) // 1M runes
	start := time.Now()
	_ = Truncate(s, 80)
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("Truncate of 1M runes to 80 columns took %v (want < 50ms)", d)
	}
}

func FuzzSanitize(f *testing.F) {
	for _, s := range []string{
		"", "abc", "\x1b[31mx", "\x1b]0;hacked\x07", "\x1b]8;;http://a\x1b\\b\x1b]8;;\x1b\\",
		"\u009b31m", "\x9b", "\xff\xfe", "a‮b", "​", "ação 🎉 日本", "\t\r\n\x00\x7f",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Sanitize(s)
		if hasUnsafe(out) {
			t.Fatalf("Sanitize(%q) = %q contains control", s, out)
		}
		if !utf8.ValidString(out) {
			t.Fatalf("Sanitize(%q) = %q is not valid UTF-8", s, out)
		}
		if strings.ContainsAny(out, "‪‫‬‭‮⁦⁧⁨⁩​‎‏") {
			t.Fatalf("Sanitize(%q) = %q contains bidi/zero-width", s, out)
		}
		if Sanitize(out) != out {
			t.Fatalf("Sanitize is not idempotent for %q", s)
		}
	})
}

func FuzzTruncate(f *testing.F) {
	f.Add("abc", 2)
	f.Add("中文字", 3)
	f.Add("🎉🎉", 1)
	f.Add("\x1b[31mred\x1b[0m", 2)
	f.Add("🇧🇷🇧🇷", 3)
	f.Add("éx", 1)
	f.Fuzz(func(t *testing.T, s string, width int) {
		if len(s) > 512 {
			s = s[:512]
		}
		width %= 300
		out := Truncate(s, width)
		if width <= 0 {
			if out != "" {
				t.Fatalf("Truncate(%q, %d) = %q, want empty", s, width, out)
			}
			return
		}
		if w := lipgloss.Width(out); w > width {
			t.Fatalf("Truncate(%q, %d) = %q has width %d", s, width, out, w)
		}
		// already sanitized input (real use in the app) must also respect the width
		ss := Sanitize(s)
		if w := lipgloss.Width(Truncate(ss, width)); w > width {
			t.Fatalf("Truncate(Sanitize(%q), %d) has width %d", s, width, w)
		}
	})
}

func TestApplyAccentRebuildsStyles(t *testing.T) {
	t.Cleanup(func() { ApplyAccent(DefaultAccent) })
	calls := 0
	OnAccent(func() { calls++ })

	ApplyAccent("#FF0000")
	if Accent != lipgloss.Color("#FF0000") {
		t.Errorf("Accent = %v", Accent)
	}
	if Title.GetBackground() != lipgloss.Color("#FF0000") {
		t.Errorf("Title background = %v", Title.GetBackground())
	}
	if Selected.GetBackground() != lipgloss.Color(Darken("#FF0000", 0.6)) {
		t.Errorf("Selected background = %v", Selected.GetBackground())
	}
	if calls != 1 {
		t.Errorf("OnAccent hook called %d times, want 1", calls)
	}

	ApplyAccent("not-a-color") // invalid: falls back to the default
	if Accent != lipgloss.Color(DefaultAccent) {
		t.Errorf("invalid accent: Accent = %v", Accent)
	}
	if Selected.GetBackground() != lipgloss.Color("#1F4E73") {
		t.Errorf("default Selected background changed: %v", Selected.GetBackground())
	}
	if calls != 2 {
		t.Errorf("OnAccent hook called %d times, want 2", calls)
	}
}

func TestDarken(t *testing.T) {
	cases := []struct {
		in     string
		factor float64
		want   string
	}{
		{"#FFFFFF", 0.5, "#808080"},
		{"#3582BD", 1, "#3582BD"},
		{"#3582BD", 0, "#000000"},
		{"#102030", 2, "#102030"}, // factor capped at 1
		{"bogus", 0.5, "bogus"},
		{"#GG0000", 0.5, "#GG0000"},
	}
	for _, c := range cases {
		if got := Darken(c.in, c.factor); got != c.want {
			t.Errorf("Darken(%q, %v) = %q, want %q", c.in, c.factor, got, c.want)
		}
	}
}
