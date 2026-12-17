package updater

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ui"
)

var (
	white      = lipgloss.Color("#FFFFFF")
	btnNeutral = lipgloss.NewStyle().Foreground(white).Background(lipgloss.Color("#444455")).Padding(0, 1)
	mutedStyle = lipgloss.NewStyle().Foreground(ui.Muted)
	goodStyle  = lipgloss.NewStyle().Foreground(ui.Good).Bold(true)
	warnStyle  = lipgloss.NewStyle().Foreground(ui.Warn).Bold(true)
	spinFrames = []string{"-", "\\", "|", "/"}
)

// View implements tea.Model.
func (m Model) View() string { return zone.Scan(m.render()) }

func (m Model) render() string {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}

	boxW := min(max(w-4, 16), w, 64)
	innerW := max(boxW-6, 1) // border (2) + horizontal padding (4)

	header := ui.Title.Render(ui.Truncate("ufwi · "+i18n.T("update.title"), max(innerW-2, 1)))
	lines := []string{header, ""}

	cur := ui.Sanitize(FormatVersion(m.currentVer, m.currentCode))
	lat := ui.Sanitize(FormatVersion(m.release.TagName, m.release.Codename))

	switch m.state {
	case stateChecking:
		spin := lipgloss.NewStyle().Foreground(ui.Accent).Bold(true).Render(spinFrames[m.spinIdx%len(spinFrames)])
		lines = append(lines,
			spin+" "+ui.Truncate(i18n.T("update.checking"), max(innerW-2, 1)),
			"",
			m.kvLine(i18n.T("update.current"), cur, innerW),
			"",
			m.rightButtons(innerW, zone.Mark(m.cancelID(), ui.Button.Render(i18n.T("update.cancel")))),
			mutedStyle.Render(ui.Truncate(i18n.T("update.hints_wait"), innerW)),
		)

	case stateUpToDate:
		lines = append(lines,
			goodStyle.Render(ui.Truncate(i18n.T("update.up_to_date"), innerW)),
			"",
			m.kvLine(i18n.T("update.current"), cur, innerW),
			m.kvLine(i18n.T("update.latest"), lat, innerW),
			"",
			m.rightButtons(innerW, zone.Mark(m.closeID(), ui.Button.Render(i18n.T("update.close")))),
			mutedStyle.Render(ui.Truncate(i18n.T("update.hints_close"), innerW)),
		)

	case stateDev:
		lines = append(lines,
			warnStyle.Render(wrapText(i18n.T("update.dev_build"), innerW)),
			"",
			m.kvLine(i18n.T("update.current"), cur, innerW),
			"",
			m.rightButtons(innerW, zone.Mark(m.closeID(), ui.Button.Render(i18n.T("update.close")))),
			mutedStyle.Render(ui.Truncate(i18n.T("update.hints_close"), innerW)),
		)

	case stateAvailable:
		yesStyle, noStyle := btnNeutral, btnNeutral
		if m.focusYes {
			yesStyle = ui.Button
		} else {
			noStyle = ui.Button
		}
		btns := zone.Mark(m.yesID(), yesStyle.Render(i18n.T("update.yes"))) + "  " +
			zone.Mark(m.noID(), noStyle.Render(i18n.T("update.no")))
		lines = append(lines,
			warnStyle.Render(ui.Truncate(i18n.T("update.available"), innerW)),
			"",
			m.kvLine(i18n.T("update.current"), cur, innerW),
			m.kvLine(i18n.T("update.latest"), lat, innerW),
			"",
			wrapText(i18n.T("update.question"), innerW),
			"",
			m.rightButtons(innerW, btns),
			mutedStyle.Render(ui.Truncate(i18n.T("update.hints_prompt"), innerW)),
		)

	case stateInstalling:
		spin := lipgloss.NewStyle().Foreground(ui.Accent).Bold(true).Render(spinFrames[m.spinIdx%len(spinFrames)])
		var msg string
		switch m.stage {
		case StageVerifying:
			msg = i18n.T("update.verifying")
		case StageInstalling:
			msg = i18n.T("update.installing", "version", lat)
		default:
			msg = i18n.T("update.downloading", "version", lat)
		}
		lines = append(lines,
			spin+" "+ui.Truncate(msg, max(innerW-2, 1)),
			"",
			m.kvLine(i18n.T("update.current"), cur, innerW),
			m.kvLine(i18n.T("update.latest"), lat, innerW),
			"",
			m.rightButtons(innerW, zone.Mark(m.cancelID(), ui.Button.Render(i18n.T("update.cancel")))),
			mutedStyle.Render(ui.Truncate(i18n.T("update.hints_wait"), innerW)),
		)

	case stateDone:
		lines = append(lines,
			goodStyle.Render(ui.Truncate(i18n.T("update.done", "version", lat), innerW)),
			"",
			wrapText(i18n.T("update.installed_at", "path", ui.Sanitize(m.installedPath)), innerW),
			mutedStyle.Render(wrapText(i18n.T("update.restart_hint"), innerW)),
			"",
			m.rightButtons(innerW, zone.Mark(m.closeID(), ui.Button.Render(i18n.T("update.close")))),
			mutedStyle.Render(ui.Truncate(i18n.T("update.hints_close"), innerW)),
		)

	case stateError:
		errText := ""
		if m.err != nil {
			errText = ui.Sanitize(m.err.Error())
		}
		var btns string
		hintKey := "update.hints_close"
		if m.errDuringCheck {
			hintKey = "update.hints_retry"
			retryStyle, closeStyle := btnNeutral, btnNeutral
			if m.focusRetry {
				retryStyle = ui.Button
			} else {
				closeStyle = ui.Button
			}
			btns = zone.Mark(m.retryID(), retryStyle.Render(i18n.T("update.retry"))) + "  " +
				zone.Mark(m.closeID(), closeStyle.Render(i18n.T("update.close")))
		} else {
			btns = zone.Mark(m.closeID(), ui.Button.Render(i18n.T("update.close")))
		}
		lines = append(lines,
			ui.ErrStyle.Bold(true).Render(ui.Truncate(i18n.T("update.failed"), innerW)),
			"",
			wrapText(errText, innerW),
			"",
			m.rightButtons(innerW, btns),
			mutedStyle.Render(ui.Truncate(i18n.T(hintKey), innerW)),
		)
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ui.Accent).
		Padding(0, 2).
		Width(max(boxW-2, 1)).
		Render(strings.Join(lines, "\n"))

	if w < 10 || h < 6 || lipgloss.Width(box) > w || lipgloss.Height(box) > h {
		return lipgloss.NewStyle().MaxWidth(w).MaxHeight(h).Render(box)
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) kvLine(label, value string, w int) string {
	lbl := mutedStyle.Render(ui.Sanitize(label))
	lw := ansi.StringWidth(lbl)
	val := ui.Truncate(ui.Sanitize(value), max(w-lw-1, 1))
	return lbl + " " + val
}

func (m Model) rightButtons(w int, btns string) string {
	if pad := w - ansi.StringWidth(btns); pad > 0 {
		return strings.Repeat(" ", pad) + btns
	}
	return btns
}

func wrapText(s string, w int) string {
	return lipgloss.NewStyle().Width(max(w, 1)).Render(ui.Sanitize(s))
}
