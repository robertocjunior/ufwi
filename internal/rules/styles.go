package rules

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/robertocjunior/ufwi/internal/ui"
)

// Styles follow navi's look; the ones derived from the accent color are
// rebuilt by applyAccentStyles.
var (
	white = lipgloss.Color("#FFFFFF")

	btnNeutral     = lipgloss.NewStyle().Foreground(white).Background(lipgloss.Color("#444455")).Padding(0, 1)
	btnDanger      = lipgloss.NewStyle().Foreground(white).Background(lipgloss.Color("#B03A3A")).Padding(0, 1).Bold(true)
	toolBtn        = lipgloss.NewStyle().Foreground(lipgloss.Color("#DCE3EA")).Background(lipgloss.Color("#2A343E")).Padding(0, 1)
	toolBtnHot     = lipgloss.NewStyle().Foreground(white).Background(ui.Accent).Bold(true).Padding(0, 1)
	updateBadge    = lipgloss.NewStyle().Foreground(lipgloss.Color("#111111")).Background(ui.Warn).Bold(true).Padding(0, 1)
	activeBadge    = lipgloss.NewStyle().Foreground(lipgloss.Color("#111111")).Background(ui.Good).Bold(true).Padding(0, 1)
	inactiveBadge  = lipgloss.NewStyle().Foreground(white).Background(lipgloss.Color("#B03A3A")).Bold(true).Padding(0, 1)
	sepStyle       = lipgloss.NewStyle().Foreground(ui.Muted)
	infoStyle      = lipgloss.NewStyle().Foreground(ui.Muted)
	headStyle      = lipgloss.NewStyle().Foreground(ui.Muted).Bold(true)
	labelStyle     = lipgloss.NewStyle().Foreground(ui.Muted)
	valueStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#EEEEEE"))
	v6Style        = lipgloss.NewStyle().Foreground(lipgloss.Color("#9AA4AE"))
	allowStyle     = lipgloss.NewStyle().Foreground(ui.Good).Bold(true)
	denyStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F5F")).Bold(true)
	limitStyle     = lipgloss.NewStyle().Foreground(ui.Warn).Bold(true)
	warnText       = lipgloss.NewStyle().Foreground(ui.Warn)
	offStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#6B7580")).Strikethrough(true)
	topMenuBtn     = lipgloss.NewStyle().Foreground(lipgloss.Color("#DCE3EA")).Padding(0, 1)
	topMenuBtnOpen = lipgloss.NewStyle().Foreground(white).Background(ui.Accent).Bold(true).Padding(0, 1)
	addrBg         = lipgloss.Color("#222830")
	addrBarSt      = lipgloss.NewStyle().Background(addrBg)
	addrCrumb      = lipgloss.NewStyle().Foreground(lipgloss.Color("#CCCCCC")).Background(addrBg)
	addrSep        = lipgloss.NewStyle().Foreground(ui.Muted).Background(addrBg)
	cursorIdle     = lipgloss.NewStyle().Background(lipgloss.Color("#2A343E"))
	iconStyle      = lipgloss.NewStyle().Foreground(ui.Accent)
	dirStyle       = lipgloss.NewStyle().Bold(true)
	fileStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#BBBBBB"))
	checkOn        = lipgloss.NewStyle().Foreground(ui.Accent).Bold(true)
	tabStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#9AA4AE"))
	tabActive      = lipgloss.NewStyle().Foreground(white).Background(ui.Accent).Bold(true)
	dockerBar      = lipgloss.NewStyle().Foreground(lipgloss.Color("#111111")).Background(ui.Warn)
	inputStyle     = lipgloss.NewStyle().Background(lipgloss.Color("#15202B")).Foreground(white)
	inputIdle      = lipgloss.NewStyle().Background(lipgloss.Color("#1C2A37")).Foreground(lipgloss.Color("#DDDDDD"))
	caretStyle     = lipgloss.NewStyle().Reverse(true)
	warnBox        = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Warn).Padding(0, 2)
	dangerBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#FF5F5F")).Padding(0, 2)
	dialogBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Accent).Padding(0, 2)
	dialogTitle    = lipgloss.NewStyle().Bold(true).Foreground(ui.Accent)
	keyStyle       = lipgloss.NewStyle().Bold(true).Foreground(white)
	chipStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#DDDDDD")).Background(lipgloss.Color("#2A343E")).Padding(0, 1)
	chipHot        = lipgloss.NewStyle().Foreground(white).Background(ui.Accent).Bold(true).Padding(0, 1)

	menuBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Muted)
	menuItem     = lipgloss.NewStyle().Foreground(lipgloss.Color("#DDDDDD"))
	menuHot      = lipgloss.NewStyle().Foreground(white).Background(ui.Accent)
	menuDisabled = lipgloss.NewStyle().Foreground(lipgloss.Color("#666666"))
	menuKey      = lipgloss.NewStyle().Foreground(ui.Muted)
	menuSep      = lipgloss.NewStyle().Foreground(lipgloss.Color("#444444"))
)

func init() { ui.OnAccent(applyAccentStyles) }

func applyAccentStyles() {
	toolBtnHot = toolBtnHot.Background(ui.Accent)
	dialogBox = dialogBox.BorderForeground(ui.Accent)
	dialogTitle = dialogTitle.Foreground(ui.Accent)
	chipHot = chipHot.Background(ui.Accent)
	tabActive = tabActive.Background(ui.Accent)
	topMenuBtnOpen = topMenuBtnOpen.Background(ui.Accent)
	menuHot = menuHot.Background(ui.Accent)
	iconStyle = iconStyle.Foreground(ui.Accent)
	checkOn = checkOn.Foreground(ui.Accent)
}

// padRight pads s with spaces to visual width w (s must already fit).
func padRight(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// cell sanitizes, truncates and pads untrusted text to width w.
func cell(s string, w int) string {
	return padRight(ui.Truncate(ui.Sanitize(s), w), w)
}

// fit cuts an already styled line to w columns.
func fit(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "")
}

func actionStyle(action string) lipgloss.Style {
	switch action {
	case "ALLOW":
		return allowStyle
	case "LIMIT":
		return limitStyle
	default:
		return denyStyle
	}
}
