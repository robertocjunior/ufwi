package rules

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ufw"
	"github.com/robertocjunior/ufwi/internal/ui"
)

// Choice values of the rule form.
var (
	actions    = []string{"allow", "deny", "reject", "limit"}
	directions = []string{"in", "out"}
	protos     = []string{"tcp", "udp", "any"}
)

// Rule form fields, in focus order; the buttons follow them.
const (
	fAction = iota
	fDirection
	fPort
	fProto
	fFrom
	fTo
	fComment
	fAdd
	fCancel
	numFormFocus
)

// maxField bounds every text field (in characters).
var maxField = map[int]int{fPort: 48, fFrom: 50, fTo: 50, fComment: ufw.MaxCommentLen}

// ruleForm is the "new rule" dialog.
type ruleForm struct {
	action, direction, proto int // indexes into the choice lists
	text                     map[int]string
	position                 int // 0 = append; N = insert at N
	focus                    int
	err                      string
}

func (f ruleForm) clone() ruleForm {
	t := make(map[int]string, len(f.text))
	for k, v := range f.text {
		t[k] = v
	}
	f.text = t
	return f
}

func (f ruleForm) rule() ufw.NewRule {
	return ufw.NewRule{
		Action:    actions[f.action],
		Direction: directions[f.direction],
		Port:      f.text[fPort],
		Proto:     protos[f.proto],
		From:      f.text[fFrom],
		To:        f.text[fTo],
		Comment:   f.text[fComment],
		Position:  f.position,
	}
}

func (m Model) openForm(position int) Model {
	m.form = &ruleForm{
		text:     map[int]string{fFrom: "any", fTo: "any"},
		position: position,
		focus:    fPort,
	}
	return m
}

// openInsert opens the form to insert a rule above rule i (active firewall).
func (m Model) openInsert(i int) (Model, tea.Cmd) {
	rules := m.rules()
	if i < 0 || i >= len(rules) || rules[i].Num == 0 {
		return m.setMsg(i18n.T("form.insert_inactive"), false), nil
	}
	return m.openForm(rules[i].Num), nil
}

// presets fill the form with common rules.
func (m Model) applyPreset(name string) Model {
	f := m.form.clone()
	switch name {
	case "ssh":
		port := "22"
		if len(m.ssh.Ports) > 0 {
			port = strconv.Itoa(m.ssh.Ports[0])
		}
		f.action, f.direction, f.proto = 0, 0, 0
		f.text[fPort], f.text[fComment] = port, "ssh"
	case "web":
		f.action, f.direction, f.proto = 0, 0, 0
		f.text[fPort], f.text[fComment] = "80,443", "web"
	case "myip":
		if m.ssh.Client.IsValid() {
			f.text[fFrom] = m.ssh.Client.String()
		}
	}
	f.err = ""
	m.form = &f
	return m
}

func (m Model) submitForm() (Model, tea.Cmd) {
	f := *m.form
	r := f.rule()
	if err := r.Validate(); err != nil {
		f.err = errText(err)
		m.form = &f
		return m, nil
	}
	m.form = nil
	return m.submitRule(r)
}

func cycle(i, d, n int) int { return ((i+d)%n + n) % n }

func (m Model) formKey(k tea.KeyMsg) (Model, tea.Cmd) {
	f := m.form.clone()
	switch k.String() {
	case "esc":
		m.form = nil
		return m, nil
	case "ctrl+s":
		m.form = &f
		return m.submitForm()
	case "alt+1":
		return m.applyPreset("ssh"), nil
	case "alt+2":
		return m.applyPreset("web"), nil
	case "alt+3":
		return m.applyPreset("myip"), nil
	case "up", "shift+tab":
		f.focus = cycle(f.focus, -1, numFormFocus)
	case "down", "tab":
		f.focus = cycle(f.focus, 1, numFormFocus)
	case "enter":
		switch f.focus {
		case fCancel:
			m.form = nil
			return m, nil
		case fAdd:
			m.form = &f
			return m.submitForm()
		default:
			f.focus = cycle(f.focus, 1, numFormFocus)
		}
	case "left", "right", " ":
		d := 1
		if k.String() == "left" {
			d = -1
		}
		switch f.focus {
		case fAction:
			f.action = cycle(f.action, d, len(actions))
		case fDirection:
			f.direction = cycle(f.direction, d, len(directions))
		case fProto:
			f.proto = cycle(f.proto, d, len(protos))
		case fAdd, fCancel:
			if k.String() != " " {
				if f.focus == fAdd {
					f.focus = fCancel
				} else {
					f.focus = fAdd
				}
			} else if f.focus == fAdd {
				m.form = &f
				return m.submitForm()
			} else {
				m.form = nil
				return m, nil
			}
		default:
			if k.String() == " " {
				f.text[f.focus] = appendText(f.text[f.focus], " ", maxField[f.focus])
			}
		}
	case "backspace":
		if _, ok := maxField[f.focus]; ok {
			f.text[f.focus] = dropLast(f.text[f.focus])
		}
	case "ctrl+u":
		if _, ok := maxField[f.focus]; ok {
			f.text[f.focus] = ""
		}
	default:
		if k.Type == tea.KeyRunes {
			if lim, ok := maxField[f.focus]; ok {
				f.text[f.focus] = appendText(f.text[f.focus], string(k.Runes), lim)
			}
		}
	}
	f.err = ""
	m.form = &f
	return m, nil
}

