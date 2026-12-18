package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// newPanel creates a panel saving to a temporary config dir and restores the
// language afterwards (the panel previews language changes globally).
func newPanel(t *testing.T, w, h int) Model {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { i18n.SetLanguage("en") })
	m := New(config.Path(), config.Defaults(), nil)
	return update(m, tea.WindowSizeMsg{Width: w, Height: h})
}

func update(m Model, msg tea.Msg) Model {
	nm, _ := m.Update(msg)
	return nm.(Model)
}

func press(m Model, k string) Model {
	var msg tea.KeyMsg
	switch k {
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		msg = tea.KeyMsg{Type: tea.KeyShiftTab}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "space":
		msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+s":
		msg = tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+u":
		msg = tea.KeyMsg{Type: tea.KeyCtrlU}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	return update(m, msg)
}

// pressCmd is press that also returns the command.
func pressCmd(m Model, msg tea.KeyMsg) (Model, tea.Cmd) {
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

func focusOn(t *testing.T, m Model, key string) Model {
	t.Helper()
	if !m.focusKey(key) {
		t.Fatalf("no field %q", key)
	}
	return m
}

// view renders like the program does and waits for the zones to register.
func view(m Model) string {
	v := m.View()
	time.Sleep(40 * time.Millisecond)
	return v
}

func clickAt(t *testing.T, m Model, id string) (Model, tea.Cmd) {
	t.Helper()
	view(m)
	z := zone.Get(id)
	if z.IsZero() {
		t.Fatalf("zone %q not registered", id)
	}
	nm, cmd := m.Update(tea.MouseMsg{X: z.StartX, Y: z.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	return nm.(Model), cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestEveryConfigFieldHasAControl(t *testing.T) {
	m := New("", config.Defaults(), nil)
	if len(m.fields) != 7 {
		t.Fatalf("%d fields, want 7", len(m.fields))
	}
	for _, f := range m.fields {
		for _, k := range []string{"settings." + f.key, "settings." + f.key + "_desc"} {
			if i18n.T(k) == k {
				t.Errorf("missing translation %q", k)
			}
		}
		if f.kind == kindChoice {
			for _, o := range f.opts(*f.s(&m.cfg)) {
				if strings.HasPrefix(o.label, "settings.") {
					t.Errorf("missing translation for option %q of %s", o.value, f.key)
				}
			}
		}
	}
}

func TestKeyboardEditsEveryKind(t *testing.T) {
	m := newPanel(t, 80, 24)

	m = focusOn(t, m, "ssh_guard")
	m = press(m, "space")
	if m.cfg.SSHGuard || !m.Dirty() {
		t.Error("space should toggle a bool")
	}

	m = focusOn(t, m, "double_click_ms")
	m = press(m, "right")
	if m.cfg.DoubleClickMs != 550 {
		t.Errorf("step: %d", m.cfg.DoubleClickMs)
	}
	for i := 0; i < 20; i++ {
		m = press(m, "right")
	}
	if m.cfg.DoubleClickMs != 1000 {
		t.Errorf("upper bound: %d", m.cfg.DoubleClickMs)
	}
	m = press(m, "ctrl+u")
	m = press(m, "9")
	if m.cfg.DoubleClickMs != 1000 || m.bufValid(*m.focusedField()) {
		t.Error("out-of-range typed value must not be applied")
	}
	if !strings.Contains(view(m), "Enter a value from 200 to 1000") {
		t.Error("out-of-range value should show the allowed range")
	}
	m = press(m, "backspace")
	m = press(m, "3")
	m = press(m, "0")
	m = press(m, "0")
	if m.cfg.DoubleClickMs != 300 {
		t.Errorf("typed value: %d", m.cfg.DoubleClickMs)
	}
	m = press(m, "ctrl+u")
	m = press(m, "7")
	m = press(m, "down") // leaving reverts the invalid buffer
	if m.bufs["double_click_ms"] != "300" {
		t.Errorf("buffer after blur = %q", m.bufs["double_click_ms"])
	}
}

func TestAccentColorValidation(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "accent_color")
	m = press(m, "ctrl+u")
	m = press(m, "#12ab")
	if m.cfg.AccentColor != config.Defaults().AccentColor {
		t.Error("partial color must not be applied")
	}
	if !strings.Contains(view(m), "#RRGGBB") {
		t.Error("invalid color should show the expected format")
	}
	// saving with an invalid color is refused
	m = press(m, "ctrl+s")
	if _, err := os.Stat(m.path); err == nil {
		t.Error("an invalid color must not be saved")
	}
	m = press(m, "ef")
	if m.cfg.AccentColor != "#12ABEF" {
		t.Errorf("color = %q", m.cfg.AccentColor)
	}
	if !strings.Contains(view(m), "███") {
		t.Error("valid color should show a swatch")
	}
}

func TestSaveWritesTheFile(t *testing.T) {
	m := newPanel(t, 80, 24)
	want := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "ufwi", "config.json")
	if m.path != want {
		t.Fatalf("path = %q, want %q", m.path, want)
	}
	m = focusOn(t, m, "ssh_guard")
	m = press(m, "space")
	m = focusOn(t, m, "docker_check")
	m = press(m, "space")
	m = press(m, "ctrl+s")
	if m.Dirty() || m.msgErr {
		t.Fatalf("save failed: %q", m.msg)
	}
	fi, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	got, err := config.Load(want)
	if err != nil {
		t.Fatal(err)
	}
	if got.SSHGuard || got.DockerCheck {
		t.Errorf("saved %+v", got)
	}
	if !strings.Contains(view(m), "Settings saved") {
		t.Error("save should be confirmed in the status line")
	}
	// clean panel: Esc quits immediately
	if _, cmd := pressCmd(m, tea.KeyMsg{Type: tea.KeyEsc}); !isQuit(cmd) {
		t.Error("Esc without changes should quit")
	}
}

func TestEscAsksBeforeDiscarding(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "mouse_hover")
	m = press(m, "space")
	m, cmd := pressCmd(m, tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.dialog != dialogDiscard {
		t.Fatal("Esc with changes should ask first")
	}
	if m.dialogYes {
		t.Error(`"No" must be focused by default`)
	}
	v := view(m)
	if !strings.Contains(v, "Discard changes?") || !strings.Contains(v, "Yes") || !strings.Contains(v, "No") {
		t.Errorf("dialog not shown:\n%s", v)
	}
	// Enter answers the focused button ("No"): stays open
	m, cmd = pressCmd(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || m.dialog != dialogNone || !m.Dirty() {
		t.Fatal(`"No" should keep the panel and the changes`)
	}
	m = press(m, "esc")
	if _, cmd = pressCmd(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); !isQuit(cmd) {
		t.Error(`"y" should discard and quit`)
	}
}

func TestResetToDefaultsAsksConfirmation(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "docker_check")
	m = press(m, "space")
	m.setFocus(len(m.currentTabFields()) + btnReset)
	m = press(m, "enter")
	if m.dialog != dialogReset {
		t.Fatal("reset should ask for confirmation")
	}
	m = press(m, "n")
	if m.cfg.DockerCheck {
		t.Fatal(`"No" must keep the values`)
	}
	m = press(m, "enter")
	m = press(m, "left") // focus "Yes"
	m = press(m, "enter")
	if m.cfg != config.Defaults() {
		t.Errorf("after reset: %+v", m.cfg)
	}
	if m.Dirty() {
		t.Error("the panel started from the defaults, so nothing should be pending")
	}
}

func TestLanguagePreview(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "language")
	// auto → en → pt-BR
	for m.cfg.Language != "pt-BR" {
		m = press(m, "right")
		if m.cfg.Language == "auto" {
			t.Fatal("pt-BR is not among the languages")
		}
	}
	if i18n.Language() != "pt-BR" {
		t.Fatalf("language in use = %q", i18n.Language())
	}
	title := i18n.T("settings.title")
	i18n.SetLanguage("en")
	if title == i18n.T("settings.title") {
		t.Fatal("pt-BR title should differ from the English one")
	}
	i18n.SetLanguage("pt-BR")
	if v := view(m); !strings.Contains(v, title) {
		t.Errorf("panel not shown in Portuguese:\n%s", v)
	}
}

func TestMouse(t *testing.T) {
	m := newPanel(t, 80, 24)
	lang := m.fieldIndex("language")
	m, _ = clickAt(t, m, m.nextID(lang))
	if m.cfg.Language == "auto" {
		t.Error("clicking › should change the choice")
	}
	m, _ = clickAt(t, m, m.prevID(lang))
	if m.cfg.Language != "auto" {
		t.Errorf("clicking ‹ should go back: %q", m.cfg.Language)
	}

	// clicking the Behavior tab switches tabs and makes its fields clickable
	m, _ = clickAt(t, m, m.tabZoneID(tabBehavior))
	if m.activeTab != tabBehavior {
		t.Fatalf("clicking Behavior tab: activeTab = %v", m.activeTab)
	}
	g := m.fieldIndex("ssh_guard")
	m, _ = clickAt(t, m, m.ctlID(g))
	if m.focusedFieldIndex() != g || m.cfg.SSHGuard {
		t.Error("clicking a toggle should focus and flip it")
	}
	w := m.fieldIndex("double_click_ms")
	m, _ = clickAt(t, m, m.prevID(w))
	if m.cfg.DoubleClickMs != 450 {
		t.Errorf("clicking ‹ on a number: %d", m.cfg.DoubleClickMs)
	}
	hover := m.fieldIndex("mouse_hover")
	m, _ = clickAt(t, m, m.ctlID(hover))
	if m.cfg.MouseHover {
		t.Error("clicking mouse_hover toggle should flip it")
	}

	m, _ = clickAt(t, m, m.buttonID(btnSave))
	if m.Dirty() {
		t.Fatalf("Save button did not save: %q", m.msg)
	}
	if !m.Done() || !m.WasSaved() {
		t.Fatal("Save must close the panel")
	}
	if _, err := os.Stat(m.path); err != nil {
		t.Fatal(err)
	}

	m = focusOn(t, m, "docker_check")
	m = press(m, "space")
	m, _ = clickAt(t, m, m.buttonID(btnCancel))
	if m.dialog != dialogDiscard {
		t.Fatal("Cancel with changes should ask")
	}
	_, cmd := clickAt(t, m, m.dialogYesID())
	if !isQuit(cmd) {
		t.Error(`clicking "Yes" should quit`)
	}
}

func TestTabsKeyboardAndDirtyIndicators(t *testing.T) {
	m := newPanel(t, 80, 24)
	if m.activeTab != tabAppearance {
		t.Fatalf("initial tab = %v", m.activeTab)
	}
	// Tab / Shift+Tab cycle through all tabs
	m = press(m, "tab")
	if m.activeTab != tabBehavior {
		t.Fatalf("after tab: %v", m.activeTab)
	}
	m = press(m, "shift+tab")
	if m.activeTab != tabAppearance {
		t.Fatalf("after shift+tab: %v", m.activeTab)
	}
	m = press(m, "shift+tab")
	if m.activeTab != tabSystem {
		t.Fatalf("shift+tab wraps to last tab: %v", m.activeTab)
	}

	// Quick number keys switch tabs when not on a text/number/color field
	m = press(m, "tab") // back to tabAppearance, focused on language (kindChoice)
	m = press(m, "2")
	if m.activeTab != tabBehavior {
		t.Fatalf("pressing 2 on choice field should switch to Behavior: %v", m.activeTab)
	}

	// Modifying a field marks only its tab as dirty
	m = press(m, "space") // toggles ssh_guard in tabBehavior
	if !m.tabDirty(tabBehavior) || m.tabDirty(tabAppearance) {
		t.Error("only Behavior tab should be dirty")
	}

	// Pressing digits on a number field edits the number instead of switching tabs
	m = focusOn(t, m, "double_click_ms")
	m = press(m, "ctrl+u")
	m = press(m, "3")
	m = press(m, "0")
	m = press(m, "0")
	if m.activeTab != tabBehavior || m.cfg.DoubleClickMs != 300 {
		t.Errorf("digits on number field should edit value, got tab=%v ms=%d", m.activeTab, m.cfg.DoubleClickMs)
	}
}

func TestKeyboardReachesEverythingAndScrolls(t *testing.T) {
	m := newPanel(t, 80, 24)
	seenFields := map[int]bool{}
	for tabIdx := 0; tabIdx < int(numTabs); tabIdx++ {
		tabLen := len(m.currentTabFields())
		for i := 0; i < m.total(); i++ {
			if gi := m.focusedFieldIndex(); gi >= 0 {
				seenFields[gi] = true
				first, last := m.visibleLocalFields()
				if m.focus < first || m.focus > last {
					t.Errorf("tab %d: focused field %d not visible (%d–%d)", tabIdx, m.focus, first, last)
				}
			}
			m = press(m, "down")
		}
		if m.focus != 0 {
			t.Errorf("tab %d: down cycle did not wrap to 0, got %d", tabIdx, m.focus)
		}
		m = press(m, "up") // wraps to the last button
		if m.focus != tabLen+btnCancel {
			t.Errorf("tab %d: up from first field: focus %d", tabIdx, m.focus)
		}
		m = press(m, "left")
		if m.focus != tabLen+btnReset {
			t.Errorf("tab %d: left between buttons: focus %d", tabIdx, m.focus)
		}
		m = press(m, "tab")
	}
	if len(seenFields) != len(m.fields) {
		t.Errorf("reached %d of %d fields across all tabs", len(seenFields), len(m.fields))
	}
	if m.activeTab != tabAppearance {
		t.Errorf("tab cycle should wrap back to first tab, got %v", m.activeTab)
	}
}

// checkSize asserts the view has exactly h lines of at most w columns.
func checkSize(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Errorf("%dx%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%dx%d: line %d has %d columns: %q", w, h, i, lw, ansi.Strip(l))
		}
	}
}

