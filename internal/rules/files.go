package rules

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/rulefile"
	"github.com/robertocjunior/ufwi/internal/ui"
)

// File dialog focus.
const (
	fdList = iota
	fdName
	fdOK
	fdCancel
	numFdFocus
)

const maxDirEntries = 5000

// workDir is where the file dialog starts (replaced in tests).
var workDir = os.Getwd

// fileEntry is one item of the file dialog list.
type fileEntry struct {
	name   string
	dir    bool
	parent bool // the ".." entry
	size   int64
	mod    time.Time
}

// fileDialog picks a folder and a file name (save) or an existing file (open),
// laid out like navi: address bar, folders first, name field, buttons.
type fileDialog struct {
	save           bool
	dir            string
	entries        []fileEntry
	cursor, offset int
	name           string
	focus          int
	hidden         bool
	err            string
	onDone         func(Model, string) (Model, tea.Cmd) // full path chosen
	onCancel       func(Model) Model
}

func (f fileDialog) clone() fileDialog {
	f.entries = append([]fileEntry(nil), f.entries...)
	return f
}

// startDir is the folder the dialog opens in: the last one used, else the
// working folder, else the home of the user who called sudo, else /.
func (m Model) startDir() string {
	if m.lastDir != "" {
		if fi, err := os.Stat(m.lastDir); err == nil && fi.IsDir() {
			return m.lastDir
		}
	}
	if d, err := workDir(); err == nil && d != "" {
		return d
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "/"
}

func (m Model) openFileDialog(save bool, name string, onDone func(Model, string) (Model, tea.Cmd), onCancel func(Model) Model) Model {
	f := fileDialog{save: save, name: name, onDone: onDone, onCancel: onCancel}
	f = f.chdir(m.startDir())
	if save {
		f.focus = fdName
	}
	m.files = &f
	return m
}

// chdir lists dir. On error the dialog stays where it was and shows it.
func (f fileDialog) chdir(dir string) fileDialog {
	dir = filepath.Clean(dir)
	ds, err := os.ReadDir(dir)
	if err != nil {
		f.err = errText(err)
		if f.dir != "" {
			return f
		}
	}
	f.dir, f.err = dir, ""
	if err != nil {
		f.err = errText(err)
	}
	var dirs, files []fileEntry
	for _, d := range ds {
		if len(dirs)+len(files) >= maxDirEntries {
			break
		}
		n := d.Name()
		if !f.hidden && strings.HasPrefix(n, ".") {
			continue
		}
		e := fileEntry{name: n}
		info, ierr := d.Info()
		isDir := d.IsDir()
		if d.Type()&os.ModeSymlink != 0 {
			if st, serr := os.Stat(filepath.Join(dir, n)); serr == nil {
				isDir = st.IsDir()
			}
		}
		if ierr == nil {
			e.size, e.mod = info.Size(), info.ModTime()
		}
		e.dir = isDir
		if isDir {
			dirs = append(dirs, e)
		} else {
			files = append(files, e)
		}
	}
	less := func(es []fileEntry) func(i, j int) bool {
		return func(i, j int) bool { return strings.ToLower(es[i].name) < strings.ToLower(es[j].name) }
	}
	sort.Slice(dirs, less(dirs))
	sort.Slice(files, less(files))
	f.entries = f.entries[:0:0]
	if dir != "/" {
		f.entries = append(f.entries, fileEntry{name: "..", dir: true, parent: true})
	}
	f.entries = append(append(f.entries, dirs...), files...)
	f.cursor, f.offset = 0, 0
	return f
}

// target resolves the chosen path from the name field.
func (f fileDialog) target() string {
	n := strings.TrimSpace(f.name)
	if n == "" {
		return ""
	}
	if !filepath.IsAbs(n) {
		n = filepath.Join(f.dir, n)
	}
	if f.save {
		n = rulefile.WithExt(n)
	}
	return filepath.Clean(n)
}

func (m Model) filesListH() int { return max(m.layoutH()-14, 3) }

func (m Model) filesClamp() Model {
	f := m.files.clone()
	n := len(f.entries)
	f.cursor = min(max(f.cursor, 0), max(n-1, 0))
	h := m.filesListH()
	if f.offset > f.cursor {
		f.offset = f.cursor
	}
	if f.cursor >= f.offset+h {
		f.offset = f.cursor - h + 1
	}
	f.offset = min(max(f.offset, 0), max(n-h, 0))
	m.files = &f
	return m
}

// filesEnter opens the entry under the cursor: folders are entered, files
// are chosen (open) or copied to the name field (save).
func (m Model) filesEnter(i int) (Model, tea.Cmd) {
	f := m.files.clone()
	if i < 0 || i >= len(f.entries) {
		return m, nil
	}
	e := f.entries[i]
	if e.dir {
		next := filepath.Join(f.dir, e.name)
		if e.parent {
			next = filepath.Dir(f.dir)
		}
		f = f.chdir(next)
		m.files = &f
		return m, nil
	}
	f.name = e.name
	m.files = &f
	if !f.save {
		return m.filesConfirm()
	}
	f.focus = fdName
	m.files = &f
	return m, nil
}

func (m Model) filesConfirm() (Model, tea.Cmd) {
	f := m.files.clone()
	p := f.target()
	if p == "" {
		f.err = i18n.T("files.need_name")
		f.focus = fdName
		m.files = &f
		return m, nil
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		f = f.chdir(p)
		f.name = ""
		m.files = &f
		return m, nil
	}
	m.lastDir = filepath.Dir(p)
	done := f.onDone
	m.files = nil
	return done(m, p)
}

func (m Model) filesCancel() Model {
	cancel := m.files.onCancel
	m.files = nil
	if cancel != nil {
		return cancel(m)
	}
	return m
}

func (m Model) filesKey(k tea.KeyMsg) (Model, tea.Cmd) {
	f := m.files.clone()
	s := k.String()
	switch s {
	case "esc":
		return m.filesCancel(), nil
	case "tab":
		f.focus = (f.focus + 1) % numFdFocus
		m.files = &f
		return m, nil
	case "shift+tab":
		f.focus = (f.focus + numFdFocus - 1) % numFdFocus
		m.files = &f
		return m, nil
	case "ctrl+h", "alt+.":
		f.hidden = !f.hidden
		f = f.chdir(f.dir)
		m.files = &f
		return m, nil
	}
	switch f.focus {
	case fdList:
		switch s {
		case "up", "k":
			f.cursor--
		case "down", "j":
			f.cursor++
		case "pgup":
			f.cursor -= m.filesListH()
		case "pgdown":
			f.cursor += m.filesListH()
		case "home":
			f.cursor = 0
		case "end":
			f.cursor = len(f.entries) - 1
		case "enter", "right":
			m.files = &f
			return m.filesEnter(f.cursor)
		case "backspace", "left":
			f = f.chdir(filepath.Dir(f.dir))
		default:
			if k.Type == tea.KeyRunes && !k.Alt {
				// typing goes to the name field
				f.focus = fdName
				f.name = appendText(f.name, string(k.Runes), 255)
			}
		}
		m.files = &f
		return m.filesClamp(), nil
	case fdName:
		switch s {
		case "enter":
			m.files = &f
			return m.filesConfirm()
		case "backspace":
			f.name = dropLast(f.name)
		case "ctrl+u":
			f.name = ""
		case "up":
			f.focus = fdList
		default:
			if k.Type == tea.KeyRunes || k.Type == tea.KeySpace {
				f.name = appendText(f.name, string(k.Runes), 255)
				if k.Type == tea.KeySpace {
					f.name = appendText(f.name, " ", 255)
				}
			}
		}
		f.err = ""
	case fdOK:
		if s == "enter" || s == " " {
			m.files = &f
			return m.filesConfirm()
		}
	case fdCancel:
		if s == "enter" || s == " " {
			return m.filesCancel(), nil
		}
	}
	m.files = &f
	return m, nil
}

func (m Model) fileRowID(i int) string   { return m.prefix + "fd:row:" + itoa(i) }
func (m Model) fileCrumbID(i int) string { return m.prefix + "fd:crumb:" + itoa(i) }

func (m Model) filesMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	f := m.files.clone()
	if e.Action == tea.MouseActionPress {
		switch e.Button {
		case tea.MouseButtonWheelUp:
			f.cursor -= 3
			m.files = &f
			return m.filesClamp(), nil
		case tea.MouseButtonWheelDown:
			f.cursor += 3
			m.files = &f
			return m.filesClamp(), nil
		}
	}
	if !isClick(e) {
		return m, nil
	}
	switch {
	case inZone(m.id("fd:ok"), e):
		return m.filesConfirm()
	case inZone(m.id("fd:cancel"), e):
		return m.filesCancel(), nil
	case inZone(m.id("fd:hidden"), e):
		f.hidden = !f.hidden
		f = f.chdir(f.dir)
		m.files = &f
		return m, nil
	case inZone(m.id("fd:name"), e):
		f.focus = fdName
		m.files = &f
		return m, nil
	}
	crumbs := crumbPaths(f.dir)
	for i := range crumbs {
		if inZone(m.fileCrumbID(i), e) {
			f = f.chdir(crumbs[i])
			m.files = &f
			return m, nil
		}
	}
	end := min(f.offset+m.filesListH(), len(f.entries))
	for i := f.offset; i < end; i++ {
		if !inZone(m.fileRowID(i), e) {
			continue
		}
		t := now()
		double := i == m.lastClickRow && t.Sub(m.lastClick) <= time.Duration(doubleClickMs())*time.Millisecond
		f.cursor, f.focus = i, fdList
		m.lastClick, m.lastClickRow = t, i
		if !f.entries[i].dir {
			f.name = f.entries[i].name
		}
		m.files = &f
		if double {
			m.lastClickRow = -1
			return m.filesEnter(i)
		}
		return m, nil
	}
	return m, nil
}

