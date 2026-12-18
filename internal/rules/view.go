package rules

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ufw"
	"github.com/robertocjunior/ufwi/internal/ui"
)

const appName = "ufwi"

// toolbar buttons, in display order.
type tool struct {
	id    string
	label string // i18n key
	key   string
}

func (m Model) tools() []tool {
	toggle := "tool.enable"
	if m.st.Active {
		toggle = "tool.disable"
	}
	return []tool{
		{"new", "tool.new", "n"},
		{"toggle", toggle, "e"},
		{"reload", "tool.reload", "r"},
	}
}

func (m Model) id(s string) string          { return m.prefix + s }
func (m Model) toolID(s string) string      { return m.prefix + "tool:" + s }
func (m Model) rowID(i int) string          { return m.prefix + "row:" + strconv.Itoa(i) }
func (m Model) updateBadgeID() string       { return m.prefix + "update" }
func (m Model) dockerBarID() string         { return m.prefix + "docker" }
func inZone(id string, e tea.MouseMsg) bool { return zone.Get(id).InBounds(e) }

func isClick(e tea.MouseMsg) bool {
	return e.Button == tea.MouseButtonLeft && e.Action == tea.MouseActionRelease
}

func isRightClick(e tea.MouseMsg) bool {
	return e.Button == tea.MouseButtonRight && e.Action == tea.MouseActionPress
}

// View implements tea.Model.
func (m Model) View() string {
	W := m.layoutW()
	lines := []string{m.renderTopBar(W), m.renderTabs(W), m.renderToolbar(W)}
	if m.tab == tabLogs {
		lines = append(lines, m.renderLogTable(W)...)
	} else {
		lines = append(lines, m.renderTable(W)...)
	}
	if len(m.docker) > 0 {
		lines = append(lines, m.renderDockerBar(W))
	}
	lines = append(lines, m.renderStatus(W))
	out := strings.Join(lines, "\n")

	if m.pick != nil {
		out = m.overlayCentered(out, m.pickView())
	}
	if m.files != nil {
		out = m.overlayCentered(out, m.filesView())
	}
	switch {
	case m.confirm != nil:
		out = m.overlayCentered(out, m.confirmView())
	case m.form != nil:
		out = m.overlayCentered(out, m.formView())
	case m.menu != nil:
		out = m.overlayMenu(out)
		if m.appMenuOpen() {
			// keep the button clickable: the overlay strips the background zones
			if _, rest, ok := strings.Cut(out, "\n"); ok {
				out = m.renderTopBar(m.layoutW()) + "\n" + rest
			}
		}
	case m.details != nil:
		out = m.overlayCentered(out, m.detailsView())
	case m.dockerOpen:
		out = m.overlayCentered(out, m.dockerView())
	case m.tab == tabLogs && m.logs.details != nil:
		out = m.overlayCentered(out, m.logDetailsView())
	}
	if m.helpOpen {
		out = m.overlayCentered(out, m.helpView())
	}
	if m.width > 0 && m.height > 0 && (m.width < minWidth || m.height < minHeight) {
		out = lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render(out)
	}
	return out
}

// renderTopBar: name, state badge, default policies, update badge.
func (m Model) renderTopBar(W int) string {
	btn := topMenuBtn
	if m.appMenuOpen() {
		btn = topMenuBtnOpen
	}
	left := ui.Title.Render(appName) + " " + zone.Mark(m.appMenuBtnID(), btn.Render(i18n.T("menu.app")+" ▾")) + " "
	switch {
	case !m.loaded && m.loadErr == "":
		left += infoStyle.Render(i18n.T("rules.loading"))
	case !m.loaded:
		left += inactiveBadge.Render(i18n.T("rules.unknown"))
	case m.st.Active:
		left += activeBadge.Render("● " + i18n.T("rules.active"))
	default:
		left += inactiveBadge.Render("○ " + i18n.T("rules.inactive"))
	}
	if m.loaded {
		d := m.st.Default
		pol := []string{
			i18n.T("rules.policy_in", "value", policy(d.Incoming)),
			i18n.T("rules.policy_out", "value", policy(d.Outgoing)),
			i18n.T("rules.policy_routed", "value", policy(d.Routed)),
		}
		if m.st.Logging != "" {
			pol = append(pol, i18n.T("rules.logging", "value", ui.Sanitize(m.st.Logging)))
		}
		left += " " + infoStyle.Render(strings.Join(pol, " · "))
	}
	right := ""
	if m.updateTag != "" {
		right = zone.Mark(m.updateBadgeID(), updateBadge.Render("↑ "+ui.Sanitize(m.updateTag)))
	}
	gap := W - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		// the badge wins over the policies
		left = fit(left, max(W-lipgloss.Width(right)-1, 0))
		gap = max(W-lipgloss.Width(left)-lipgloss.Width(right), 0)
	}
	return fit(left+strings.Repeat(" ", gap)+right, W)
}

func policy(p string) string {
	if p == "" {
		return "?"
	}
	return ui.Sanitize(p)
}

