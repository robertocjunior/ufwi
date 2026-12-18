// Package settings is the full-screen settings panel opened by `ufwi --config`
// or from the in-app menu.
//
// It edits every field of config.Config, organized in tabs, and writes the
// file with config.Save. It is fully keyboard-driven and mouse-clickable
// (bubblezone). Changing the language or accent color previews them live.
package settings

import (
	"os"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
)

// Buttons at the bottom of the panel, focusable after the last field of the active tab.
const (
	btnSave = iota
	btnReset
	btnCancel
	numButtons
)

type dialogKind int

const (
	dialogNone    dialogKind = iota
	dialogDiscard            // quit with unsaved changes
	dialogReset              // reset to defaults
)

// maxTextLen bounds the text fields (color).
const maxTextLen = 256

// Model is the settings panel.
type Model struct {
	prefix string
	path   string
	fields []field

	cfg   config.Config // values being edited
	saved config.Config // values on disk (to detect unsaved changes)
	bufs  map[string]string

	activeTab tabID
	focus     int // local index in active tab, or len(tabFields)+button
	scroll    int // first visible body line in active tab

	width, height int

	dialog    dialogKind
	dialogYes bool // focused dialog button (false = "No")
	picker    colorPicker

	msg      string
	msgErr   bool
	done     bool
	wasSaved bool
}

// New creates the panel editing cfg, saved to path. loadErr is the error from
// config.Load, if any (shown once in the status line).
func New(path string, cfg config.Config, loadErr error) Model {
	cfg = cfg.Normalize()
	m := Model{
		prefix: zone.NewPrefix(),
		path:   path,
		fields: allFields(),
		cfg:    cfg,
		saved:  cfg,
		width:  80,
		height: 24,
	}
	m.resetBuffers()
	if loadErr != nil {
		m.msg, m.msgErr = i18n.T("settings.load_failed"), true
	}
	return m
}

// Config returns the values being edited.
func (m Model) Config() config.Config { return m.cfg }

// Saved returns the last saved settings (or the initial settings if not saved).
func (m Model) Saved() config.Config { return m.saved }

// Done reports whether the panel requested to close.
func (m Model) Done() bool { return m.done }

// WasSaved reports whether settings were saved during this session.
func (m Model) WasSaved() bool { return m.wasSaved }

// Dirty reports whether there are unsaved changes.
func (m Model) Dirty() bool { return m.cfg != m.saved }

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return nil }

func (m *Model) cloneBufs() map[string]string {
	cp := make(map[string]string, len(m.bufs))
	for k, v := range m.bufs {
		cp[k] = v
	}
	return cp
}

func (m *Model) setBuf(key, val string) {
	m.bufs = m.cloneBufs()
	m.bufs[key] = val
}

func (m *Model) resetBuffers() {
	m.bufs = map[string]string{}
	for _, f := range m.fields {
		switch f.kind {
		case kindNumber:
			m.bufs[f.key] = strconv.Itoa(*f.n(&m.cfg))
		case kindText, kindColor:
			m.bufs[f.key] = *f.s(&m.cfg)
		}
	}
}

// applyLanguage previews the panel in the selected language.
func (m Model) applyLanguage() {
	code := m.cfg.Language
	if code == "auto" {
		code = i18n.Detect(os.Getenv)
	}
	i18n.SetLanguage(code)
}

// tabFieldIndices returns global indices into m.fields belonging to tab t.
func (m Model) tabFieldIndices(t tabID) []int {
	var out []int
	for i, f := range m.fields {
		if f.tab == t {
			out = append(out, i)
		}
	}
	return out
}

// currentTabFields returns global indices into m.fields for the active tab.
func (m Model) currentTabFields() []int {
	return m.tabFieldIndices(m.activeTab)
}

// tabDirty reports whether any field in tab t differs from saved.
func (m Model) tabDirty(t tabID) bool {
	for _, f := range m.fields {
		if f.tab == t && f.changed(m.cfg, m.saved) {
			return true
		}
	}
	return false
}

func (m Model) total() int { return len(m.currentTabFields()) + numButtons }

// focusedFieldIndex returns the global index in m.fields of the focused field,
// or -1 when a button has focus.
func (m Model) focusedFieldIndex() int {
	idxs := m.currentTabFields()
	if m.focus >= 0 && m.focus < len(idxs) {
		return idxs[m.focus]
	}
	return -1
}

// focusedField returns the focused field, or nil when a button has focus.
func (m Model) focusedField() *field {
	if gi := m.focusedFieldIndex(); gi >= 0 {
		return &m.fields[gi]
	}
	return nil
}