func TestFitsSmallTerminals(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {40, 12}, {30, 8}, {120, 40}} {
		for _, lang := range []string{"en", "pt-BR"} {
			m := newPanel(t, sz[0], sz[1])
			i18n.SetLanguage(lang)
			for tabIdx := 0; tabIdx < int(numTabs); tabIdx++ {
				for i := 0; i < m.total(); i++ {
					checkSize(t, m.View(), sz[0], sz[1])
					m = press(m, "down")
				}
				m = press(m, "tab")
			}
			m = focusOn(t, m, "accent_color")
			m = press(m, "ctrl+u")
			m = press(m, "x") // invalid → error line
			checkSize(t, m.View(), sz[0], sz[1])
			m.dialog = dialogReset
			checkSize(t, m.View(), sz[0], sz[1])
			m.dialog = dialogDiscard
			checkSize(t, m.View(), sz[0], sz[1])
			m.dialog = dialogNone
			m = focusOn(t, m, "accent_color")
			m.openColorPicker(*m.focusedField())
			checkSize(t, m.View(), sz[0], sz[1])
			m.cancelColorPicker()
		}
	}
	i18n.SetLanguage("en")
	m := newPanel(t, 80, 24)
	v := view(m)
	if !strings.Contains(v, "Appearance") || !strings.Contains(v, "Behavior") || !strings.Contains(v, "System") {
		t.Errorf("80x24 should show all 3 tabs:\n%s", v)
	}
	if !strings.Contains(v, "Language of the interface") {
		t.Errorf("80x24 should show focused field description:\n%s", v)
	}
}

