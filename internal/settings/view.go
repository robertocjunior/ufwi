package settings

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ui"
)

var (
	white       = lipgloss.Color("#FFFFFF")
	btnNeutral  = lipgloss.NewStyle().Foreground(white).Background(lipgloss.Color("#444455")).Padding(0, 1)
	mutedStyle  = lipgloss.NewStyle().Foreground(ui.Muted)
	dividerChar = lipgloss.NewStyle().Foreground(lipgloss.Color("#444455"))
)

// accent is the color of the panel chrome: the accent being edited, so the
// choice is previewed live.
func (m Model) accent() lipgloss.Color {
	if m.picker.open && config.ValidColor(m.picker.selected) {
		return lipgloss.Color(m.picker.selected)
	}
	if config.ValidColor(m.cfg.AccentColor) {
		return lipgloss.Color(m.cfg.AccentColor)
	}
	return ui.Accent
}

// layout describes how the rows of the screen are used.
type layout struct {
	cw           int // content width (inside border and padding)
	rows         int // rows inside the border
	showDividers bool
	showDesc     bool
	showHints    bool
	spacious     bool // add breathing blank lines when screen is tall enough
	bodyH        int  // rows for the scrollable body
}

func (m Model) layout() layout {
	l := layout{cw: max(m.width-4, 1), rows: max(m.height-2, 1)}
	l.showDividers = l.rows >= 13
	l.showDesc = l.rows >= 8
	l.showHints = l.rows >= 6
	l.spacious = l.rows >= 17

	used := 3 // title + tab bar + buttons
	if l.spacious {
		used++ // breathing line between title and tabs
	}
	if l.showDividers {
		used += 2 // divider under tabs + divider above footer
	}
	if l.showDesc {
		used++ // focused field description (or validation error)
	}
	if l.showHints {
		used++ // status / key hints
	}
	l.bodyH = max(l.rows-used, 1)
	return l
}

// bodyLine is one line of the active tab's scrollable body: a field row or a
// blank spacer line.
type bodyLine struct {
	local int // local index in currentTabFields(), or -1 for blank spacer
}

func (m Model) bodyLines() []bodyLine {
	idxs := m.currentTabFields()
	if len(idxs) == 0 {
		return nil
	}
	l := m.layout()
	// Use breathing room between rows when all fields + spacers fit in bodyH.
	spaced := l.bodyH >= len(idxs)*2-1
	out := make([]bodyLine, 0, len(idxs)*2)
	if spaced && l.bodyH >= len(idxs)*2+1 {
		out = append(out, bodyLine{local: -1}) // subtle top padding
	}
	for local := range idxs {
		if local > 0 && spaced {
			out = append(out, bodyLine{local: -1})
		}
		out = append(out, bodyLine{local: local})
	}
	return out
}

func (m *Model) clampScroll() {
	n := len(m.bodyLines())
	m.scroll = max(min(m.scroll, n-m.layout().bodyH), 0)
}

func (m *Model) scrollBy(d int) {
	m.scroll += d
	m.clampScroll()
}

// ensureVisible scrolls so that the focused field in the active tab is on screen.
func (m *Model) ensureVisible() {
	idxs := m.currentTabFields()
	if m.focus < 0 || m.focus >= len(idxs) {
		m.clampScroll()
		return
	}
	lines := m.bodyLines()
	pos := -1
	for k, bl := range lines {
		if bl.local == m.focus {
			pos = k
			break
		}
	}
	if pos < 0 {
		m.clampScroll()
		return
	}
	h := m.layout().bodyH
	if pos < m.scroll {
		m.scroll = pos
	}
	if pos >= m.scroll+h {
		m.scroll = pos - h + 1
	}
	m.clampScroll()
}

// visibleLocalFields returns the range of local field indices in the active tab
// currently visible on screen.
func (m Model) visibleLocalFields() (first, last int) {
	lines := m.bodyLines()
	h := m.layout().bodyH
	first, last = len(m.currentTabFields()), -1
	for k := m.scroll; k < len(lines) && k < m.scroll+h; k++ {
		if loc := lines[k].local; loc >= 0 {
			first, last = min(first, loc), max(last, loc)
		}
	}
	return first, last
}

// fit pads or truncates the (possibly styled) s to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if sw := ansi.StringWidth(s); sw > w {
		s = ansi.Truncate(s, w, "…")
	}
	if sw := ansi.StringWidth(s); sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}

// plain truncates unstyled text to w columns.
func plain(s string, w int) string { return ui.Truncate(ui.Sanitize(s), w) }

// View implements tea.Model.
func (m Model) View() string { return zone.Scan(m.render()) }

