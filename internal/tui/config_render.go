package tui

import (
	"image/color"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Config form row kinds.
const (
	configRowBlank = iota
	configRowSection
	configRowField
)

// configRow is one visual row of the Config form: a blank spacer, a section
// header, or an editable field row.
type configRow struct {
	idx      int
	kind     int
	section  string
	fieldIdx int
}

var configRows = buildConfigRows()

// buildConfigRows assembles the Config form's visual rows, inserting section
// headers and blank spacers between sections.
func buildConfigRows() []configRow {
	rows := make([]configRow, 0, len(configFieldDefs)+9)
	lastSection := ""
	for i, def := range configFieldDefs {
		if def.section != lastSection {
			if lastSection != "" {
				rows = append(rows, configRow{idx: len(rows), kind: configRowBlank, fieldIdx: -1})
			}
			rows = append(rows, configRow{idx: len(rows), kind: configRowSection, section: def.section, fieldIdx: -1})
			lastSection = def.section
		}
		rows = append(rows, configRow{idx: len(rows), kind: configRowField, section: def.section, fieldIdx: i})
	}
	return rows
}

// configPanelBounds returns the outer rectangle of the Config panel.
func (m Model) configPanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabH + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return 0, tabH, w, h
}

// configInnerSize returns the usable Config content width and height.
func (m Model) configInnerSize() (iw, ih int) {
	_, _, w, h := m.configPanelBounds()
	if w < 3 || h < 2 {
		return 0, 0
	}
	return w - 2, h - 2
}

// configScrollLimit returns the maximum Config scroll offset.
func (m Model) configScrollLimit() int {
	_, ih := m.configInnerSize()
	if ih <= 0 {
		return 0
	}
	return max(0, len(configRows)-ih)
}

// configPageStep is the number of lines pgup/pgdown scroll the Config panel.
func (m Model) configPageStep() int {
	_, ih := m.configInnerSize()
	step := ih / 2
	if step < 1 {
		step = 1
	}
	return step
}

// configPill is one action pill on the Config panel's bottom border.
type configPill struct {
	action   string
	rendered string
	hit      btnHit
}

// configPills renders the Save, Reload, and Save & Restart pills right-aligned
// on the Config panel's bottom border and returns their exact screen hit boxes.
func (m Model) configPills() []configPill {
	x, y, w, h := m.configPanelBounds()
	if w < 2 || h < 2 {
		return nil
	}
	saveFg := cDim
	if m.configDirty {
		saveFg = cEmerald
	}
	defs := []struct {
		label  string
		action string
		fg     color.Color
	}{
		{"Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
		{"Save & Restart", "restart", cAmber},
	}
	rendered := make([]string, len(defs))
	total := 0
	for i, d := range defs {
		rendered[i] = renderPill(cPillBg, d.fg, false, d.label)
		total += lipgloss.Width(rendered[i])
		if i > 0 {
			total++
		}
	}
	by := y + h - 1
	cursor := x + w - 1 - total
	if cursor < x+1 {
		cursor = x + 1
	}
	var pills []configPill
	for i, d := range defs {
		pw := lipgloss.Width(rendered[i])
		if cursor+pw > x+w-1 {
			continue
		}
		pills = append(pills, configPill{
			action:   d.action,
			rendered: rendered[i],
			hit:      btnHit{x: cursor, y: by, w: pw},
		})
		cursor += pw + 1
	}
	return pills
}

// renderConfig draws the full-screen Config panel as an interactive form.
func (m Model) renderConfig(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	title := ""
	titleFg := cMuted
	if m.configDirty {
		title = "* Unsaved changes"
		titleFg = cAmber
	}
	ix, iy, iw, ih := g.panelPill(x, y, w, h, title, cPillBg, titleFg, false)
	if m.configStatus != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if m.configStatusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		g.put(x+2, y+h-1, truncateStyled(style.Render(m.configStatus), max(0, w-4)))
	}
	for _, p := range m.configPills() {
		g.put(p.hit.x, p.hit.y, p.rendered)
	}
	if iw <= 0 || ih <= 0 {
		return
	}
	if m.configErr != "" {
		msg := lipgloss.NewStyle().Foreground(cRose).Render("config error: " + sanitizeText(m.configErr))
		g.put(ix, iy, fitStyled(msg, iw))
		return
	}
	if !m.configLoaded {
		g.put(ix, iy, fitStyled(dimHint.Render("config not loaded"), iw))
		return
	}
	if len(m.configFields) == 0 {
		g.put(ix, iy, fitStyled(dimHint.Render("no config fields"), iw))
		return
	}
	scroll := clampInt(m.configScroll, 0, max(0, len(configRows)-ih))
	// Scroll indicator ("↑/↓ more" in cDim) on the bottom-left of the panel
	// border, so a bottom-border status message never overlaps it.
	if len(configRows) > ih {
		above := scroll > 0
		below := scroll+ih < len(configRows)
		indicator := ""
		switch {
		case above && below:
			indicator = "↑/↓ more"
		case above:
			indicator = "↑ more"
		case below:
			indicator = "↓ more"
		}
		if indicator != "" {
			styled := lipgloss.NewStyle().Foreground(cDim).Render(indicator)
			if maxW := w - 4; maxW > 0 {
				if lipgloss.Width(styled) > maxW {
					styled = truncateStyled(styled, maxW)
				}
				g.put(x+2, y+h-1, styled)
			}
		}
	}
	labelW := configLabelWidth(iw)
	for row := range ih {
		idx := scroll + row
		if idx >= len(configRows) {
			break
		}
		r := configRows[idx]
		switch r.kind {
		case configRowSection:
			g.put(ix, iy+row, fitStyled(sectionDivider(r.section, iw), iw))
		case configRowField:
			if r.fieldIdx < len(m.configFields) {
				g.put(ix, iy+row, fitStyled(m.renderConfigField(r.fieldIdx, labelW, iw), iw))
			}
		}
	}
}

