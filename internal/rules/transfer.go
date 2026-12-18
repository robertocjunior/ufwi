package rules

import (
	"context"
	"errors"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/rulefile"
	"github.com/robertocjunior/ufwi/internal/ufw"
	"github.com/robertocjunior/ufwi/internal/ui"
)

// hostname and getenv are replaced in tests.
var (
	hostname = os.Hostname
	getenv   = os.Getenv
)

// pickItem is one row of the export/import checklist.
type pickItem struct {
	rule ufw.Rule
	spec []string
	line int   // import: line in the file
	err  error // cannot be exported/imported
	on   bool
}

// pickState is the checklist of rules to export or import.
type pickState struct {
	export         bool
	path           string // import: the file read
	items          []pickItem
	cursor, offset int
}

func (p pickState) clone() pickState {
	p.items = append([]pickItem(nil), p.items...)
	return p
}

func (p pickState) selected() [][]string {
	var out [][]string
	for _, it := range p.items {
		if it.on && it.err == nil {
			out = append(out, it.spec)
		}
	}
	return out
}

func (p pickState) usable() int {
	n := 0
	for _, it := range p.items {
		if it.err == nil {
			n++
		}
	}
	return n
}

// ---------- export ----------

// openExport lists the rules for export. IPv6 copies are left out: the IPv4
// rule is written once and ufw adds both again on import.
func (m Model) openExport() (Model, tea.Cmd) {
	rules := m.rules()
	p := pickState{export: true}
	for i, r := range rules {
		if r.V6 && ufw.Twin(rules, i) >= 0 {
			continue
		}
		spec, err := ufw.SpecFromRule(r)
		p.items = append(p.items, pickItem{rule: r, spec: spec, err: err})
	}
	if len(p.items) == 0 {
		return m.setMsg(i18n.T("transfer.no_rules"), true), nil
	}
	m.menu = nil
	m.pick = &p
	return m, nil
}

func (m Model) exportTo(path string, specs [][]string) (Model, tea.Cmd) {
	write := func(m Model) (Model, tea.Cmd) {
		host, _ := hostname()
		data := rulefile.Format(specs, rulefile.Header(ui.Sanitize(host), now()))
		if err := rulefile.Write(path, data, getenv); err != nil {
			return m.setMsg(i18n.T("transfer.export_failed", "error", errText(err)), true), nil
		}
		return m.setMsg(i18n.N("transfer.exported", len(specs), "path", ui.Sanitize(path)), false), nil
	}
	if _, err := os.Lstat(path); err == nil {
		m.confirm = &confirmState{
			title:    i18n.T("transfer.overwrite_title"),
			body:     []string{i18n.T("transfer.overwrite", "path", ui.Sanitize(path))},
			yesLabel: i18n.T("transfer.overwrite_yes"),
			onYes:    write,
		}
		return m, nil
	}
	return write(m)
}

// ---------- import ----------

func (m Model) openImport() (Model, tea.Cmd) {
	m.menu = nil
	return m.openFileDialog(false, "", func(m Model, path string) (Model, tea.Cmd) {
		return m.readImport(path)
	}, nil), nil
}

func (m Model) readImport(path string) (Model, tea.Cmd) {
	text, err := rulefile.Read(path)
	if err == nil && !isText(text) {
		err = rulefile.ErrNotText
	}
	var lines []rulefile.Line
	if err == nil {
		lines, err = rulefile.Parse(text)
	}
	if err != nil {
		return m.setMsg(i18n.T("transfer.read_failed", "error", errText(err)), true), nil
	}
	if len(lines) == 0 {
		return m.setMsg(i18n.T("transfer.file_empty"), true), nil
	}
	p := pickState{path: path}
	for _, l := range lines {
		it := pickItem{spec: l.Spec, line: l.Num, err: l.Err, rule: l.Rule}
		if l.Err != nil {
			it.rule = ufw.Rule{To: l.Text}
		}
		it.on = l.Err == nil
		p.items = append(p.items, it)
	}
	m.pick = &p
	return m, nil
}

// isText reports whether s looks like a text file (no NUL bytes, valid UTF-8).
func isText(s string) bool {
	return !strings.ContainsRune(s, 0) && strings.ToValidUTF8(s, "\uFFFD") == s
}