func (m Model) render() string {
	l := m.layout()
	var lines []string

	lines = append(lines, m.titleLine(l.cw))

	if m.dialog != dialogNone {
		area := l.rows - len(lines)
		lines = append(lines, m.dialogLines(l.cw, area)...)
	} else if m.picker.open {
		area := l.rows - len(lines)
		lines = append(lines, m.colorPickerLines(l.cw, area)...)
	} else {
		if l.spacious {
			lines = append(lines, "")
		}
		lines = append(lines, m.tabsLine(l.cw))
		if l.showDividers {
			lines = append(lines, m.dividerLine(l.cw))
		}

		body := m.bodyLines()
		for k := m.scroll; k < m.scroll+l.bodyH; k++ {
			if k < len(body) {
				lines = append(lines, m.renderBodyLine(body[k], l.cw))
			} else {
				lines = append(lines, "")
			}
		}

		if l.showDividers {
			lines = append(lines, m.dividerLine(l.cw))
		}
		if l.showDesc {
			lines = append(lines, m.descLine(l.cw))
		}
		lines = append(lines, m.buttonsLine(l.cw))
		if l.showHints {
			lines = append(lines, m.statusLine(l.cw))
		}
	}

	if len(lines) > l.rows {
		lines = lines[:l.rows]
	}
	for len(lines) < l.rows {
		lines = append(lines, "")
	}
	for i, s := range lines {
		lines[i] = " " + fit(s, l.cw) + " "
	}
	frame := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.accent())
	out := frame.Render(strings.Join(lines, "\n"))
	if m.width < 4 || m.height < 3 { // too small for a frame
		return strings.Join(lines, "\n")
	}
	return out
}

func (m Model) dividerLine(w int) string {
	return dividerChar.Render(strings.Repeat("─", max(w, 1)))
}

func (m Model) titleLine(w int) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(white).Background(m.accent()).Padding(0, 1).
		Render(plain("ufwi · "+i18n.T("settings.title"), max(w-2, 1)))
	if !m.Dirty() {
		return title
	}
	mod := lipgloss.NewStyle().Foreground(ui.Warn).Bold(true).Render("● " + i18n.T("settings.modified"))
	gap := w - ansi.StringWidth(title) - ansi.StringWidth(mod)
	if gap < 1 {
		return title
	}
	return title + strings.Repeat(" ", gap) + mod
}

// tabsLine renders the clickable multi-tab strip.
func (m Model) tabsLine(w int) string {
	activeStyle := lipgloss.NewStyle().Bold(true).Foreground(white).Background(m.accent()).Padding(0, 1)
	inactiveStyle := lipgloss.NewStyle().Foreground(ui.Muted).Padding(0, 1)
	dotStyle := lipgloss.NewStyle().Foreground(ui.Warn).Bold(true)

	// Measure full labels first to see if we need compact rendering on narrow screens.
	labels := make([]string, len(tabs))
	fullW := 0
	for i, ts := range tabs {
		num := strconv.Itoa(i + 1)
		lbl := num + " " + i18n.T(ts.title)
		if m.tabDirty(ts.id) {
			lbl += " •"
		}
		labels[i] = lbl
		fullW += lipgloss.Width(lbl) + 2 // padding(0,1)
		if i > 0 {
			fullW++ // 1 space gap
		}
	}

	sep := " "
	maxEach := 0
	if fullW > w {
		// Compact mode for narrow terminals: no outer padding on inactive tabs, truncate equally.
		activeStyle = lipgloss.NewStyle().Bold(true).Foreground(white).Background(m.accent())
		inactiveStyle = lipgloss.NewStyle().Foreground(ui.Muted)
		maxEach = max((w-(len(tabs)-1))/len(tabs), 1)
	}

	parts := make([]string, 0, len(tabs))
	for i, ts := range tabs {
		num := strconv.Itoa(i + 1)
		title := i18n.T(ts.title)
		dirty := m.tabDirty(ts.id)

		var rendered string
		if maxEach > 0 {
			// Truncate only the label so the unsaved marker always survives.
			text := num + " " + title
			if dirty && maxEach >= 2 {
				text = plain(text, maxEach-1) + "•"
			} else {
				text = plain(text, maxEach)
			}
			if ts.id == m.activeTab {
				rendered = activeStyle.Render(text)
			} else {
				rendered = inactiveStyle.Render(text)
			}
		} else {
			if ts.id == m.activeTab {
				text := num + " " + title
				if dirty {
					text += " •"
				}
				rendered = activeStyle.Render(text)
			} else {
				content := num + " " + title
				if dirty {
					rendered = inactiveStyle.Render(content) + dotStyle.Render("•")
				} else {
					rendered = inactiveStyle.Render(content)
				}
			}
		}
		parts = append(parts, zone.Mark(m.tabZoneID(ts.id), rendered))
	}
	return strings.Join(parts, sep)
}