func TestColorPickerMouseAndKeyboard(t *testing.T) {
	m := newPanel(t, 80, 24)
	orig := m.cfg.AccentColor
	ac := m.fieldIndex("accent_color")

	// Clicking the color swatch opens the Windows-style color picker
	m, _ = clickAt(t, m, m.swatchID(ac))
	if !m.picker.open {
		t.Fatal("clicking the color swatch should open the color picker")
	}
	v := view(m)
	if !strings.Contains(v, "Select accent color") || !strings.Contains(v, "Basic colors") {
		t.Errorf("color picker modal not rendered:\n%s", v)
	}

	// Clicking a cell in the 2D spectrum selects that color
	m, _ = clickAt(t, m, m.cpCellID(2, 6))
	if m.picker.selected != colorGrid[2][6] {
		t.Errorf("spectrum click: got %q, want %q", m.picker.selected, colorGrid[2][6])
	}

	// Clicking a basic color preset selects it
	m, _ = clickAt(t, m, m.cpBasicID(1))
	if m.picker.selected != basicColors[1] {
		t.Errorf("basic color click: got %q, want %q", m.picker.selected, basicColors[1])
	}

	// Clicking Apply updates cfg.AccentColor and closes the picker
	m, _ = clickAt(t, m, m.cpApplyID())
	if m.picker.open {
		t.Fatal("Apply should close the color picker")
	}
	if m.cfg.AccentColor != basicColors[1] || m.bufs["accent_color"] != basicColors[1] {
		t.Errorf("after Apply: cfg=%q buf=%q, want %q", m.cfg.AccentColor, m.bufs["accent_color"], basicColors[1])
	}
	if !m.Dirty() {
		t.Error("applying a new color should mark panel dirty")
	}

	// Keyboard: Space opens picker, arrows move, Esc cancels without changing color
	applied := m.cfg.AccentColor
	m = focusOn(t, m, "accent_color")
	m = press(m, "space")
	if !m.picker.open {
		t.Fatal("Space on accent_color should open the color picker")
	}
	m = press(m, "up")
	m = press(m, "right")
	if m.picker.selected == applied {
		t.Error("arrow navigation should move to a different color")
	}
	m = press(m, "esc")
	if m.picker.open {
		t.Fatal("Esc should close the color picker")
	}
	if m.cfg.AccentColor != applied || m.cfg.AccentColor == orig {
		t.Errorf("Esc should keep previous applied color %q, got %q", applied, m.cfg.AccentColor)
	}
}

