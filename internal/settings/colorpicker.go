package settings

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ui"
)

const (
	cpCols = 18 // hue columns (20° step across 0..340°)
	cpRows = 6  // lightness/saturation bands
)

// basicColors is the Windows-style "Basic colors" preset row.
var basicColors = []string{
	ui.DefaultAccent, // #3582BD (ufwi default)
	"#04B575",        // emerald
	"#E5C07B",        // amber
	"#FF5F5F",        // coral
	"#9B59B6",        // purple
	"#00BCD4",        // cyan
	"#E91E63",        // pink
	"#FF8C00",        // orange
	"#4CAF50",        // green
	"#3F51B5",        // indigo
	"#607D8B",        // slate
	"#D4D4D8",        // silver
}

// spectrumBand defines lightness and saturation for each spectrum row.
var spectrumBands = [cpRows]struct{ s, l float64 }{
	{0.85, 0.80}, // pastel
	{0.90, 0.65}, // bright
	{0.95, 0.52}, // vivid
	{0.85, 0.42}, // medium
	{0.80, 0.32}, // deep
	{0.75, 0.22}, // dark
}

// colorGrid holds the precomputed cpRows × cpCols spectrum colors.
var colorGrid = buildColorGrid()

func buildColorGrid() [cpRows][cpCols]string {
	var g [cpRows][cpCols]string
	for r := 0; r < cpRows; r++ {
		for c := 0; c < cpCols; c++ {
			hue := float64(c) * (360.0 / float64(cpCols))
			g[r][c] = hslToHex(hue, spectrumBands[r].s, spectrumBands[r].l)
		}
	}
	return g
}

func hslToHex(h, s, l float64) string {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60.0, 2)-1))
	m := l - c/2
	var r1, g1, b1 float64
	switch {
	case h < 60:
		r1, g1, b1 = c, x, 0
	case h < 120:
		r1, g1, b1 = x, c, 0
	case h < 180:
		r1, g1, b1 = 0, c, x
	case h < 240:
		r1, g1, b1 = 0, x, c
	case h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	r := uint8(math.Round((r1 + m) * 255))
	g := uint8(math.Round((g1 + m) * 255))
	b := uint8(math.Round((b1 + m) * 255))
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}

func parseHexRGB(hex string) (uint8, uint8, uint8, bool) {
	if len(hex) != 7 || hex[0] != '#' {
		return 0, 0, 0, false
	}
	r, err1 := strconv.ParseUint(hex[1:3], 16, 8)
	g, err2 := strconv.ParseUint(hex[3:5], 16, 8)
	b, err3 := strconv.ParseUint(hex[5:7], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return uint8(r), uint8(g), uint8(b), true
}

func contrastFg(hex string) lipgloss.Color {
	r, g, b, ok := parseHexRGB(hex)
	if !ok {
		return white
	}
	// Perceived luminance (Rec. 709).
	lum := (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)) / 255.0
	if lum > 0.55 {
		return lipgloss.Color("#000000")
	}
	return white
}

func colorDistSq(a, b string) int {
	r1, g1, b1, ok1 := parseHexRGB(a)
	r2, g2, b2, ok2 := parseHexRGB(b)
	if !ok1 || !ok2 {
		return 1 << 30
	}
	dr := int(r1) - int(r2)
	dg := int(g1) - int(g2)
	db := int(b1) - int(b2)
	return dr*dr + dg*dg + db*db
}

// colorPicker holds the state of the Windows-style color picker modal.
type colorPicker struct {
	open     bool
	fieldKey string
	original string
	selected string
	row      int // 0..cpRows-1 = spectrum, cpRows = basic colors
	col      int
}

