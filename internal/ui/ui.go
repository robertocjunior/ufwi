// Package ui holds the shared styles and rendering helpers.
package ui

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// DefaultAccent is the factory accent color.
const DefaultAccent = "#3582BD"

// defaultSelected is the selection background for DefaultAccent (kept exact so
// the default look never changes).
const defaultSelected = "#1F4E73"

var (
	Accent    = lipgloss.Color(DefaultAccent)
	Muted     = lipgloss.Color("#888888")
	Good      = lipgloss.Color("#04B575")
	Warn      = lipgloss.Color("#E5C07B")
	Title     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(Accent).Padding(0, 1)
	Help      = lipgloss.NewStyle().Foreground(Muted)
	Selected  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color(defaultSelected)).Bold(true)
	Button    = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(Good).Padding(0, 1).Bold(true)
	ButtonOff = lipgloss.NewStyle().Foreground(Muted).Background(lipgloss.Color("#333333")).Padding(0, 1)
	ErrStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F5F"))
)

var (
	hooksMu sync.Mutex
	hooks   []func()
)

// OnAccent registers f to run after every ApplyAccent, so packages can rebuild
// their own styles derived from Accent.
func OnAccent(f func()) {
	hooksMu.Lock()
	defer hooksMu.Unlock()
	hooks = append(hooks, f)
}

// ApplyAccent sets the accent color (a "#RRGGBB" hex; invalid values select
// DefaultAccent) and rebuilds every style derived from it, including the ones
// registered with OnAccent. Call it at startup, before the program runs.
func ApplyAccent(hex string) {
	if _, ok := parseHex(hex); !ok {
		hex = DefaultAccent
	}
	Accent = lipgloss.Color(hex)
	Title = Title.Background(Accent)
	sel := defaultSelected
	if !strings.EqualFold(hex, DefaultAccent) {
		sel = Darken(hex, 0.6)
	}
	Selected = Selected.Background(lipgloss.Color(sel))
	hooksMu.Lock()
	fs := append([]func(){}, hooks...)
	hooksMu.Unlock()
	for _, f := range fs {
		f()
	}
}

// Darken scales each channel of a "#RRGGBB" color by factor (0–1). Invalid
// input is returned unchanged.
func Darken(hex string, factor float64) string {
	rgb, ok := parseHex(hex)
	if !ok {
		return hex
	}
	factor = min(max(factor, 0), 1)
	for i := range rgb {
		rgb[i] = uint8(float64(rgb[i])*factor + 0.5)
	}
	return fmt.Sprintf("#%02X%02X%02X", rgb[0], rgb[1], rgb[2])
}

func parseHex(hex string) ([3]uint8, bool) {
	var out [3]uint8
	if len(hex) != 7 || hex[0] != '#' {
		return out, false
	}
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return out, false
		}
		out[i] = uint8(v)
	}
	return out, true
}

// Sanitize strips dangerous characters from untrusted text (file names, commit
// messages/authors/refs, git stderr) before it reaches the terminal, preventing
// control-sequence injection:
//
//   - C0 (incl. ESC, BEL), DEL and C1 (U+0080–U+009F, e.g. CSI U+009B, OSC U+009D)
//     are dropped. Without ESC/CSI/OSC/DCS no ANSI sequence can start, and
//     bubblezone's internal markers (ESC[<n>z) cannot be forged;
//   - TAB, CR, LF and the separators U+2028/U+2029 become a space (no line breaks);
//   - invisible format characters (category Cf: bidi LRM/RLM/LRE…RLO, isolates,
//     ALM U+061C, zero-width space, word joiner, BOM, soft hyphen, tags…) are
//     dropped, except ZWNJ/ZWJ (U+200C/U+200D), which composite emoji and some
//     scripts need and which are harmless to the terminal;
//   - invalid UTF-8 (and U+FFFD) becomes "?".
func Sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
			b.WriteRune(' ')
		case r == unicode.ReplacementChar:
			b.WriteRune('?')
		case r == 0x200C || r == 0x200D:
			b.WriteRune(r)
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x180E:
			// drop C0/C1 controls and invisible format characters
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// maxTruncRunes caps how many runes Truncate examines beyond what the requested
// width needs: huge texts (e.g. a malicious commit subject) can never cost more
// than this per render.
const maxTruncRunes = 4096

// Truncate cuts s to fit in width columns (by visual width), adding "…".
// Cost O(k log k), with k capped at maxTruncRunes+8*width runes.
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	cut := false
	if limit := maxTruncRunes + 8*width; len(s) > limit {
		n := 0
		for i := range s {
			if n == limit {
				s, cut = s[:i], true
				break
			}
			n++
		}
	}
	if !cut && lipgloss.Width(s) <= width {
		return s
	}
	rs := []rune(s)
	fits := func(k int) bool { return lipgloss.Width(string(rs[:k]))+1 <= width }
	// largest k such that rs[:k] + "…" fits (the prefix width never decreases).
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(rs[:lo]) + "…"
}