func TestLoadErrorIsShown(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := New(config.Path(), config.Defaults(), os.ErrInvalid)
	m = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(view(m), "could not be read") {
		t.Error("a load error should be shown")
	}
}

// Narrow terminals draw only part of the picker; the keyboard must wrap within
// the drawn cells so the cursor never disappears.
func TestColorPickerNarrowStaysOnVisibleCells(t *testing.T) {
	for _, w := range []int{30, 40} {
		m := newPanel(t, w, 20)
		m = focusOn(t, m, "accent_color")
		m = press(m, "space")
		gridCols, basicCount := pickerVisible(m.layout().cw)
		if gridCols >= cpCols || basicCount >= len(basicColors) {
			t.Fatalf("w=%d: expected a reduced picker, got %d cols / %d basic", w, gridCols, basicCount)
		}

		m.pickerSelectCell(0, 0)
		m = press(m, "left")
		if m.picker.col != gridCols-1 {
			t.Errorf("w=%d: left from col 0 went to %d, want last visible %d", w, m.picker.col, gridCols-1)
		}
		if !strings.Contains(ansi.Strip(view(m)), "◆") {
			t.Errorf("w=%d: spectrum cursor not drawn", w)
		}

		m.pickerSelectCell(cpRows, 0)
		m = press(m, "left")
		if m.picker.col != basicCount-1 {
			t.Errorf("w=%d: basic left went to %d, want %d", w, m.picker.col, basicCount-1)
		}
		if !strings.Contains(ansi.Strip(view(m)), "◆") {
			t.Errorf("w=%d: basic cursor not drawn", w)
		}
	}
}