// appendText adds printable runes of add to s, up to lim characters.
func appendText(s, add string, lim int) string {
	n := utf8.RuneCountInString(s)
	var b strings.Builder
	b.WriteString(s)
	for _, r := range add {
		if n >= lim {
			break
		}
		if r == '\n' || r == '\r' || r == '\t' || !unicode.IsPrint(r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func dropLast(s string) string {
	if s == "" {
		return s
	}
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}

func (m Model) formFieldID(i int) string { return m.prefix + "ff:" + strconv.Itoa(i) }

func (m Model) formMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if !isClick(e) {
		return m, nil
	}
	for _, p := range []string{"ssh", "web", "myip"} {
		if inZone(m.id("fp:"+p), e) {
			return m.applyPreset(p), nil
		}
	}
	for i := 0; i < numFormFocus; i++ {
		if !inZone(m.formFieldID(i), e) {
			continue
		}
		f := m.form.clone()
		f.focus, f.err = i, ""
		switch i {
		case fAction:
			f.action = cycle(f.action, 1, len(actions))
		case fDirection:
			f.direction = cycle(f.direction, 1, len(directions))
		case fProto:
			f.proto = cycle(f.proto, 1, len(protos))
		case fAdd:
			m.form = &f
			return m.submitForm()
		case fCancel:
			m.form = nil
			return m, nil
		}
		m.form = &f
		return m, nil
	}
	return m, nil
}

// choiceView renders "‹ value ›" for choice fields.
func choiceView(value string, focused bool, w int) string {
	s := "‹ " + value + " ›"
	if focused {
		return inputStyle.Render(padRight(s, w))
	}
	return inputIdle.Render(padRight(s, w))
}

// textView renders a text field with a caret when focused.
func textView(value string, focused bool, w int) string {
	v := ui.Sanitize(value)
	if focused {
		// show the end of long values, where the caret is
		rs := []rune(v)
		for lipgloss.Width(string(rs))+1 > w && len(rs) > 0 {
			rs = rs[1:]
		}
		return inputStyle.Render(string(rs)) + caretStyle.Render(" ") + inputStyle.Render(strings.Repeat(" ", max(w-lipgloss.Width(string(rs))-1, 0)))
	}
	return inputIdle.Render(padRight(ui.Truncate(v, w), w))
}

func (m Model) formView() string {
	f := m.form
	w := m.dialogW(62)
	lw := 14
	fw := max(w-lw, 8)
	title := i18n.T("form.title")
	if f.position > 0 {
		title = i18n.T("form.title_insert", "num", f.position)
	}
	rows := []string{dialogTitle.Render(ui.Truncate(title, w)), ""}

	chips := []string{
		zone.Mark(m.id("fp:ssh"), chipStyle.Render(i18n.T("form.preset_ssh"))),
		zone.Mark(m.id("fp:web"), chipStyle.Render(i18n.T("form.preset_web"))),
	}
	if m.ssh.Client.IsValid() {
		chips = append(chips, zone.Mark(m.id("fp:myip"), chipStyle.Render(i18n.T("form.preset_myip"))))
	}
	rows = append(rows, labelStyle.Render(cell(i18n.T("form.presets"), lw))+fit(strings.Join(chips, " "), fw), "")

	line := func(i int, label, control string) string {
		ls := labelStyle
		if f.focus == i {
			ls = lipgloss.NewStyle().Foreground(ui.Accent).Bold(true)
		}
		return ls.Render(cell(label, lw)) + zone.Mark(m.formFieldID(i), control)
	}
	rows = append(rows,
		line(fAction, i18n.T("form.action"), choiceView(i18n.T("form.action_"+actions[f.action]), f.focus == fAction, fw)),
		line(fDirection, i18n.T("form.direction"), choiceView(i18n.T("form.direction_"+directions[f.direction]), f.focus == fDirection, fw)),
		line(fPort, i18n.T("form.port"), textView(f.text[fPort], f.focus == fPort, fw)),
		line(fProto, i18n.T("form.proto"), choiceView(i18n.T("form.proto_"+protos[f.proto]), f.focus == fProto, fw)),
		line(fFrom, i18n.T("form.from"), textView(f.text[fFrom], f.focus == fFrom, fw)),
		line(fTo, i18n.T("form.to"), textView(f.text[fTo], f.focus == fTo, fw)),
		line(fComment, i18n.T("form.comment"), textView(f.text[fComment], f.focus == fComment, fw)),
		"",
	)
	hint := i18n.T("form.hint_" + fieldHint(f.focus))
	rows = append(rows, infoStyle.Render(wrap(hint, w)))
	if f.err != "" {
		rows = append(rows, "", ui.ErrStyle.Render(wrap(f.err, w)))
	}
	addSt, cancelSt := btnNeutral, btnNeutral
	switch f.focus {
	case fAdd:
		addSt = ui.Button
	case fCancel:
		cancelSt = ui.Button
	}
	rows = append(rows, "", buttons(w,
		zone.Mark(m.formFieldID(fAdd), addSt.Render(i18n.T("rules.add")+" Ctrl+S")),
		zone.Mark(m.formFieldID(fCancel), cancelSt.Render(i18n.T("dialog.cancel")))))
	return dialogBox.Render(strings.Join(rows, "\n"))
}

func fieldHint(focus int) string {
	switch focus {
	case fAction:
		return "action"
	case fDirection:
		return "direction"
	case fPort:
		return "port"
	case fProto:
		return "proto"
	case fFrom, fTo:
		return "address"
	case fComment:
		return "comment"
	default:
		return "buttons"
	}
}