func (m *Model) openColorPicker(f field) {
	cur := *f.s(&m.cfg)
	if !config.ValidColor(cur) {
		cur = ui.DefaultAccent
	}
	cur = strings.ToUpper(cur)
	cp := colorPicker{
		open:     true,
		fieldKey: f.key,
		original: cur,
		selected: cur,
	}

	// Exact match in basic colors?
	matched := false
	for i, bc := range basicColors {
		if strings.EqualFold(bc, cur) {
			cp.row = cpRows
			cp.col = i
			matched = true
			break
		}
	}
	// Otherwise snap cursor to the closest visible cell in the spectrum grid.
	gridCols, basicCount := pickerVisible(m.layout().cw)
	if matched && cp.col >= basicCount {
		matched = false // preset exists but is not drawn on this width
	}
	if !matched {
		bestDist := 1 << 30
		for r := 0; r < cpRows; r++ {
			for c := 0; c < gridCols; c++ {
				if d := colorDistSq(colorGrid[r][c], cur); d < bestDist {
					bestDist = d
					cp.row, cp.col = r, c
				}
			}
		}
	}
	m.picker = cp
}

func (m *Model) applyColorPicker() {
	if !m.picker.open {
		return
	}
	sel := strings.ToUpper(m.picker.selected)
	if config.ValidColor(sel) {
		if gi := m.fieldIndex(m.picker.fieldKey); gi >= 0 {
			f := m.fields[gi]
			if strings.EqualFold(*f.s(&m.cfg), sel) {
				// Same color (maybe different case from an older config):
				// keep the stored value so the screen is not marked dirty.
				m.picker.open = false
				return
			}
			*f.s(&m.cfg) = sel
			m.setBuf(f.key, sel)
		}
	}
	m.picker.open = false
}

func (m *Model) cancelColorPicker() {
	m.picker.open = false
}

// clampPickerCursor keeps the cursor on a drawn cell after a resize. It only
// moves the cursor; the selected color changes on the next navigation key.
func (m *Model) clampPickerCursor(gridCols, basicCount int) {
	if m.picker.row == cpRows {
		m.picker.col = min(m.picker.col, basicCount-1)
	} else {
		m.picker.col = min(m.picker.col, gridCols-1)
	}
}

func (m *Model) pickerSelectCell(r, c int) {
	if r == cpRows {
		c = min(max(c, 0), len(basicColors)-1)
		m.picker.row = cpRows
		m.picker.col = c
		m.picker.selected = strings.ToUpper(basicColors[c])
		return
	}
	r = min(max(r, 0), cpRows-1)
	c = min(max(c, 0), cpCols-1)
	m.picker.row = r
	m.picker.col = c
	m.picker.selected = colorGrid[r][c]
}

// pickerTextWidth is the inner text width of the picker modal (inside border
// and padding) for a content area w columns wide.
func pickerTextWidth(w int) int { return max(min(w, 60)-4, 1) }

// pickerVisible reports how many spectrum columns and basic colors are drawn
// for a content area w columns wide. Keyboard navigation uses the same limits
// so the cursor can never land on a cell that is not on screen.
func pickerVisible(w int) (gridCols, basicCount int) {
	tw := pickerTextWidth(w)
	if tw >= 52 { // side preview: 36 grid + 3 gap + 15 preview
		gridCols = min(cpCols, max((tw-18)/2, 1))
	} else {
		gridCols = min(cpCols, max(tw/2, 1)) // 2 chars per cell
	}
	basicCount = min(len(basicColors), max((tw+1)/3, 1)) // "xx " per cell
	return gridCols, basicCount
}

// ---------- zone IDs ----------

func (m Model) swatchID(i int) string { return m.prefix + "swatch:" + strconv.Itoa(i) }
func (m Model) cpCellID(r, c int) string {
	return m.prefix + "cp:" + strconv.Itoa(r) + ":" + strconv.Itoa(c)
}
func (m Model) cpBasicID(i int) string { return m.prefix + "cpb:" + strconv.Itoa(i) }
func (m Model) cpApplyID() string      { return m.prefix + "cp:ok" }
func (m Model) cpCancelID() string     { return m.prefix + "cp:cancel" }

// ---------- input ----------