// In compact tab mode the unsaved marker must survive label truncation.
func TestCompactTabsKeepDirtyMarker(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		m := newPanel(t, 40, 20)
		i18n.SetLanguage(lang)
		m = focusOn(t, m, "docker_check")
		m = press(m, "space")
		m = press(m, "tab")
		line := ansi.Strip(m.tabsLine(m.layout().cw))
		if !strings.Contains(line, "•") {
			t.Errorf("%s: compact tab bar lost the dirty marker: %q", lang, line)
		}
	}
}

// An older config may store the color in lowercase; opening and applying the
// picker without changing it must not mark the screen as modified.
func TestColorPickerKeepsLowercaseColor(t *testing.T) {
	c := config.Defaults()
	c.AccentColor = "#3582bd"
	m := New(filepath.Join(t.TempDir(), "c.json"), c, nil)
	m = focusOn(t, m, "accent_color")
	m = press(m, "space")
	m = press(m, "enter")
	if m.Dirty() || m.cfg.AccentColor != "#3582bd" {
		t.Fatalf("apply without change: cfg=%s dirty=%v", m.cfg.AccentColor, m.Dirty())
	}
}

func TestColorPickerCtrlSAppliesAndSaves(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "accent_color")
	m = press(m, "space")
	m = press(m, "right")
	want := m.picker.selected
	m = press(m, "ctrl+s")
	if m.picker.open {
		t.Fatal("picker still open after Ctrl+S")
	}
	if m.cfg.AccentColor != want || m.Dirty() {
		t.Fatalf("Ctrl+S in picker: cfg=%s want=%s dirty=%v", m.cfg.AccentColor, want, m.Dirty())
	}
	saved, err := config.Load(config.Path())
	if err != nil || saved.AccentColor != want {
		t.Fatalf("saved file has %q (err %v), want %q", saved.AccentColor, err, want)
	}
}