func (m Model) renderBodyLine(bl bodyLine, w int) string {
	if bl.local < 0 {
		return ""
	}
	idxs := m.currentTabFields()
	if bl.local >= len(idxs) {
		return ""
	}
	return m.fieldRow(bl.local, idxs[bl.local], w)
}

func (m Model) descLine(w int) string {
	f := m.focusedField()
	if f == nil {
		// When a button is focused, show the config file path cleanly here.
		return mutedStyle.Render("  " + plain(m.configPathText(), max(w-2, 1)))
	}
	if !m.bufValid(*f) {
		return "  " + ui.ErrStyle.Render(plain(m.invalidText(*f), max(w-2, 1)))
	}
	return "  " + mutedStyle.Render(plain(i18n.T("settings."+f.key+"_desc"), max(w-2, 1)))
}

func (m Model) configPathText() string {
	path := m.path
	if path == "" {
		path = i18n.T("cli.no_config_path")
	}
	return i18n.T("settings.file", "path", path)
}

func (m Model) invalidText(f field) string {
	if f.kind == kindColor {
		return i18n.T("settings.invalid_color")
	}
	return i18n.T("settings.invalid_number", "min", f.min, "max", f.max)
}

// fieldRow renders "› Label            control" for local index loc (global gi).
func (m Model) fieldRow(loc, gi, w int) string {
	f := m.fields[gi]
	focused := loc == m.focus
	modified := f.changed(m.cfg, m.saved)

	lw := min(max(w*42/100, 6), 28)
	cw := max(w-2-lw-2, 1)

	marker := "  "
	labelStyle := lipgloss.NewStyle()
	if focused {
		marker = lipgloss.NewStyle().Foreground(m.accent()).Bold(true).Render("›") + " "
		labelStyle = labelStyle.Bold(true).Foreground(m.accent())
	} else if modified {
		marker = lipgloss.NewStyle().Foreground(ui.Warn).Render("•") + " "
	}

	label := labelStyle.Render(fit(plain(i18n.T("settings."+f.key), lw), lw))
	return zone.Mark(m.rowID(gi), marker+label) + "  " + m.control(gi, cw, focused)
}

func (m Model) control(i, w int, focused bool) string {
	f := m.fields[i]
	arrow := mutedStyle
	if focused {
		arrow = lipgloss.NewStyle().Foreground(m.accent()).Bold(true)
	}
	switch f.kind {
	case kindToggle:
		on := *f.b(&m.cfg)
		text, st := "○ "+i18n.T("settings.off"), mutedStyle
		if on {
			text, st = "● "+i18n.T("settings.on"), lipgloss.NewStyle().Foreground(ui.Good)
		}
		if focused {
			st = st.Bold(true)
		}
		return zone.Mark(m.ctlID(i), st.Render(plain(text, w)))

	case kindChoice:
		cur := *f.s(&m.cfg)
		label := cur
		for _, o := range f.opts(cur) {
			if o.value == cur {
				label = o.label
			}
		}
		valStyle := lipgloss.NewStyle()
		if focused {
			valStyle = valStyle.Bold(true).Foreground(white)
		}
		return zone.Mark(m.prevID(i), arrow.Render("‹")) + "  " +
			zone.Mark(m.ctlID(i), valStyle.Render(plain(label, max(w-6, 1)))) + "  " +
			zone.Mark(m.nextID(i), arrow.Render("›"))

	case kindNumber:
		text := m.bufs[f.key]
		if focused {
			text += "▏"
		}
		text += f.unit
		st := lipgloss.NewStyle()
		if !m.bufValid(f) {
			st = ui.ErrStyle
		} else if focused {
			st = st.Bold(true).Foreground(white)
		}
		return zone.Mark(m.prevID(i), arrow.Render("‹")) + "  " +
			zone.Mark(m.ctlID(i), st.Render(plain(text, max(w-6, 1)))) + "  " +
			zone.Mark(m.nextID(i), arrow.Render("›"))

	case kindColor:
		buf := m.bufs[f.key]
		swatch := ui.ErrStyle.Render("×")
		if config.ValidColor(buf) {
			swatch = lipgloss.NewStyle().Foreground(lipgloss.Color(buf)).Render("███")
		}
		st := lipgloss.NewStyle()
		if !config.ValidColor(buf) {
			st = ui.ErrStyle
		} else if focused {
			st = st.Bold(true).Foreground(white)
		}
		text := tail(buf, max(w-5, 1), focused)
		return zone.Mark(m.ctlID(i), st.Render(text)) + " " + zone.Mark(m.swatchID(i), swatch)

	default: // kindText
		buf := m.bufs[f.key]
		if buf == "" && !focused {
			return zone.Mark(m.ctlID(i), mutedStyle.Render(plain(i18n.T("settings.text_empty"), w)))
		}
		st := lipgloss.NewStyle()
		if focused {
			st = st.Foreground(white)
		}
		return zone.Mark(m.ctlID(i), st.Render(tail(buf, w, focused)))
	}
}

