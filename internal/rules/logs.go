package rules

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ufw"
	"github.com/robertocjunior/ufwi/internal/ui"
)

// Tabs of the main screen.
const (
	tabRules = iota
	tabLogs
	numTabs
)

// Log filters.
const (
	filterAll = iota
	filterBlock
	filterAllow
	numFilters
)

// liveEvery is the refresh interval of the live log view.
const liveEvery = 3 * time.Second

type (
	logsMsg struct {
		id      int
		entries []ufw.LogEntry
		source  string
		err     error
	}
	liveTickMsg struct{ id int }
)

// logState is the Logs tab.
type logState struct {
	entries        []ufw.LogEntry
	source         string
	err            string
	loaded         bool
	loading        bool
	loadID         int
	filter         int
	live           bool
	liveID         int
	cursor, offset int
	details        *int // index into visible()
}

// visible returns the entries that pass the filter.
func (l logState) visible() []ufw.LogEntry {
	if l.filter == filterAll {
		return l.entries
	}
	out := make([]ufw.LogEntry, 0, len(l.entries))
	for _, e := range l.entries {
		block := strings.Contains(e.Action, "BLOCK")
		if (l.filter == filterBlock) == block {
			out = append(out, e)
		}
	}
	return out
}

func (m Model) loadLogs() (Model, tea.Cmd) {
	m.logs.loadID++
	m.logs.loading = true
	id, b := m.logs.loadID, m.backend
	return m, func() tea.Msg {
		es, src, err := b.Logs(context.Background())
		return logsMsg{id: id, entries: es, source: src, err: err}
	}
}

func liveTick(id int) tea.Cmd {
	return tea.Tick(liveEvery, func(time.Time) tea.Msg { return liveTickMsg{id: id} })
}

func (m Model) setTab(t int) (Model, tea.Cmd) {
	if t < 0 || t >= numTabs || t == m.tab {
		return m, nil
	}
	m.tab, m.menu = t, nil
	if t == tabLogs && !m.logs.loaded && !m.logs.loading {
		return m.loadLogs()
	}
	return m, nil
}