// bufValid reports whether the editing buffer of f holds a valid value.
func (m Model) bufValid(f field) bool {
	switch f.kind {
	case kindNumber:
		v, err := strconv.Atoi(m.bufs[f.key])
		return err == nil && v >= f.min && v <= f.max
	case kindColor:
		return config.ValidColor(m.bufs[f.key])
	}
	return true
}

// blur leaves the focused field: invalid buffers return to the last valid
// value.
func (m *Model) blur() {
	f := m.focusedField()
	if f == nil {
		return
	}
	switch f.kind {
	case kindNumber:
		if !m.bufValid(*f) {
			m.setBuf(f.key, strconv.Itoa(*f.n(&m.cfg)))
		}
	case kindColor:
		if !m.bufValid(*f) {
			m.setBuf(f.key, *f.s(&m.cfg))
		} else {
			upper := strings.ToUpper(m.bufs[f.key])
			m.setBuf(f.key, upper)
			*f.s(&m.cfg) = upper
		}
	}
}

func (m *Model) setTab(t tabID) {
	if t < 0 || t >= numTabs || t == m.activeTab {
		return
	}
	m.blur()
	m.activeTab = t
	m.focus = 0
	m.scroll = 0
	m.ensureVisible()
}

func (m *Model) nextTab(d int) {
	n := int(numTabs)
	m.setTab(tabID(((int(m.activeTab)+d)%n + n) % n))
}

func (m *Model) setFocus(i int) {
	if i == m.focus {
		return
	}
	m.blur()
	m.focus = i
	m.ensureVisible()
}

func (m *Model) move(d int) {
	n := m.total()
	m.setFocus(((m.focus+d)%n + n) % n)
}

// focusKey switches to the tab containing key and focuses that field.
func (m *Model) focusKey(key string) bool {
	gi := m.fieldIndex(key)
	if gi < 0 {
		return false
	}
	t := m.fields[gi].tab
	if t != m.activeTab {
		m.setTab(t)
	}
	for local, idx := range m.currentTabFields() {
		if idx == gi {
			m.setFocus(local)
			return true
		}
	}
	return false
}

// ---------- editing ----------

func (m *Model) toggle(f field) {
	p := f.b(&m.cfg)
	*p = !*p
}

func (m *Model) cycle(f field, d int) {
	p := f.s(&m.cfg)
	opts := f.opts(*p)
	i := 0
	for k, o := range opts {
		if o.value == *p {
			i = k
		}
	}
	*p = opts[((i+d)%len(opts)+len(opts))%len(opts)].value
	if f.key == "language" {
		m.applyLanguage()
	}
}

func (m *Model) step(f field, d int) {
	p := f.n(&m.cfg)
	v := *p
	if cur, err := strconv.Atoi(m.bufs[f.key]); err == nil {
		v = cur
	}
	v = min(max(v+d*f.step, f.min), f.max)
	*p = v
	m.setBuf(f.key, strconv.Itoa(v))
}

// editBuffer applies s (typed text) or a backspace/clear to the buffer of f
// and updates the setting when the new value is valid.
func (m *Model) editBuffer(f field, s string, backspace, clear bool) {
	b := m.bufs[f.key]
	switch {
	case clear:
		b = ""
	case backspace:
		if r := []rune(b); len(r) > 0 {
			b = string(r[:len(r)-1])
		}
	default:
		for _, r := range s {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				continue
			}
			if f.kind == kindNumber && (r < '0' || r > '9' || len(b) >= 6) {
				continue
			}
			if len(b) >= maxTextLen || (f.kind == kindColor && len(b) >= 7) {
				break
			}
			b += string(r)
		}
	}
	m.setBuf(f.key, b)
	switch f.kind {
	case kindNumber:
		if m.bufValid(f) {
			*f.n(&m.cfg), _ = strconv.Atoi(b)
		}
	case kindColor:
		if m.bufValid(f) {
			*f.s(&m.cfg) = strings.ToUpper(b)
		}
	case kindText:
		*f.s(&m.cfg) = strings.TrimSpace(b)
	}
}

// ---------- actions ----------

func (m Model) save() (Model, tea.Cmd) {
	if f := m.focusedField(); f != nil && !m.bufValid(*f) {
		m.msg, m.msgErr = m.invalidText(*f), true
		return m, nil
	}
	m.blur()
	if err := config.Save(m.path, m.cfg); err != nil {
		m.msg, m.msgErr = i18n.T("settings.save_failed", "error", err.Error()), true
		return m, nil
	}
	m.saved = m.cfg
	m.wasSaved = true
	m.msg, m.msgErr = i18n.T("settings.saved"), false
	return m.quit() // saving closes the panel
}