func (m Model) pickerKey(k tea.KeyMsg) (Model, tea.Cmd) {
	gridCols, basicCount := pickerVisible(m.layout().cw)
	m.clampPickerCursor(gridCols, basicCount)
	switch k.String() {
	case "esc":
		m.cancelColorPicker()
		return m, nil
	case "enter", " ":
		m.applyColorPicker()
		return m, nil
	case "ctrl+s":
		// Apply the highlighted color and save, like Ctrl+S anywhere else.
		m.applyColorPicker()
		return m.save()
	case "ctrl+c":
		// Leave the screen (asking to discard unsaved changes), as elsewhere.
		m.cancelColorPicker()
		return m.requestQuit()
	case "up", "k":
		if m.picker.row == cpRows {
			// Map basic col proportionally into the visible spectrum cols.
			m.pickerSelectCell(cpRows-1, m.picker.col*gridCols/basicCount)
		} else if m.picker.row > 0 {
			m.pickerSelectCell(m.picker.row-1, m.picker.col)
		}
	case "down", "j":
		if m.picker.row < cpRows-1 {
			m.pickerSelectCell(m.picker.row+1, m.picker.col)
		} else if m.picker.row == cpRows-1 {
			m.pickerSelectCell(cpRows, m.picker.col*basicCount/gridCols)
		}
	case "left", "h":
		if m.picker.row == cpRows {
			m.pickerSelectCell(cpRows, (m.picker.col+basicCount-1)%basicCount)
		} else {
			m.pickerSelectCell(m.picker.row, (m.picker.col+gridCols-1)%gridCols)
		}
	case "right", "l":
		if m.picker.row == cpRows {
			m.pickerSelectCell(cpRows, (m.picker.col+1)%basicCount)
		} else {
			m.pickerSelectCell(m.picker.row, (m.picker.col+1)%gridCols)
		}
	}
	return m, nil
}

func (m Model) pickerMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if !isClick(e) {
		return m, nil
	}
	switch {
	case inZone(m.cpApplyID(), e):
		m.applyColorPicker()
		return m, nil
	case inZone(m.cpCancelID(), e):
		m.cancelColorPicker()
		return m, nil
	}
	// Only test drawn cells: zones of cells hidden after a resize may be stale.
	gridCols, basicCount := pickerVisible(m.layout().cw)
	for r := 0; r < cpRows; r++ {
		for c := 0; c < gridCols; c++ {
			if inZone(m.cpCellID(r, c), e) {
				m.pickerSelectCell(r, c)
				return m, nil
			}
		}
	}
	for i := 0; i < basicCount; i++ {
		if inZone(m.cpBasicID(i), e) {
			m.pickerSelectCell(cpRows, i)
			return m, nil
		}
	}
	return m, nil
}

// ---------- rendering ----------