func (m Model) logsClamp() Model {
	n := len(m.logs.visible())
	l := m.logs
	l.cursor = min(max(l.cursor, 0), max(n-1, 0))
	h := m.rowsH()
	if l.offset > l.cursor {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+h {
		l.offset = l.cursor - h + 1
	}
	l.offset = min(max(l.offset, 0), max(n-h, 0))
	m.logs = l
	return m
}

// ruleFromLog opens the new rule form filled from a log entry: allow opens
// the destination port to the source; deny blocks the source entirely.
func (m Model) ruleFromLog(e ufw.LogEntry, allow bool) Model {
	m = m.openForm(0)
	f := m.form.clone()
	if allow {
		f.action = 0
		f.text[fPort] = e.DPort
		switch strings.ToLower(e.Proto) {
		case "udp":
			f.proto = 1
		case "tcp":
			f.proto = 0
		default:
			f.proto = 2
		}
	} else {
		f.action = 1 // deny
		f.proto = 2
		f.text[fPort] = ""
	}
	if e.Src != "" {
		f.text[fFrom] = e.Src
	}
	m.form = &f
	return m
}

func (m Model) logsKey(k tea.KeyMsg) (Model, tea.Cmd) {
	l := m.logs
	vis := l.visible()
	if l.details != nil {
		i := *l.details
		switch k.String() {
		case "esc", "enter", "q":
			l.details = nil
			m.logs = l
		case "a":
			l.details = nil
			m.logs = l
			if i < len(vis) {
				return m.ruleFromLog(vis[i], true), nil
			}
		case "b":
			l.details = nil
			m.logs = l
			if i < len(vis) {
				return m.ruleFromLog(vis[i], false), nil
			}
		}
		return m, nil
	}
	switch k.String() {
	case "up", "k":
		l.cursor--
	case "down", "j":
		l.cursor++
	case "pgup":
		l.cursor -= m.rowsH()
	case "pgdown":
		l.cursor += m.rowsH()
	case "home", "g":
		l.cursor = 0
	case "end", "G":
		l.cursor = len(vis) - 1
	case "enter":
		if len(vis) > 0 {
			i := min(l.cursor, len(vis)-1)
			l.details = &i
		}
	case "f":
		l.filter = (l.filter + 1) % numFilters
		l.cursor, l.offset = 0, 0
	case "l":
		return m.toggleLive()
	case "r", "f5":
		m.logs = l
		return m.loadLogs()
	case "a", "b":
		if len(vis) > 0 {
			m.logs = l
			return m.ruleFromLog(vis[min(l.cursor, len(vis)-1)], k.String() == "a"), nil
		}
	case "L":
		if m.loaded && (m.st.Logging == "" || strings.HasPrefix(m.st.Logging, "off")) {
			b := m.backend
			return m.runOp(i18n.T("logs.enabling"), func(ctx context.Context) (string, error) {
				return b.SetLogging(ctx, "low")
			})
		}
	}
	m.logs = l
	return m.logsClamp(), nil
}

func (m Model) toggleLive() (Model, tea.Cmd) {
	m.logs.live = !m.logs.live
	m.logs.liveID++
	if m.logs.live {
		return m, liveTick(m.logs.liveID)
	}
	return m, nil
}

// ---------- view ----------

func (m Model) logTools() []tool {
	filters := []string{"logs.filter_all", "logs.filter_block", "logs.filter_allow"}
	live := "logs.live_off"
	if m.logs.live {
		live = "logs.live_on"
	}
	ts := []tool{
		{"lfilter", filters[m.logs.filter], "f"},
		{"llive", live, "l"},
		{"lreload", "tool.reload", "r"},
	}
	if m.loaded && (m.st.Logging == "" || strings.HasPrefix(m.st.Logging, "off")) {
		ts = append(ts, tool{"llogging", "logs.enable_logging", "L"})
	}
	return append(ts, tool{"settings", "tool.settings", "F2"}, tool{"help", "tool.help", "F1"}, tool{"quit", "tool.quit", "q"})
}

func (m Model) logColumns(W int) (t, act, iface, src, dst, proto int) {
	act, iface, proto = 12, 8, 5
	rest := max(W-act-iface-proto-5, 24)
	t = min(25, rest/3)
	src = (rest - t) / 2
	dst = rest - t - src
	return
}

func (m Model) renderLogTable(W int) []string {
	t, act, iface, src, dst, proto := m.logColumns(W)
	head := headStyle.Render(cell(i18n.T("logs.col_time"), t) + " " + cell(i18n.T("logs.col_action"), act) + " " +
		cell(i18n.T("logs.col_iface"), iface) + " " + cell(i18n.T("logs.col_src"), src) + " " +
		cell(i18n.T("logs.col_dst"), dst) + " " + cell(i18n.T("logs.col_proto"), proto))
	out := []string{fit(head, W)}
	vis := m.logs.visible()
	h := m.rowsH()
	for slot := 0; slot < h; slot++ {
		i := m.logs.offset + slot
		if i >= len(vis) {
			line := ""
			if slot == 0 {
				line = m.logsEmptyText(W)
			}
			out = append(out, padRight(line, W))
			continue
		}
		e := vis[i]
		ifc := e.In
		if ifc == "" {
			ifc = e.Out
		}
		s := hostPort(e.Src, e.SPort)
		d := hostPort(e.Dst, e.DPort)
		var line string
		if i == m.logs.cursor {
			line = ui.Selected.Render(padRight(cell(e.Time, t)+" "+cell(e.Action, act)+" "+cell(ifc, iface)+" "+
				cell(s, src)+" "+cell(d, dst)+" "+cell(e.Proto, proto), W))
		} else {
			st := denyStyle
			switch {
			case strings.Contains(e.Action, "ALLOW"):
				st = allowStyle
			case strings.Contains(e.Action, "AUDIT"):
				st = infoStyle
			}
			line = padRight(fit(infoStyle.Render(cell(e.Time, t))+" "+st.Render(cell(e.Action, act))+" "+
				infoStyle.Render(cell(ifc, iface))+" "+cell(s, src)+" "+cell(d, dst)+" "+infoStyle.Render(cell(e.Proto, proto)), W), W)
		}
		out = append(out, zone.Mark(m.logRowID(i), line))
	}
	return out
}

func hostPort(ip, port string) string {
	if port == "" {
		return ip
	}
	if strings.Contains(ip, ":") {
		return "[" + ip + "]:" + port
	}
	return ip + ":" + port
}

func (m Model) logsEmptyText(W int) string {
	l := m.logs
	var s string
	switch {
	case l.err != "":
		return ui.ErrStyle.Render(ui.Truncate(" "+l.err, W))
	case !l.loaded:
		s = i18n.T("logs.loading")
	case m.loaded && (m.st.Logging == "" || strings.HasPrefix(m.st.Logging, "off")):
		s = i18n.T("logs.logging_off")
	case len(l.entries) == 0:
		s = i18n.T("logs.empty")
	default:
		s = i18n.T("logs.empty_filter")
	}
	return infoStyle.Render(ui.Truncate(" "+s, W))
}

func (m Model) logRowID(i int) string { return m.prefix + "log:" + itoa(i) }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		n--
		b[n] = '-'
	}
	return string(b[n:])
}