// crumbPaths returns the folders of the address bar: "/", "/home", "/home/x".
func crumbPaths(dir string) []string {
	out := []string{"/"}
	cur := "/"
	for _, p := range strings.Split(strings.Trim(dir, "/"), "/") {
		if p == "" {
			continue
		}
		cur = filepath.Join(cur, p)
		out = append(out, cur)
	}
	return out
}

func (m Model) filesView() string {
	f := m.files
	w := min(max(m.layoutW()-6, 30), 100)
	title := i18n.T("files.open_title")
	okLabel := i18n.T("files.open")
	if f.save {
		title, okLabel = i18n.T("files.save_title"), i18n.T("files.save")
	}
	rows := []string{dialogTitle.Render(ui.Truncate(title, w)), "", m.addrBar(w), ""}

	// list: name, size, modified
	sizeW, modW := 9, 16
	nameW := max(w-sizeW-modW-4, 10)
	rows = append(rows, headStyle.Render(cell(i18n.T("files.col_name"), nameW+2)+" "+cell(i18n.T("files.col_size"), sizeW)+" "+cell(i18n.T("files.col_modified"), modW)))
	h := m.filesListH()
	for slot := 0; slot < h; slot++ {
		i := f.offset + slot
		if i >= len(f.entries) {
			line := ""
			if slot == 0 && len(f.entries) == 0 {
				line = infoStyle.Render(" " + i18n.T("files.empty"))
			}
			rows = append(rows, padRight(line, w))
			continue
		}
		e := f.entries[i]
		icon := "  "
		name := ui.Sanitize(e.name)
		size, mod := "", ""
		switch {
		case e.parent:
			icon = "↰ "
		case e.dir:
			icon = "▸ "
			name += "/"
		default:
			size = humanSize(e.size)
		}
		if !e.parent && !e.mod.IsZero() {
			mod = e.mod.Local().Format("2006-01-02 15:04")
		}
		plain := cell(name, nameW) + " " + lipgloss.PlaceHorizontal(sizeW, lipgloss.Right, size) + " " + cell(mod, modW)
		var line string
		switch {
		case i == f.cursor && f.focus == fdList:
			line = ui.Selected.Render(padRight(icon+plain, w))
		case i == f.cursor:
			line = cursorIdle.Render(padRight(icon+plain, w))
		case e.dir:
			line = iconStyle.Render(icon) + dirStyle.Render(cell(name, nameW)) + infoStyle.Render(" "+lipgloss.PlaceHorizontal(sizeW, lipgloss.Right, size)+" "+cell(mod, modW))
		case strings.HasSuffix(e.name, rulefile.Ext):
			line = icon + valueStyle.Render(cell(name, nameW)) + infoStyle.Render(" "+lipgloss.PlaceHorizontal(sizeW, lipgloss.Right, size)+" "+cell(mod, modW))
		default:
			line = icon + fileStyle.Render(cell(name, nameW)) + infoStyle.Render(" "+lipgloss.PlaceHorizontal(sizeW, lipgloss.Right, size)+" "+cell(mod, modW))
		}
		rows = append(rows, zone.Mark(m.fileRowID(i), padRight(fit(line, w), w)))
	}
	rows = append(rows, "")
	lw := 8
	label := labelStyle.Render(cell(i18n.T("files.name"), lw))
	rows = append(rows, label+zone.Mark(m.id("fd:name"), textView(f.name, f.focus == fdName, max(w-lw, 8))))
	info := ""
	if f.err != "" {
		info = ui.ErrStyle.Render(ui.Truncate(f.err, w))
	} else if f.save {
		info = infoStyle.Render(ui.Truncate(i18n.T("files.save_hint", "ext", rulefile.Ext), w))
	} else {
		info = infoStyle.Render(ui.Truncate(i18n.T("files.open_hint"), w))
	}
	rows = append(rows, info, "")
	hidden := i18n.T("files.show_hidden")
	if f.hidden {
		hidden = i18n.T("files.hide_hidden")
	}
	okSt, cancelSt := btnNeutral, btnNeutral
	if f.focus == fdOK {
		okSt = ui.Button
	}
	if f.focus == fdCancel {
		cancelSt = ui.Button
	}
	left := zone.Mark(m.id("fd:hidden"), chipStyle.Render(hidden))
	right := zone.Mark(m.id("fd:ok"), okSt.Render(okLabel)) + "  " + zone.Mark(m.id("fd:cancel"), cancelSt.Render(i18n.T("dialog.cancel")))
	gap := max(w-lipgloss.Width(left)-lipgloss.Width(right), 1)
	rows = append(rows, left+strings.Repeat(" ", gap)+right)
	return zone.Mark(m.id("fd:box"), dialogBox.Render(strings.Join(rows, "\n")))
}

