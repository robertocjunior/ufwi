package rules

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ufw"
	"github.com/robertocjunior/ufwi/internal/ui"
)

// dialogW is the inner width of the dialogs for the current screen.
func (m Model) dialogW(want int) int {
	return min(max(m.layoutW()-10, 20), want)
}

// buttons renders zone-marked buttons right-aligned in w columns.
func buttons(w int, bs ...string) string {
	return lipgloss.PlaceHorizontal(w, lipgloss.Right, strings.Join(bs, "  "))
}

// wrap renders text wrapped at w columns.
func wrap(s string, w int) string { return lipgloss.NewStyle().Width(w).Render(s) }

// ---------- confirm ----------

// confirmState is a Yes/No question with "Cancel" focused by default.
type confirmState struct {
	title    string
	body     []string
	danger   bool
	yesLabel string
	yes      bool // focused button (false = cancel)
	onYes    func(Model) (Model, tea.Cmd)
}

func (m Model) confirmAnswer(yes bool) (Model, tea.Cmd) {
	c := m.confirm
	m.confirm = nil
	if yes {
		return c.onYes(m)
	}
	return m, nil
}

func (m Model) confirmKey(k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "y", "Y", "s", "S": // "s" = "sim" (Portuguese for yes)
		return m.confirmAnswer(true)
	case "n", "N", "esc", "q":
		return m.confirmAnswer(false)
	case "enter", " ":
		return m.confirmAnswer(m.confirm.yes)
	case "left", "right", "tab", "shift+tab", "h", "l":
		c := *m.confirm
		c.yes = !c.yes
		m.confirm = &c
	}
	return m, nil
}

func (m Model) confirmMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if !isClick(e) {
		return m, nil
	}
	switch {
	case inZone(m.id("cf:yes"), e):
		return m.confirmAnswer(true)
	case inZone(m.id("cf:no"), e):
		return m.confirmAnswer(false)
	}
	return m, nil
}

func (m Model) confirmView() string {
	c := m.confirm
	w := m.dialogW(60)
	yesSt, noSt := btnNeutral, btnNeutral
	if c.yes {
		yesSt = ui.Button
		if c.danger {
			yesSt = btnDanger
		}
	} else {
		noSt = ui.Button
	}
	title := lipgloss.NewStyle().Bold(true).Foreground(ui.Warn)
	box := warnBox
	if c.danger {
		title = title.Foreground(lipgloss.Color("#FF5F5F"))
		box = dangerBox
	}
	rows := []string{title.Render(ui.Truncate(c.title, w)), ""}
	for _, b := range c.body {
		rows = append(rows, wrap(b, w))
	}
	rows = append(rows, "", buttons(w,
		zone.Mark(m.id("cf:yes"), yesSt.Render(c.yesLabel)),
		zone.Mark(m.id("cf:no"), noSt.Render(i18n.T("dialog.cancel")))))
	return box.Render(strings.Join(rows, "\n"))
}

// ---------- details ----------

func (m Model) detailsKey(k tea.KeyMsg) (Model, tea.Cmd) {
	i := *m.details
	_, dk, disabled := m.disabledAt(i)
	switch k.String() {
	case "esc", "enter", "q":
		m.details = nil
	case "delete", "d":
		m.details = nil
		if disabled {
			return m.askForget(dk)
		}
		return m.askDelete(i)
	case " ", "x":
		m.details = nil
		return m.toggleRow(i)
	case "i":
		if !disabled {
			m.details = nil
			return m.openInsert(i)
		}
	}
	return m, nil
}

func (m Model) detailsMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if !isClick(e) {
		return m, nil
	}
	i := *m.details
	_, dk, disabled := m.disabledAt(i)
	switch {
	case inZone(m.id("dt:delete"), e):
		m.details = nil
		if disabled {
			return m.askForget(dk)
		}
		return m.askDelete(i)
	case inZone(m.id("dt:toggle"), e):
		m.details = nil
		return m.toggleRow(i)
	case inZone(m.id("dt:insert"), e):
		m.details = nil
		return m.openInsert(i)
	case inZone(m.id("dt:close"), e), !inZone(m.id("dt:box"), e):
		m.details = nil
	}
	return m, nil
}

