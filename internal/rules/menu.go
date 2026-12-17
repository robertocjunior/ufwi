package rules

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
)

// menuAction runs the chosen option (the menu is already closed).
type menuAction func(Model) (Model, tea.Cmd)

type menuEntry struct {
	label    string
	shortcut string
	disabled bool
	sep      bool
	action   menuAction
}

// ctxMenu is the context menu opened with the right button on a rule.
type ctxMenu struct {
	x, y  int
	items []menuEntry
	hot   int // highlighted item; -1 = none
}

func (m Model) openMenu(x, y, i int) Model {
	details := menuEntry{label: i18n.T("menu.details"), shortcut: "Enter", action: func(m Model) (Model, tea.Cmd) {
		d := i
		m.details = &d
		return m, nil
	}}
	newRule := menuEntry{label: i18n.T("tool.new"), shortcut: "n", action: func(m Model) (Model, tea.Cmd) {
		return m.openForm(0), nil
	}}
	var items []menuEntry
	if _, k, ok := m.disabledAt(i); ok {
		items = []menuEntry{
			details,
			{label: i18n.T("enable_rule.action"), shortcut: "Space", action: func(m Model) (Model, tea.Cmd) {
				return m.enableDisabled(k)
			}},
			{label: i18n.T("forget.menu"), shortcut: "Del", action: func(m Model) (Model, tea.Cmd) {
				return m.askForget(k)
			}},
			{sep: true},
			newRule,
		}
	} else {
		r := m.rules()[i]
		items = []menuEntry{
			details,
			{label: i18n.T("disable.action"), shortcut: "Space", action: func(m Model) (Model, tea.Cmd) {
				return m.askDisable(i)
			}},
			{label: i18n.T("details.insert"), shortcut: "i", disabled: r.Num == 0, action: func(m Model) (Model, tea.Cmd) {
				return m.openInsert(i)
			}},
			{label: i18n.T("rules.delete"), shortcut: "Del", action: func(m Model) (Model, tea.Cmd) {
				return m.askDelete(i)
			}},
			{sep: true},
			newRule,
		}
	}
	m.menu = &ctxMenu{x: x, y: y, items: items, hot: -1}
	return m
}

func (m Model) menuItemID(i int) string { return m.prefix + "mi:" + strconv.Itoa(i) }
func (m Model) menuBoxID() string       { return m.prefix + "mi:box" }

func (m Model) menuPick(i int) (Model, tea.Cmd) {
	c := m.menu
	m.menu = nil
	if i < 0 || i >= len(c.items) || c.items[i].sep || c.items[i].disabled {
		return m, nil
	}
	return c.items[i].action(m)
}

// moveHot moves the highlight by d, skipping separators and disabled items.
func (c ctxMenu) moveHot(d int) ctxMenu {
	n := len(c.items)
	i := c.hot
	for step := 0; step < n; step++ {
		i = (i + d + n) % n
		if !c.items[i].sep && !c.items[i].disabled {
			c.hot = i
			return c
		}
	}
	return c
}

func (m Model) menuKey(k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q":
		m.menu = nil
	case "up", "k", "shift+tab":
		c := m.menu.moveHot(-1)
		m.menu = &c
	case "down", "j", "tab":
		c := m.menu.moveHot(1)
		m.menu = &c
	case "enter", " ":
		return m.menuPick(m.menu.hot)
	}
	return m, nil
}

func (m Model) menuMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	hit := -1
	for i := range m.menu.items {
		if inZone(m.menuItemID(i), e) {
			hit = i
			break
		}
	}
	if e.Action == tea.MouseActionMotion {
		if hit != m.menu.hot {
			c := *m.menu
			c.hot = hit
			if hit >= 0 && (c.items[hit].sep || c.items[hit].disabled) {
				c.hot = -1
			}
			m.menu = &c
		}
		return m, nil
	}
	if isClick(e) {
		if hit >= 0 {
			return m.menuPick(hit)
		}
		if !inZone(m.menuBoxID(), e) {
			m.menu = nil
		}
		return m, nil
	}
	if isRightClick(e) && !inZone(m.menuBoxID(), e) {
		m.menu = nil
	}
	return m, nil
}

func (m Model) overlayMenu(base string) string {
	c := m.menu
	lw, kw := 0, 0
	for _, it := range c.items {
		lw = max(lw, lipgloss.Width(it.label))
		kw = max(kw, lipgloss.Width(it.shortcut))
	}
	inner := lw + kw + 4
	rows := make([]string, 0, len(c.items))
	for i, it := range c.items {
		if it.sep {
			rows = append(rows, menuSep.Render(strings.Repeat("─", inner)))
			continue
		}
		st, ks := menuItem, menuKey
		switch {
		case it.disabled:
			st, ks = menuDisabled, menuDisabled
		case i == c.hot:
			st, ks = menuHot, menuHot
		}
		label := st.Render(" "+padRight(it.label, lw)+"  ") + ks.Render(padRight(it.shortcut, kw)+" ")
		rows = append(rows, zone.Mark(m.menuItemID(i), label))
	}
	box := zone.Mark(m.menuBoxID(), menuBox.Render(strings.Join(rows, "\n")))
	H := m.layoutH()
	bh := lipgloss.Height(box)
	y := c.y
	if y+bh > H {
		y = max(H-bh, 0)
	}
	return overlay(base, box, c.x, y, H)
}