// renderTabs draws the tab bar ("1 Rules  2 Logs").
func (m Model) renderTabs(W int) string {
	names := []string{i18n.T("tab.rules"), i18n.T("tab.logs")}
	parts := make([]string, 0, len(names))
	for i, n := range names {
		label := " " + itoa(i+1) + " " + n + " "
		if i == tabRules && len(m.disabled) > 0 {
			label = " " + itoa(i+1) + " " + n + " (" + i18n.N("tab.disabled_count", len(m.disabled)) + ") "
		}
		st := tabStyle
		if i == m.tab {
			st = tabActive
		}
		parts = append(parts, zone.Mark(m.tabID(i), st.Render(label)))
	}
	return fit(strings.Join(parts, " "), W)
}

func (m Model) tabID(i int) string { return m.prefix + "tab:" + itoa(i) }

func (m Model) currentTools() []tool {
	if m.tab == tabLogs {
		return m.logTools()
	}
	return m.tools()
}

func (m Model) renderToolbar(W int) string {
	parts := make([]string, 0, len(m.currentTools()))
	for _, t := range m.currentTools() {
		label := i18n.T(t.label)
		parts = append(parts, zone.Mark(m.toolID(t.id), toolBtn.Render(label+" "+infoStyle.Inherit(toolBtn).UnsetPadding().Render(t.key))))
	}
	return fit(strings.Join(parts, " "), W)
}

// columns returns the widths of #, To, Action, From and Comment.
func (m Model) columns(W int) (num, to, act, from, com int) {
	num, act = 4, 10
	rest := max(W-num-act-4, 12) // 4 separating spaces
	to = rest * 30 / 100
	from = rest * 30 / 100
	com = rest - to - from
	return
}

func (m Model) renderTable(W int) []string {
	num, to, act, from, com := m.columns(W)
	head := headStyle.Render(cell("#", num) + " " + cell(i18n.T("col.to"), to) + " " + cell(i18n.T("col.action"), act) +
		" " + cell(i18n.T("col.from"), from) + " " + cell(i18n.T("col.comment"), com))
	out := []string{fit(head, W)}
	h := m.rowsH()
	rules := m.rules()
	for slot := 0; slot < h; slot++ {
		i := m.offset + slot
		if d, _, ok := m.disabledAt(i); ok {
			out = append(out, zone.Mark(m.rowID(i), m.renderDisabledRow(i, d, W, num, to, act, from, com)))
			continue
		}
		if i >= len(rules) {
			line := ""
			if slot == 0 {
				line = m.emptyText(W)
			}
			out = append(out, padRight(line, W))
			continue
		}
		out = append(out, zone.Mark(m.rowID(i), m.renderRow(i, rules[i], W, num, to, act, from, com)))
	}
	return out
}

func (m Model) emptyText(W int) string {
	switch {
	case m.loadErr != "":
		return ui.ErrStyle.Render(ui.Truncate(" "+m.loadErr, W))
	case !m.loaded:
		return infoStyle.Render(ui.Truncate(" "+i18n.T("rules.loading"), W))
	default:
		return infoStyle.Render(ui.Truncate(" "+i18n.T("rules.empty"), W))
	}
}

// renderDisabledRow draws a disabled rule: dimmed and struck through.
func (m Model) renderDisabledRow(i int, d config.DisabledRule, W, num, to, act, from, com int) string {
	action := d.Action
	if d.Direction != "" {
		action += " " + d.Direction
	}
	comment := i18n.T("rules.off_tag")
	if d.Comment != "" {
		comment += " · " + d.Comment
	}
	plain := cell("off", num) + " " + cell(d.To, to) + " " + cell(action, act) + " " + cell(d.From, from) + " " + cell(comment, com)
	if i == m.cursor {
		return ui.Selected.Faint(true).Render(padRight(plain, W))
	}
	return offStyle.Render(padRight(fit(plain, W), W))
}

func (m Model) renderRow(i int, r ufw.Rule, W, num, to, act, from, com int) string {
	n := "·"
	if r.Num > 0 {
		n = strconv.Itoa(r.Num)
	}
	action := r.Action
	if r.Direction != "" {
		action += " " + r.Direction
	}
	if i == m.cursor {
		plain := cell(n, num) + " " + cell(r.To, to) + " " + cell(action, act) + " " + cell(r.From, from) + " " + cell(r.Comment, com)
		return ui.Selected.Render(padRight(plain, W))
	}
	base := lipgloss.NewStyle()
	if r.V6 {
		base = v6Style
	}
	line := infoStyle.Render(cell(n, num)) + " " + base.Render(cell(r.To, to)) + " " +
		actionStyle(r.Action).Render(cell(action, act)) + " " + base.Render(cell(r.From, from)) + " " +
		infoStyle.Render(cell(r.Comment, com))
	return padRight(fit(line, W), W)
}

func (m Model) renderDockerBar(W int) string {
	text := " ⚠ " + i18n.N("docker.bar", len(m.docker))
	return zone.Mark(m.dockerBarID(), dockerBar.Render(padRight(ui.Truncate(text, W), W)))
}