// askImport confirms adding the selected rules at the end of the list.
func (m Model) askImport() (Model, tea.Cmd) {
	specs := m.pick.selected()
	if len(specs) == 0 {
		return m, nil
	}
	body := []string{i18n.N("transfer.import_question", len(specs)), ""}
	for i, s := range specs {
		if i == 6 {
			body = append(body, "  "+i18n.N("transfer.more", len(specs)-6))
			break
		}
		body = append(body, "  "+ui.Sanitize(rulefile.FormatSpec(s)))
	}
	body = append(body, "", i18n.T("transfer.import_explain"))
	danger := false
	if m.guardOn() && m.st.Active {
		rules := m.rules()
		after := rules
		for _, s := range specs {
			r := ufw.RuleFromSpec(s)
			r.Spec = nil
			after = ufw.With(after, r, 0)
		}
		if ufw.SSHReachable(rules, m.st.Default, m.ssh) && !ufw.SSHReachable(after, m.st.Default, m.ssh) {
			danger = true
			body = append(body, "", i18n.T("rules.ssh_lockout_add", "ports", m.sshPorts()))
		}
	}
	b := m.backend
	m.confirm = &confirmState{
		title:    i18n.T("transfer.import_title"),
		body:     body,
		danger:   danger,
		yesLabel: i18n.T("transfer.import"),
		onYes: func(m Model) (Model, tea.Cmd) {
			m.pick = nil
			return m.runOp(i18n.T("transfer.importing"), func(ctx context.Context) (string, error) {
				return importRules(ctx, b, specs)
			})
		},
	}
	return m, nil
}

// importRules adds specs in order and reports how many were added, already
// existed or failed. It stops when canceled.
func importRules(ctx context.Context, b Backend, specs [][]string) (string, error) {
	added, skipped, failed := 0, 0, 0
	var firstErr error
	for _, s := range specs {
		if ctx.Err() != nil {
			break
		}
		out, err := b.AddSpec(ctx, s, 0)
		switch {
		case err != nil:
			failed++
			if firstErr == nil {
				firstErr = err
			}
		case strings.Contains(out, "Skipping"):
			skipped++
		default:
			added++
		}
	}
	sum := i18n.T("transfer.imported", "added", added, "skipped", skipped, "failed", failed)
	if firstErr != nil {
		return "", errors.New(sum + " — " + errText(firstErr))
	}
	if ctx.Err() != nil {
		return "", errors.New(sum + " — " + i18n.T("rules.canceled"))
	}
	return sum, nil
}

// ---------- checklist ----------

func (m Model) pickListH() int { return max(m.layoutH()-12, 3) }

func (m Model) pickClamp() Model {
	p := m.pick.clone()
	n := len(p.items)
	p.cursor = min(max(p.cursor, 0), max(n-1, 0))
	h := m.pickListH()
	if p.offset > p.cursor {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+h {
		p.offset = p.cursor - h + 1
	}
	p.offset = min(max(p.offset, 0), max(n-h, 0))
	m.pick = &p
	return m
}

func (m Model) pickToggle(i int) Model {
	p := m.pick.clone()
	if i >= 0 && i < len(p.items) && p.items[i].err == nil {
		p.items[i].on = !p.items[i].on
	}
	m.pick = &p
	return m
}

// pickAll selects every usable rule, or none when all are selected.
func (m Model) pickAll() Model {
	p := m.pick.clone()
	all := len(p.selected()) == p.usable()
	for i := range p.items {
		p.items[i].on = !all && p.items[i].err == nil
	}
	m.pick = &p
	return m
}

func (m Model) pickNext() (Model, tea.Cmd) {
	p := m.pick
	specs := p.selected()
	if len(specs) == 0 {
		return m.setMsg(i18n.T("transfer.none_selected"), true), nil
	}
	if !p.export {
		return m.askImport()
	}
	saved := *p
	back := func(m Model) Model { // Cancel in the file dialog returns to the list
		s := saved
		m.pick = &s
		return m
	}
	m.pick = nil
	return m.openFileDialog(true, rulefile.DefaultName(now()), func(m Model, path string) (Model, tea.Cmd) {
		return m.exportTo(path, specs)
	}, back), nil
}

func (m Model) pickKey(k tea.KeyMsg) (Model, tea.Cmd) {
	p := m.pick.clone()
	switch k.String() {
	case "esc", "q":
		m.pick = nil
		return m, nil
	case "up", "k":
		p.cursor--
	case "down", "j":
		p.cursor++
	case "pgup":
		p.cursor -= m.pickListH()
	case "pgdown":
		p.cursor += m.pickListH()
	case "home", "g":
		p.cursor = 0
	case "end", "G":
		p.cursor = len(p.items) - 1
	case " ", "space", "x":
		m.pick = &p
		return m.pickToggle(p.cursor), nil
	case "a", "ctrl+a":
		m.pick = &p
		return m.pickAll(), nil
	case "enter":
		m.pick = &p
		return m.pickNext()
	}
	m.pick = &p
	return m.pickClamp(), nil
}

func (m Model) pickRowID(i int) string { return m.prefix + "pk:row:" + itoa(i) }

func (m Model) pickMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if e.Action == tea.MouseActionPress {
		p := m.pick.clone()
		switch e.Button {
		case tea.MouseButtonWheelUp:
			p.cursor -= 3
			m.pick = &p
			return m.pickClamp(), nil
		case tea.MouseButtonWheelDown:
			p.cursor += 3
			m.pick = &p
			return m.pickClamp(), nil
		}
	}
	if !isClick(e) {
		return m, nil
	}
	switch {
	case inZone(m.id("pk:next"), e):
		return m.pickNext()
	case inZone(m.id("pk:all"), e):
		return m.pickAll(), nil
	case inZone(m.id("pk:cancel"), e):
		m.pick = nil
		return m, nil
	}
	p := m.pick
	end := min(p.offset+m.pickListH(), len(p.items))
	for i := p.offset; i < end; i++ {
		if inZone(m.pickRowID(i), e) {
			c := p.clone()
			c.cursor = i
			m.pick = &c
			return m.pickToggle(i), nil
		}
	}
	return m, nil
}