// configLabelWidth returns the label column width for the Config form.
func configLabelWidth(iw int) int {
	maxKey := 0
	for _, d := range configFieldDefs {
		if n := lipgloss.Width(d.key); n > maxKey {
			maxKey = n
		}
	}
	if maxKey > iw/3 {
		maxKey = iw / 3
	}
	if maxKey > iw-8 {
		maxKey = max(0, iw-8)
	}
	if maxKey < 0 {
		maxKey = 0
	}
	return maxKey
}

// renderConfigField renders one labeled input row. The focused field uses
// calm text with a subtle border and a soft block cursor.
func (m Model) renderConfigField(fieldIdx, labelW, iw int) string {
	f := m.configFields[fieldIdx]
	focused := fieldIdx == m.configFocus

	prefix := "  "
	labelStyle := lipgloss.NewStyle().Foreground(cMuted)
	if focused {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		labelStyle = lipgloss.NewStyle().Foreground(cBright)
	}
	label := fitStyled(labelStyle.Render(truncateStyled(f.key, labelW)), labelW)

	boxW := iw - labelW - 1 - 2
	if boxW < 4 {
		return prefix + label
	}
	innerW := boxW - 2
	bg := cSurface
	borderStyle := lipgloss.NewStyle().Foreground(cBorder)
	textStyle := lipgloss.NewStyle().Foreground(cText).Background(bg)
	if focused {
		bg = cPillBg
		borderStyle = lipgloss.NewStyle().Foreground(cDim)
		textStyle = lipgloss.NewStyle().Foreground(cBright).Background(bg)
	}
	bgStyle := lipgloss.NewStyle().Background(bg)

	isEnum := isConfigReasoningEffortKey(f.key)
	typed := f.isBool || isEnum
	displayStyle := textStyle
	display := f.value
	switch {
	case f.isBool:
		if b, err := strconv.ParseBool(strings.TrimSpace(f.value)); err == nil && b {
			display = "[x] true"
			displayStyle = lipgloss.NewStyle().Foreground(cEmerald).Background(bg)
		} else {
			display = "[ ] false"
			displayStyle = lipgloss.NewStyle().Foreground(cMuted).Background(bg)
		}
	case isEnum:
		// Always show cycle arrows so the value reads as a selector; the
		// styled content below recolors them (dim unfocused, bright focused).
		display = "◀ " + f.value + " ▶"
	case isConfigSecretKey(f.key) && !m.configRevealSecret:
		display = maskConfigSecretValue(f.value)
	}
	value := sanitizeConfigLine(display)
	var content string
	if isEnum && innerW >= 6 {
		// Cycle arrows: dim when unfocused, accent when focused.
		arrowFg := color.Color(cDim)
		if focused {
			arrowFg = cIndigo
		}
		arrowStyle := lipgloss.NewStyle().Foreground(arrowFg).Background(bg)
		val := tailFit(sanitizeConfigLine(f.value), innerW-4)
		pad := max(0, innerW-4-lipgloss.Width(val))
		content = arrowStyle.Render("◀ ") + displayStyle.Render(val) +
			arrowStyle.Render(" ▶") + bgStyle.Render(strings.Repeat(" ", pad))
	} else if focused && !typed {
		cursor := lipgloss.NewStyle().Foreground(cIndigo).Background(bg).Render("█")
		cursorW := lipgloss.Width(cursor)
		avail := max(0, innerW-cursorW)
		vis := tailFit(value, avail)
		pad := max(0, innerW-lipgloss.Width(vis)-cursorW)
		content = displayStyle.Render(vis) + cursor + bgStyle.Render(strings.Repeat(" ", pad))
	} else {
		vis := tailFit(value, innerW)
		pad := max(0, innerW-lipgloss.Width(vis))
		content = displayStyle.Render(vis) + bgStyle.Render(strings.Repeat(" ", pad))
	}
	box := borderStyle.Render("│") + content + borderStyle.Render("│")
	return prefix + label + " " + box
}

// tailFit returns the rightmost portion of s that fits in n columns, so the
// cursor and the end of a long value stay visible.
func tailFit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= n {
		return s
	}
	rs := []rune(s)
	w := 0
	i := len(rs)
	for i > 0 {
		rw := lipgloss.Width(string(rs[i-1]))
		if w+rw > n {
			break
		}
		w += rw
		i--
	}
	return string(rs[i:])
}

// sanitizeConfigLine expands tabs and strips terminal control sequences so a
// config line renders on exactly one row without breaking the grid.
func sanitizeConfigLine(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\t", "    ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\r' || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