func (m Model) renderStatus(W int) string {
	count := i18n.N("rules.count", len(m.rules()))
	if len(m.disabled) > 0 {
		count += " · " + i18n.N("rules.disabled_count", len(m.disabled))
	}
	if m.tab == tabLogs {
		count = i18n.N("logs.count", len(m.logs.visible()))
		if src := m.logSourceText(); src != "" {
			count += " · " + src
		}
	}
	right := infoStyle.Render(count)
	var left string
	switch {
	case m.busy != "":
		left = warnText.Render("⏳ " + m.busy + "  " + i18n.T("rules.esc_cancel"))
	case m.msg != "":
		st := infoStyle
		if m.msgErr {
			st = ui.ErrStyle
		}
		left = st.Render(ui.Sanitize(m.msg))
	case m.tab == tabLogs:
		left = infoStyle.Render(i18n.T("logs.hints"))
	default:
		left = infoStyle.Render(i18n.T("rules.hints"))
	}
	avail := max(W-lipgloss.Width(right)-1, 1)
	left = fit(" "+left, avail)
	return left + strings.Repeat(" ", max(W-lipgloss.Width(left)-lipgloss.Width(right), 0)) + right
}

// ---------- mouse ----------

func (m Model) handleMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	switch {
	case m.helpOpen:
		if isClick(e) && (inZone(m.id("help:close"), e) || !inZone(m.id("help:box"), e)) {
			m.helpOpen = false
		}
		return m, nil
	case m.confirm != nil:
		return m.confirmMouse(e)
	case m.files != nil:
		return m.filesMouse(e)
	case m.pick != nil:
		return m.pickMouse(e)
	case m.form != nil:
		return m.formMouse(e)
	case m.menu != nil:
		if m.appMenuOpen() && isClick(e) && inZone(m.appMenuBtnID(), e) {
			m.menu = nil // the button closes its own dropdown
			return m, nil
		}
		return m.menuMouse(e)
	case m.details != nil:
		return m.detailsMouse(e)
	case m.dockerOpen:
		if isClick(e) && (inZone(m.id("docker:close"), e) || !inZone(m.id("docker:box"), e)) {
			m.dockerOpen = false
		}
		return m, nil
	case m.tab == tabLogs && m.logs.details != nil:
		return m.logsMouse(e)
	}

	if isClick(e) {
		if inZone(m.appMenuBtnID(), e) {
			return m.openAppMenu(), nil
		}
		for i := 0; i < numTabs; i++ {
			if inZone(m.tabID(i), e) {
				return m.setTab(i)
			}
		}
		for _, t := range m.currentTools() {
			if inZone(m.toolID(t.id), e) {
				return m.runTool(t.id)
			}
		}
		if m.updateTag != "" && inZone(m.updateBadgeID(), e) {
			return m, func() tea.Msg { return OpenUpdaterMsg{UseCached: true} }
		}
		if len(m.docker) > 0 && inZone(m.dockerBarID(), e) {
			m.dockerOpen = true
			return m, nil
		}
	}
	if m.tab == tabLogs {
		return m.logsMouse(e)
	}

	if e.Action == tea.MouseActionPress {
		switch e.Button {
		case tea.MouseButtonWheelUp:
			m.cursor -= 3
			return m.clamp(), nil
		case tea.MouseButtonWheelDown:
			m.cursor += 3
			return m.clamp(), nil
		}
	}

	if isRightClick(e) {
		if i, ok := m.rowAt(e); ok {
			m.cursor = i
			return m.openMenu(e.X, e.Y, i), nil
		}
		return m, nil
	}
	if !isClick(e) {
		return m, nil
	}
	if i, ok := m.rowAt(e); ok {
		t := now()
		double := i == m.lastClickRow && t.Sub(m.lastClick).Milliseconds() <= int64(doubleClickMs())
		m.cursor, m.lastClick, m.lastClickRow = i, t, i
		if double {
			m.lastClickRow = -1
			d := i
			m.details = &d
		}
		return m.clamp(), nil
	}
	return m, nil
}

func (m Model) rowAt(e tea.MouseMsg) (int, bool) {
	end := min(m.offset+m.rowsH(), m.nRows())
	for i := m.offset; i < end; i++ {
		if inZone(m.rowID(i), e) {
			return i, true
		}
	}
	return 0, false
}

func (m Model) runTool(id string) (Model, tea.Cmd) {
	switch id {
	case "new":
		return m.openForm(0), nil
	case "toggle":
		return m.askToggle()
	case "reload":
		m.msg = ""
		return m.reload()
	case "lfilter":
		m.logs.filter = (m.logs.filter + 1) % numFilters
		m.logs.cursor, m.logs.offset = 0, 0
		return m, nil
	case "llive":
		return m.toggleLive()
	case "lreload":
		return m.loadLogs()
	case "llogging":
		return m.logsKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("L")})
	}
	return m, nil
}

func doubleClickMs() int { return config.Get().DoubleClickMs }

// ruleLine is a one-line, sanitized description of r.
func ruleLine(r ufw.Rule) string {
	return ui.Sanitize(r.Text())
}