// addrBar draws the clickable path, navi style: "/ › home › user".
func (m Model) addrBar(w int) string {
	crumbs := crumbPaths(m.files.dir)
	parts := make([]string, 0, len(crumbs))
	for i, c := range crumbs {
		name := filepath.Base(c)
		if c == "/" {
			name = "/"
		}
		parts = append(parts, zone.Mark(m.fileCrumbID(i), addrCrumb.Render(ui.Sanitize(name))))
	}
	bar := strings.Join(parts, addrSep.Render(" › "))
	// keep the end of long paths, where the current folder is
	for len(parts) > 1 && lipgloss.Width(bar)+2 > w {
		parts = parts[1:]
		bar = addrSep.Render("… › ") + strings.Join(parts, addrSep.Render(" › "))
	}
	bar = addrBarSt.Render(" "+bar) + addrBarSt.Render(strings.Repeat(" ", max(w-lipgloss.Width(bar)-1, 0)))
	return fit(bar, w)
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return itoa(int(n)) + " B"
	}
	units := "KMGTPE"
	v := float64(n) / unit
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	s := strings.TrimSuffix(strings.TrimSuffix(trimFloat(v), ".0"), ".")
	return s + " " + string(units[i]) + "iB"
}

func trimFloat(v float64) string {
	whole := int(v)
	dec := int((v-float64(whole))*10 + 0.5)
	if dec == 10 {
		whole, dec = whole+1, 0
	}
	return itoa(whole) + "." + itoa(dec)
}
