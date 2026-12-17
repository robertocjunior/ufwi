package settings

import (
	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
)

// kind is the control used to edit a field.
type kind int

const (
	kindToggle kind = iota // bool
	kindChoice             // enum, cycled with ←/→
	kindNumber             // int with bounds
	kindText               // free text
	kindColor              // #RRGGBB
)

// option is one value of a choice field.
type option struct {
	value string
	label string
}

// tabID identifies one settings tab.
type tabID int

const (
	tabAppearance tabID = iota
	tabBehavior
	tabSystem
	numTabs
)

// tabSpec describes a settings tab in display order.
type tabSpec struct {
	id    tabID
	title string // i18n key
}

var tabs = []tabSpec{
	{id: tabAppearance, title: "settings.tab_appearance"},
	{id: tabBehavior, title: "settings.tab_behavior"},
	{id: tabSystem, title: "settings.tab_system"},
}

// field describes one setting. Exactly one of b, s, n is set, depending on
// kind (s for choice, text and color).
type field struct {
	key  string // JSON name; also the i18n key suffix (settings.<key>)
	tab  tabID
	kind kind
	b    func(*config.Config) *bool
	s    func(*config.Config) *string
	n    func(*config.Config) *int
	opts func(value string) []option // choice values (value = current one)
	min  int
	max  int
	step int
	unit string // suffix shown after numbers ("%", " ms")
}

// changed reports whether this field differs between a and b.
func (f field) changed(a, b config.Config) bool {
	switch f.kind {
	case kindToggle:
		return *f.b(&a) != *f.b(&b)
	case kindNumber:
		return *f.n(&a) != *f.n(&b)
	default:
		return *f.s(&a) != *f.s(&b)
	}
}

// fixedOptions builds a choice list whose labels are settings.<key>_<value>.
func fixedOptions(key string, values ...string) func(string) []option {
	return func(string) []option {
		out := make([]option, len(values))
		for i, v := range values {
			out[i] = option{value: v, label: i18n.T("settings." + key + "_" + v)}
		}
		return out
	}
}

// languageOptions lists "auto" plus every available language by name. A code
// that is not available (e.g. typed by hand in the file) is kept as an option.
func languageOptions(cur string) []option {
	out := []option{{value: "auto", label: i18n.T("settings.language_auto")}}
	found := cur == "auto"
	for _, l := range i18n.Languages() {
		out = append(out, option{value: l.Code, label: l.Name})
		if l.Code == cur {
			found = true
		}
	}
	if !found && cur != "" {
		out = append(out, option{value: cur, label: cur})
	}
	return out
}

// allFields lists every setting of config.Config, grouped by tab in display order.
func allFields() []field {
	return []field{
		// Tab 1: Appearance
		{key: "language", tab: tabAppearance, kind: kindChoice,
			s: func(c *config.Config) *string { return &c.Language }, opts: languageOptions},
		{key: "accent_color", tab: tabAppearance, kind: kindColor,
			s: func(c *config.Config) *string { return &c.AccentColor }},

		// Tab 2: Behavior
		{key: "ssh_guard", tab: tabBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.SSHGuard }},
		{key: "docker_check", tab: tabBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.DockerCheck }},
		{key: "mouse_hover", tab: tabBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.MouseHover }},
		{key: "double_click_ms", tab: tabBehavior, kind: kindNumber,
			n: func(c *config.Config) *int { return &c.DoubleClickMs }, min: 200, max: 1000, step: 50, unit: " ms"},

		// Tab 3: System
		{key: "check_updates", tab: tabSystem, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.CheckUpdates }},
	}
}