func (m Model) detailsView() string {
	i := *m.details
	var r ufw.Rule
	d, _, disabled := m.disabledAt(i)
	switch {
	case disabled:
		r = asRule(d)
	case i >= 0 && i < len(m.rules()):
		r = m.rules()[i]
	default:
		return ""
	}
	w := m.dialogW(64)
	lw := 14
	field := func(label, value string) string {
		return labelStyle.Render(cell(label, lw)) + valueStyle.Render(ui.Truncate(ui.Sanitize(value), max(w-lw, 1)))
	}
	num := "—"
	if r.Num > 0 {
		num = strconv.Itoa(r.Num)
	}
	dir := r.Direction
	if dir == "" {
		dir = "IN"
	}
	family := "IPv4"
	if r.V6 {
		family = "IPv6"
	}
	if r.Spec != nil {
		family = "IPv4 + IPv6"
	}
	rows := []string{dialogTitle.Render(ui.Truncate(i18n.T("details.title"), w)), ""}
	if disabled {
		rows = append(rows, warnText.Render(wrap(i18n.T("details.disabled", "date", d.At.Local().Format("2006-01-02 15:04")), w)), "")
	} else {
		rows = append(rows, field(i18n.T("details.num"), num))
	}
	rows = append(rows,
		labelStyle.Render(cell(i18n.T("details.action"), lw))+actionStyle(r.Action).Render(ui.Truncate(ui.Sanitize(r.Action), max(w-lw, 1))),
		field(i18n.T("details.direction"), dir),
		field(i18n.T("col.to"), r.To),
		field(i18n.T("col.from"), r.From),
	)
	if !disabled {
		rows = append(rows, field(i18n.T("details.family"), family))
	}
	if r.Log != "" {
		rows = append(rows, field(i18n.T("details.log"), r.Log))
	}
	rows = append(rows, field(i18n.T("col.comment"), orDash(r.Comment)))
	if disabled {
		rows = append(rows, field(i18n.T("details.command"), "ufw "+strings.Join(d.Spec, " ")))
	} else if r.Spec != nil {
		rows = append(rows, "", infoStyle.Render(wrap(i18n.T("details.inactive_note"), w)))
	}
	toggle := i18n.T("disable.action")
	if disabled {
		toggle = i18n.T("enable_rule.action")
	}
	bs := []string{
		zone.Mark(m.id("dt:toggle"), btnNeutral.Render(toggle+" Space")),
		zone.Mark(m.id("dt:delete"), btnDanger.Render(i18n.T("rules.delete")+" Del")),
	}
	if !disabled && r.Num > 0 {
		bs = append(bs, zone.Mark(m.id("dt:insert"), btnNeutral.Render(i18n.T("details.insert_short")+" i")))
	}
	bs = append(bs, zone.Mark(m.id("dt:close"), ui.Button.Render(i18n.T("dialog.close"))))
	rows = append(rows, "", buttons(w, bs...))
	return zone.Mark(m.id("dt:box"), dialogBox.Render(strings.Join(rows, "\n")))
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ---------- docker ----------

func (m Model) dockerView() string {
	w := m.dialogW(72)
	rows := []string{
		lipgloss.NewStyle().Bold(true).Foreground(ui.Warn).Render(ui.Truncate("⚠ "+i18n.T("docker.title"), w)), "",
		wrap(i18n.T("docker.explain"), w), "",
	}
	nameW := min(24, w/3)
	limit := max(m.layoutH()-14, 1)
	for k, p := range m.docker {
		if k >= limit && len(m.docker) > limit+1 {
			rows = append(rows, infoStyle.Render(i18n.N("docker.more", len(m.docker)-k)))
			break
		}
		host := p.HostIP
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		line := valueStyle.Render(cell(p.Container, nameW)) + " " +
			warnText.Render(ui.Truncate(ui.Sanitize(host+":"+p.HostPort+" → "+p.Target), max(w-nameW-1, 1)))
		rows = append(rows, line)
	}
	rows = append(rows, "", infoStyle.Render(wrap(i18n.T("docker.fix"), w)),
		"", buttons(w, zone.Mark(m.id("docker:close"), ui.Button.Render(i18n.T("dialog.close")))))
	return zone.Mark(m.id("docker:box"), warnBox.Render(strings.Join(rows, "\n")))
}

// ---------- help ----------

func helpLines() [][2]string {
	return [][2]string{
		{"↑ ↓  PgUp PgDn  Home End", i18n.T("help.move")},
		{"Enter / " + i18n.T("help.double_click"), i18n.T("help.details")},
		{"n  Ins", i18n.T("help.new")},
		{"i", i18n.T("help.insert")},
		{"Del  d", i18n.T("help.delete")},
		{i18n.T("help.space"), i18n.T("help.toggle_rule")},
		{"e", i18n.T("help.toggle")},
		{"r  F5", i18n.T("help.reload")},
		{"p", i18n.T("help.docker")},
		{"Tab  1  2", i18n.T("help.tabs")},
		{"F10", i18n.T("help.app_menu")},
		{"Ctrl+E  Ctrl+O", i18n.T("help.transfer")},
		{"f  l  a  b  L", i18n.T("help.logs")},
		{i18n.T("help.right_click"), i18n.T("help.menu")},
		{"F2", i18n.T("help.settings")},
		{"u", i18n.T("help.update")},
		{"Esc", i18n.T("help.cancel")},
		{"F1  ?", i18n.T("help.help")},
		{"q  Ctrl+C", i18n.T("help.quit")},
	}
}

func (m Model) helpView() string {
	w := m.dialogW(64)
	kw := 0
	lines := helpLines()
	for _, l := range lines {
		kw = max(kw, lipgloss.Width(l[0]))
	}
	kw = min(kw, w/2)
	// fixed rows: borders (2), title + blank, blank + button
	avail := m.layoutH() - 6
	note := []string{"", infoStyle.Render(wrap(i18n.T("help.ssh_guard"), w))}
	if len(lines)+lipgloss.Height(note[1])+1 > avail {
		note = nil // short terminal: the shortcuts matter more
	}
	if len(lines) > avail {
		lines = lines[:max(avail, 1)]
	}
	rows := []string{dialogTitle.Render(ui.Truncate(i18n.T("help.title", "app", appName), w)), ""}
	for _, l := range lines {
		rows = append(rows, keyStyle.Render(cell(l[0], kw))+"  "+ui.Truncate(l[1], max(w-kw-2, 1)))
	}
	rows = append(rows, note...)
	rows = append(rows, "", buttons(w, zone.Mark(m.id("help:close"), ui.Button.Render(i18n.T("dialog.close")))+" "+infoStyle.Render("Esc")))
	return zone.Mark(m.id("help:box"), dialogBox.Render(strings.Join(rows, "\n")))
}