func (m Model) quit() (Model, tea.Cmd) {
	if m.cfg.Language != m.saved.Language {
		code := m.saved.Language
		if code == "auto" {
			code = i18n.Detect(os.Getenv)
		}
		i18n.SetLanguage(code)
	}
	m.done = true
	return m, tea.Quit
}

func (m Model) requestQuit() (Model, tea.Cmd) {
	m.blur()
	if !m.Dirty() {
		return m.quit()
	}
	m.dialog, m.dialogYes = dialogDiscard, false
	return m, nil
}

func (m Model) activate(button int) (Model, tea.Cmd) {
	switch button {
	case btnSave:
		return m.save()
	case btnReset:
		m.blur()
		m.dialog, m.dialogYes = dialogReset, false
	case btnCancel:
		return m.requestQuit()
	}
	return m, nil
}

func (m Model) answer(yes bool) (Model, tea.Cmd) {
	d := m.dialog
	m.dialog = dialogNone
	if !yes {
		return m, nil
	}
	switch d {
	case dialogDiscard:
		return m.quit()
	case dialogReset:
		m.cfg = config.Defaults()
		m.resetBuffers()
		m.applyLanguage()
		m.msg, m.msgErr = i18n.T("settings.reset_done"), false
	}
	return m, nil
}

// ---------- update ----------

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ensureVisible()
	case tea.KeyMsg:
		if m.dialog != dialogNone {
			return m.dialogKey(msg)
		}
		if m.picker.open {
			return m.pickerKey(msg)
		}
		return m.handleKey(msg)
	case tea.MouseMsg:
		if m.dialog != dialogNone {
			return m.dialogMouse(msg)
		}
		if m.picker.open {
			return m.pickerMouse(msg)
		}
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m Model) dialogKey(k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "y", "Y", "s", "S":
		return m.answer(true)
	case "n", "N", "esc":
		return m.answer(false)
	case "enter", " ":
		return m.answer(m.dialogYes)
	case "left", "right", "tab", "shift+tab", "h", "l":
		m.dialogYes = !m.dialogYes
	case "ctrl+c":
		return m.quit()
	}
	return m, nil
}

func (m Model) isTextInputFocused() bool {
	f := m.focusedField()
	if f == nil {
		return false
	}
	return f.kind == kindText || f.kind == kindColor || f.kind == kindNumber
}

func (m Model) handleKey(k tea.KeyMsg) (Model, tea.Cmd) {
	s := k.String()
	switch s {
	case "ctrl+s":
		return m.save()
	case "esc", "ctrl+q", "ctrl+c":
		return m.requestQuit()
	case "tab", "ctrl+right":
		m.msg = ""
		m.nextTab(1)
		return m, nil
	case "shift+tab", "ctrl+left":
		m.msg = ""
		m.nextTab(-1)
		return m, nil
	case "alt+1", "alt+2", "alt+3":
		m.msg = ""
		m.setTab(tabID(s[len(s)-1] - '1'))
		return m, nil
	case "up":
		m.move(-1)
		return m, nil
	case "down":
		m.move(1)
		return m, nil
	case "pgup":
		m.scrollBy(-m.layout().bodyH)
		return m, nil
	case "pgdown":
		m.scrollBy(m.layout().bodyH)
		return m, nil
	}

	// Quick 1-3 tab switching when not typing into a text/number/color field.
	if !m.isTextInputFocused() && len(s) == 1 && s[0] >= '1' && s[0] <= '0'+byte(numTabs) {
		m.msg = ""
		m.setTab(tabID(s[0] - '1'))
		return m, nil
	}

	m.msg = ""

	f := m.focusedField()
	if f == nil { // a button has focus
		tabLen := len(m.currentTabFields())
		b := m.focus - tabLen
		switch s {
		case "left":
			m.focus = tabLen + (b+numButtons-1)%numButtons
		case "right":
			m.focus = tabLen + (b+1)%numButtons
		case "enter", " ":
			return m.activate(b)
		}
		return m, nil
	}

	switch f.kind {
	case kindToggle:
		switch s {
		case "left", "right", " ", "enter":
			m.toggle(*f)
		}
	case kindChoice:
		switch s {
		case "left":
			m.cycle(*f, -1)
		case "right", " ", "enter":
			m.cycle(*f, 1)
		}
	case kindNumber:
		switch {
		case s == "left":
			m.step(*f, -1)
		case s == "right":
			m.step(*f, 1)
		case s == "enter":
			m.move(1)
		case k.Type == tea.KeyBackspace:
			m.editBuffer(*f, "", true, false)
		case k.Type == tea.KeyCtrlU:
			m.editBuffer(*f, "", false, true)
		case k.Type == tea.KeyRunes:
			m.editBuffer(*f, string(k.Runes), false, false)
		}
	case kindColor:
		switch {
		case s == "enter":
			m.move(1)
		case k.Type == tea.KeySpace:
			m.openColorPicker(*f)
		case k.Type == tea.KeyBackspace:
			m.editBuffer(*f, "", true, false)
		case k.Type == tea.KeyCtrlU:
			m.editBuffer(*f, "", false, true)
		case k.Type == tea.KeyRunes:
			m.editBuffer(*f, string(k.Runes), false, false)
		}
	case kindText:
		switch {
		case s == "enter":
			m.move(1)
		case k.Type == tea.KeyBackspace:
			m.editBuffer(*f, "", true, false)
		case k.Type == tea.KeyCtrlU:
			m.editBuffer(*f, "", false, true)
		case k.Type == tea.KeySpace:
			m.editBuffer(*f, " ", false, false)
		case k.Type == tea.KeyRunes:
			m.editBuffer(*f, string(k.Runes), false, false)
		}
	}
	return m, nil
}