func (m Model) logDetailsView() string {
	vis := m.logs.visible()
	i := *m.logs.details
	if i < 0 || i >= len(vis) {
		return ""
	}
	e := vis[i]
	w := m.dialogW(72)
	lw := 14
	field := func(label, value string) string {
		return labelStyle.Render(cell(label, lw)) + valueStyle.Render(ui.Truncate(ui.Sanitize(orDash(value)), max(w-lw, 1)))
	}
	st := denyStyle
	if strings.Contains(e.Action, "ALLOW") {
		st = allowStyle
	}
	rows := []string{
		dialogTitle.Render(ui.Truncate(i18n.T("logs.details_title"), w)), "",
		field(i18n.T("logs.col_time"), e.Time),
		labelStyle.Render(cell(i18n.T("logs.col_action"), lw)) + st.Render(ui.Truncate(ui.Sanitize(e.Action), max(w-lw, 1))),
		field(i18n.T("logs.in"), e.In),
		field(i18n.T("logs.out"), e.Out),
		field(i18n.T("logs.col_src"), hostPort(e.Src, e.SPort)),
		field(i18n.T("logs.col_dst"), hostPort(e.Dst, e.DPort)),
		field(i18n.T("logs.col_proto"), e.Proto),
		"",
		infoStyle.Render(wrap(ui.Sanitize(ui.Truncate(e.Raw, 600)), w)),
		"",
		buttons(w,
			zone.Mark(m.id("ld:allow"), btnNeutral.Render(i18n.T("logs.allow")+" a")),
			zone.Mark(m.id("ld:block"), btnNeutral.Render(i18n.T("logs.block")+" b")),
			zone.Mark(m.id("ld:close"), ui.Button.Render(i18n.T("dialog.close")))),
	}
	return zone.Mark(m.id("ld:box"), dialogBox.Render(strings.Join(rows, "\n")))
}

func (m Model) logsMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	l := m.logs
	vis := l.visible()
	if l.details != nil {
		if !isClick(e) {
			return m, nil
		}
		i := *l.details
		switch {
		case inZone(m.id("ld:allow"), e) && i < len(vis):
			m.logs.details = nil
			return m.ruleFromLog(vis[i], true), nil
		case inZone(m.id("ld:block"), e) && i < len(vis):
			m.logs.details = nil
			return m.ruleFromLog(vis[i], false), nil
		case inZone(m.id("ld:close"), e), !inZone(m.id("ld:box"), e):
			m.logs.details = nil
		}
		return m, nil
	}
	if e.Action == tea.MouseActionPress {
		switch e.Button {
		case tea.MouseButtonWheelUp:
			m.logs.cursor -= 3
			return m.logsClamp(), nil
		case tea.MouseButtonWheelDown:
			m.logs.cursor += 3
			return m.logsClamp(), nil
		}
	}
	if !isClick(e) {
		return m, nil
	}
	end := min(l.offset+m.rowsH(), len(vis))
	for i := l.offset; i < end; i++ {
		if inZone(m.logRowID(i), e) {
			t := now()
			double := i == m.lastClickRow && t.Sub(m.lastClick) <= time.Duration(doubleClickMs())*time.Millisecond
			m.logs.cursor, m.lastClick, m.lastClickRow = i, t, i
			if double {
				m.lastClickRow = -1
				d := i
				m.logs.details = &d
			}
			return m.logsClamp(), nil
		}
	}
	return m, nil
}

// logSourceText describes where the entries came from (status line).
func (m Model) logSourceText() string {
	switch m.logs.source {
	case ufw.SourceFile:
		return i18n.T("logs.source_file", "path", ufw.LogFile)
	case ufw.SourceJournal:
		return i18n.T("logs.source_journal")
	}
	return ""
}