// tail shows the end of an edited text (with a cursor when focused) in w columns.
func tail(s string, w int, cursor bool) string {
	s = ui.Sanitize(s)
	if cursor {
		w--
	}
	if w < 1 {
		w = 1
	}
	if lipgloss.Width(s) > w {
		r := []rune(s)
		for len(r) > 0 && lipgloss.Width("…"+string(r)) > w {
			r = r[1:]
		}
		s = "…" + string(r)
	}
	if cursor {
		s += "▏"
	}
	return s
}

func (m Model) buttonsLine(w int) string {
	labels := []string{i18n.T("settings.save"), i18n.T("settings.reset"), i18n.T("settings.cancel")}
	tabLen := len(m.currentTabFields())
	// full labels when they fit (2 columns of padding each, 1 space between)
	each := 0
	for _, l := range labels {
		each = max(each, lipgloss.Width(l))
	}
	total := 0
	for _, l := range labels {
		total += lipgloss.Width(l) + 3
	}
	if total-1 > w {
		each = max((w-2)/3-2, 1)
	}
	var parts []string
	for b, label := range labels {
		st := btnNeutral
		if m.focus == tabLen+b {
			st = ui.Button
		}
		parts = append(parts, zone.Mark(m.buttonID(b), st.Render(plain(label, each))))
	}
	btns := strings.Join(parts, " ")

	// Right-align the config file path on the buttons row when there is comfortable room.
	// Skip it when a button is focused and the description line already shows the path.
	pathInDesc := m.focusedField() == nil && m.layout().showDesc
	if m.path != "" && !pathInDesc {
		avail := w - ansi.StringWidth(btns) - 2
		if avail >= 16 {
			pathStr := mutedStyle.Render(plain(m.path, avail))
			gap := w - ansi.StringWidth(btns) - ansi.StringWidth(pathStr)
			if gap >= 2 {
				return btns + strings.Repeat(" ", gap) + pathStr
			}
		}
	}
	return btns
}

func (m Model) statusLine(w int) string {
	switch {
	case m.msg != "" && m.msgErr:
		return ui.ErrStyle.Render(plain(m.msg, w))
	case m.msg != "":
		return lipgloss.NewStyle().Foreground(ui.Good).Render(plain(m.msg, w))
	}
	return mutedStyle.Render(plain(i18n.T("settings.hints"), w))
}

// dialogLines renders the confirmation dialog centered in w×h.
func (m Model) dialogLines(w, h int) []string {
	title, body := i18n.T("settings.discard_title"), i18n.T("settings.discard_body")
	if m.dialog == dialogReset {
		title, body = i18n.T("settings.reset_title"), i18n.T("settings.reset_body")
	}
	bw := min(w, 56)
	tw := max(bw-4, 1) // border + padding

	yes, no := btnNeutral, btnNeutral
	if m.dialogYes {
		yes = ui.Button
	} else {
		no = ui.Button
	}
	buttons := zone.Mark(m.dialogYesID(), yes.Render(i18n.T("settings.yes"))) + "  " +
		zone.Mark(m.dialogNoID(), no.Render(i18n.T("settings.no")))
	if pad := tw - ansi.StringWidth(buttons); pad > 0 {
		buttons = strings.Repeat(" ", pad) + buttons
	}

	wrapped := strings.Split(lipgloss.NewStyle().Width(tw).Render(body), "\n")
	inner := h - 2 // border
	// title + body + blank + buttons; drop the blank line and then body
	// lines when the screen is short
	blank := inner >= len(wrapped)+3
	maxBody := inner - 2
	if blank {
		maxBody--
	}
	if maxBody < len(wrapped) {
		wrapped = wrapped[:max(maxBody, 0)]
	}
	rows := []string{lipgloss.NewStyle().Bold(true).Foreground(ui.Warn).Render(plain(title, tw))}
	rows = append(rows, wrapped...)
	if blank {
		rows = append(rows, "")
	}
	rows = append(rows, buttons)
	for i, r := range rows {
		rows[i] = fit(r, tw)
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Warn).Padding(0, 1).
		Render(strings.Join(rows, "\n"))

	boxLines := strings.Split(box, "\n")
	left := strings.Repeat(" ", max((w-bw)/2, 0))
	top := max((h-len(boxLines))/2, 0)
	out := make([]string, 0, h)
	for i := 0; i < top; i++ {
		out = append(out, "")
	}
	for _, l := range boxLines {
		out = append(out, left+l)
	}
	return out
}