func (m Model) pickView() string {
	p := m.pick
	w := min(max(m.layoutW()-6, 30), 110)
	title := i18n.T("transfer.export_title")
	next := i18n.T("transfer.next") + " ›"
	intro := i18n.T("transfer.export_intro")
	if !p.export {
		title = i18n.T("transfer.import_title")
		next = i18n.T("transfer.import")
		intro = i18n.T("transfer.import_intro", "path", ui.Sanitize(p.path))
	}
	rows := []string{dialogTitle.Render(ui.Truncate(title, w)), infoStyle.Render(ui.Truncate(intro, w)), ""}

	chk := 4
	num := 5
	act := 10
	rest := max(w-chk-num-act-4, 20)
	to := rest * 35 / 100
	from := rest * 35 / 100
	com := rest - to - from
	numHead := i18n.T("col.num")
	if !p.export {
		numHead = i18n.T("transfer.col_line")
	}
	rows = append(rows, headStyle.Render(cell("", chk)+cell(numHead, num)+" "+cell(i18n.T("col.to"), to)+" "+
		cell(i18n.T("col.action"), act)+" "+cell(i18n.T("col.from"), from)+" "+cell(i18n.T("col.comment"), com)))
	h := m.pickListH()
	for slot := 0; slot < h; slot++ {
		i := p.offset + slot
		if i >= len(p.items) {
			rows = append(rows, strings.Repeat(" ", w))
			continue
		}
		it := p.items[i]
		box := "[ ]"
		switch {
		case it.err != nil:
			box = "[-]"
		case it.on:
			box = "[x]"
		}
		n := ""
		switch {
		case !p.export:
			n = itoa(it.line)
		case it.rule.Num > 0:
			n = itoa(it.rule.Num)
		}
		r := it.rule
		action := r.Action
		if r.Direction != "" && r.Direction != "IN" {
			action += " " + r.Direction
		}
		var line string
		switch {
		case it.err != nil:
			line = offStyle.Strikethrough(false).Render(padRight(cell(box, chk)+cell(n, num)+" "+cell(r.To, to+act+from+2)+" "+cell(errText(it.err), com), w))
		case i == p.cursor:
			line = ui.Selected.Render(padRight(cell(box, chk)+cell(n, num)+" "+cell(r.To, to)+" "+cell(action, act)+" "+cell(r.From, from)+" "+cell(r.Comment, com), w))
		default:
			bs := infoStyle
			if it.on {
				bs = checkOn
			}
			line = padRight(fit(bs.Render(cell(box, chk))+infoStyle.Render(cell(n, num))+" "+cell(r.To, to)+" "+
				actionStyle(r.Action).Render(cell(action, act))+" "+cell(r.From, from)+" "+infoStyle.Render(cell(r.Comment, com)), w), w)
		}
		if i == p.cursor && it.err != nil {
			line = cursorIdle.Render(ansi.Strip(line))
		}
		rows = append(rows, zone.Mark(m.pickRowID(i), line))
	}
	info := i18n.T("transfer.selected", "n", len(p.selected()), "total", p.usable())
	if bad := len(p.items) - p.usable(); bad > 0 {
		info += " · " + i18n.N("transfer.invalid", bad)
	}
	rows = append(rows, "", infoStyle.Render(ui.Truncate(info, w)), "")
	all := i18n.T("transfer.select_all")
	if p.usable() > 0 && len(p.selected()) == p.usable() {
		all = i18n.T("transfer.select_none")
	}
	left := zone.Mark(m.id("pk:all"), chipStyle.Render(all+" a"))
	nextSt := ui.Button
	if len(p.selected()) == 0 {
		nextSt = btnNeutral
	}
	right := zone.Mark(m.id("pk:next"), nextSt.Render(next)) + "  " + zone.Mark(m.id("pk:cancel"), btnNeutral.Render(i18n.T("dialog.cancel")))
	gap := max(w-lipgloss.Width(left)-lipgloss.Width(right), 1)
	rows = append(rows, left+strings.Repeat(" ", gap)+right)
	return zone.Mark(m.id("pk:box"), dialogBox.Render(strings.Join(rows, "\n")))
}
