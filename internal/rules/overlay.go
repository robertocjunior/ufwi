package rules

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// overlay draws box over base with its top-left corner at (x, y), without
// exceeding maxH lines. Background zone markers are stripped so the line cuts
// don't leave broken markers, without calling zone.Scan (the outer Scan in the
// root model resolves the box's own zones).
func overlay(base, box string, x, y, maxH int) string {
	lines := strings.Split(stripZoneMarkers(base), "\n")
	bl := strings.Split(box, "\n")
	if len(bl) > maxH {
		bl = bl[:maxH]
	}
	bw, W := 0, 0
	for _, l := range bl {
		bw = max(bw, lipgloss.Width(l))
	}
	for _, l := range lines {
		W = max(W, ansi.StringWidth(l))
	}
	// box wider than the screen: stick to the left and cut the excess instead
	// of letting the terminal wrap the lines
	if W > 0 && bw > W {
		for i := range bl {
			bl[i] = ansi.Truncate(bl[i], W, "")
		}
		bw, x = W, 0
	} else if W > 0 && x+bw > W {
		x = W - bw
	}
	x = max(x, 0)
	for i, l := range bl {
		row := y + i
		if row < 0 || row >= len(lines) {
			continue
		}
		l += strings.Repeat(" ", max(bw-lipgloss.Width(l), 0))
		b := lines[row]
		left := ansi.Truncate(b, x, "")
		left += strings.Repeat(" ", max(x-ansi.StringWidth(left), 0))
		right := ansi.TruncateLeft(b, x+bw, "")
		lines[row] = left + "\x1b[0m" + l + "\x1b[0m" + right
	}
	return strings.Join(lines, "\n")
}

// stripZoneMarkers removes bubblezone ANSI markers (\x1b[<digits>z) from s
// without updating the global zone manager.
func stripZoneMarkers(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			if b.Len() == 0 {
				return s
			}
			b.WriteString(s)
			return b.String()
		}
		j := i + 2
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i+2 && j < len(s) && s[j] == 'z' {
			b.WriteString(s[:i])
			s = s[j+1:]
			continue
		}
		b.WriteString(s[:i+2])
		s = s[i+2:]
	}
}

// overlayCentered draws box centered over base.
func (m Model) overlayCentered(base, box string) string {
	W, H := m.layoutW(), m.layoutH()
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	return overlay(base, box, max((W-bw)/2, 0), max((H-bh)/2, 0), H)
}