// ---------- mouse ----------

func isClick(e tea.MouseMsg) bool {
	return e.Button == tea.MouseButtonLeft && e.Action == tea.MouseActionRelease
}

func inZone(id string, e tea.MouseMsg) bool { return zone.Get(id).InBounds(e) }

func (m Model) tabZoneID(t tabID) string  { return m.prefix + "tab:" + strconv.Itoa(int(t)) }
func (m Model) rowID(i int) string        { return m.prefix + "row:" + strconv.Itoa(i) }
func (m Model) ctlID(i int) string        { return m.prefix + "ctl:" + strconv.Itoa(i) }
func (m Model) prevID(i int) string       { return m.prefix + "prev:" + strconv.Itoa(i) }
func (m Model) nextID(i int) string       { return m.prefix + "next:" + strconv.Itoa(i) }
func (m Model) buttonID(b int) string     { return m.prefix + "btn:" + strconv.Itoa(b) }
func (m Model) dialogYesID() string       { return m.prefix + "dlg:yes" }
func (m Model) dialogNoID() string        { return m.prefix + "dlg:no" }
func (m Model) fieldIndex(key string) int { return fieldIndex(m.fields, key) }

func fieldIndex(fields []field, key string) int {
	for i, f := range fields {
		if f.key == key {
			return i
		}
	}
	return -1
}

func (m Model) dialogMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if !isClick(e) {
		return m, nil
	}
	switch {
	case inZone(m.dialogYesID(), e):
		return m.answer(true)
	case inZone(m.dialogNoID(), e):
		return m.answer(false)
	}
	return m, nil
}

func (m Model) handleMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	switch e.Button {
	case tea.MouseButtonWheelUp:
		m.scrollBy(-3)
		return m, nil
	case tea.MouseButtonWheelDown:
		m.scrollBy(3)
		return m, nil
	}
	if !isClick(e) {
		return m, nil
	}
	for _, ts := range tabs {
		if inZone(m.tabZoneID(ts.id), e) {
			m.msg = ""
			m.setTab(ts.id)
			return m, nil
		}
	}
	tabFields := m.currentTabFields()
	for b := 0; b < numButtons; b++ {
		if inZone(m.buttonID(b), e) {
			m.setFocus(len(tabFields) + b)
			return m.activate(b)
		}
	}
	// Only rows on screen in the active tab: zones of scrolled-away rows may be stale.
	first, last := m.visibleLocalFields()
	for local := first; local <= last; local++ {
		gi := tabFields[local]
		f := m.fields[gi]
		switch {
		case inZone(m.prevID(gi), e):
			m.setFocus(local)
			if f.kind == kindNumber {
				m.step(f, -1)
			} else {
				m.cycle(f, -1)
			}
		case inZone(m.nextID(gi), e):
			m.setFocus(local)
			if f.kind == kindNumber {
				m.step(f, 1)
			} else {
				m.cycle(f, 1)
			}
		case inZone(m.swatchID(gi), e):
			m.setFocus(local)
			m.openColorPicker(f)
		case inZone(m.ctlID(gi), e):
			m.setFocus(local)
			switch f.kind {
			case kindToggle:
				m.toggle(f)
			case kindChoice:
				m.cycle(f, 1)
			}
		case inZone(m.rowID(gi), e):
			m.setFocus(local)
		default:
			continue
		}
		m.msg = ""
		return m, nil
	}
	return m, nil
}