func TestDiscardRevertsLanguagePreview(t *testing.T) {
	t.Cleanup(func() { i18n.SetLanguage("en") })
	i18n.SetLanguage("en")
	c := config.Defaults()
	c.Language = "en"
	m := New(filepath.Join(t.TempDir(), "c.json"), c, nil)
	m = focusOn(t, m, "language")
	for i := 0; i < 3 && i18n.Language() != "pt-BR"; i++ {
		m = press(m, "right")
	}
	if i18n.Language() != "pt-BR" {
		t.Fatalf("expected preview pt-BR, got %q", i18n.Language())
	}
	// Request quit -> discard dialog -> confirm discard
	m = press(m, "esc")
	if m.dialog != dialogDiscard {
		t.Fatalf("expected dialogDiscard, got %v", m.dialog)
	}
	m = press(m, "y")
	if !m.Done() {
		t.Fatal("expected Done()=true after discard")
	}
	if got := i18n.Language(); got != "en" {
		t.Fatalf("i18n language after discard = %q, want %q", got, "en")
	}
}

func TestSettingsBufsValueSemantics(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "accent_color")
	before := m
	beforeVal := before.bufs["accent_color"]

	next := press(m, "backspace")
	if before.bufs["accent_color"] != beforeVal {
		t.Fatalf("editBuffer mutated previous model's bufs: got %q, want %q", before.bufs["accent_color"], beforeVal)
	}
	if next.bufs["accent_color"] == beforeVal {
		t.Fatalf("editBuffer did not update next model's bufs")
	}

	// Color picker apply must also preserve previous model's bufs.
	m2 := focusOn(t, newPanel(t, 80, 24), "accent_color")
	m2 = press(m2, "space")
	m2 = press(m2, "right")
	snap := m2
	snapVal := snap.bufs["accent_color"]
	applied := press(m2, "enter")
	if snap.bufs["accent_color"] != snapVal {
		t.Fatalf("applyColorPicker mutated previous model's bufs: got %q, want %q", snap.bufs["accent_color"], snapVal)
	}
	if applied.bufs["accent_color"] == snapVal {
		t.Fatalf("applyColorPicker did not update applied model's bufs")
	}
}