// colorPickerLines renders the Windows-style color picker centered in w×h.
func (m Model) colorPickerLines(w, h int) []string {
	selHex := m.picker.selected
	if !config.ValidColor(selHex) {
		selHex = ui.DefaultAccent
	}
	selColor := lipgloss.Color(selHex)
	origHex := m.picker.original
	if !config.ValidColor(origHex) {
		origHex = ui.DefaultAccent
	}

	tw := pickerTextWidth(w)
	showSidePreview := tw >= 52
	gridCols, maxBasic := pickerVisible(w)

	// Render spectrum rows.
	specRows := make([]string, cpRows)
	for r := 0; r < cpRows; r++ {
		var sb strings.Builder
		for c := 0; c < gridCols; c++ {
			hex := colorGrid[r][c]
			st := lipgloss.NewStyle().Background(lipgloss.Color(hex))
			cell := "  "
			if m.picker.row == r && m.picker.col == c {
				cell = "◆ "
				st = st.Foreground(contrastFg(hex)).Bold(true)
			}
			sb.WriteString(zone.Mark(m.cpCellID(r, c), st.Render(cell)))
		}
		specRows[r] = sb.String()
	}

	// Side preview column (New vs Current swatches, Hex, RGB).
	if showSidePreview {
		r, g, b, _ := parseHexRGB(selHex)
		newHdr := mutedStyle.Render(fit(plain(i18n.T("settings.color_picker_new"), 6), 6))
		curHdr := mutedStyle.Render(fit(plain(i18n.T("settings.color_picker_current"), 7), 7))
		newSwatch := lipgloss.NewStyle().Background(selColor).Render("      ")
		curSwatch := lipgloss.NewStyle().Background(lipgloss.Color(origHex)).Render("      ")
		hexLine := lipgloss.NewStyle().Bold(true).Foreground(white).Render(selHex)
		rgbLine := mutedStyle.Render(fmt.Sprintf("RGB %d,%d,%d", r, g, b))

		side := [cpRows]string{
			newHdr + "  " + curHdr,
			newSwatch + "  " + curSwatch,
			newSwatch + "  " + curSwatch,
			"",
			hexLine,
			rgbLine,
		}
		for i := 0; i < cpRows; i++ {
			specRows[i] = specRows[i] + "   " + side[i]
		}
	}

	// Basic colors row.
	var basicSB strings.Builder
	for i := 0; i < maxBasic; i++ {
		if i > 0 {
			basicSB.WriteByte(' ')
		}
		hex := basicColors[i]
		st := lipgloss.NewStyle().Background(lipgloss.Color(hex))
		cell := "  "
		if m.picker.row == cpRows && m.picker.col == i {
			cell = "◆ "
			st = st.Foreground(contrastFg(hex)).Bold(true)
		}
		basicSB.WriteString(zone.Mark(m.cpBasicID(i), st.Render(cell)))
	}

	// Action buttons.
	applyBtn := zone.Mark(m.cpApplyID(), ui.Button.Render(plain(i18n.T("settings.color_picker_apply"), max(tw/2-2, 1))))
	cancelBtn := zone.Mark(m.cpCancelID(), btnNeutral.Render(plain(i18n.T("settings.cancel"), max(tw/2-2, 1))))
	buttons := applyBtn + "  " + cancelBtn
	if pad := tw - ansi.StringWidth(buttons); pad > 0 {
		buttons = strings.Repeat(" ", pad) + buttons
	}

	title := lipgloss.NewStyle().Bold(true).Foreground(selColor).Render(plain(i18n.T("settings.color_picker_title"), tw))
	basicLabel := mutedStyle.Render(plain(i18n.T("settings.color_picker_basic"), tw))
	hints := mutedStyle.Render(plain(i18n.T("settings.color_picker_hints"), tw))

	// Assemble rows, adapting cleanly to short terminals.
	inner := max(h-2, 1) // inside modal border
	var rows []string
	rows = append(rows, title)

	if inner >= cpRows+8 {
		rows = append(rows, "")
		rows = append(rows, specRows...)
		rows = append(rows, "")
		rows = append(rows, basicLabel)
		rows = append(rows, basicSB.String())
		rows = append(rows, "")
		rows = append(rows, hints)
		rows = append(rows, buttons)
	} else if inner >= cpRows+4 {
		rows = append(rows, specRows...)
		rows = append(rows, basicLabel)
		rows = append(rows, basicSB.String())
		rows = append(rows, buttons)
	} else {
		// Ultra-compact fallback for tiny terminals (e.g. 30x8).
		availSpec := max(inner-3, 0)
		if availSpec > cpRows {
			availSpec = cpRows
		}
		rows = append(rows, specRows[:availSpec]...)
		if len(rows) < inner-1 {
			rows = append(rows, basicSB.String())
		}
		rows = append(rows, buttons)
	}

	if len(rows) > inner {
		rows = rows[:inner]
	}
	for i, r := range rows {
		rows[i] = fit(r, tw)
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(selColor).
		Padding(0, 1).
		Render(strings.Join(rows, "\n"))

	boxLines := strings.Split(box, "\n")
	left := strings.Repeat(" ", max((w-ansi.StringWidth(boxLines[0]))/2, 0))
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
