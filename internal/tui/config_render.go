package tui

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// configPanelBounds returns the outer rectangle of the Config panel.
func (model Model) configPanelBounds() (x, y, width, height int) {
	width = model.width
	if width <= 0 {
		width = 120
	}
	height = model.height
	if height <= 0 {
		height = 40
	}
	height -= tabHeight + model.footerHeight()
	if height < 0 {
		height = 0
	}
	return 0, tabHeight, width, height
}

// configInnerSize returns the usable Config content width and height.
func (model Model) configInnerSize() (innerWidth, innerHeight int) {
	_, _, width, height := model.configPanelBounds()
	if width < 3 || height < 2 {
		return 0, 0
	}
	return width - 2, height - 2
}

// configScrollLimit returns the maximum Config scroll offset.
func (model Model) configScrollLimit() int {
	_, innerHeight := model.configInnerSize()
	if innerHeight <= 0 {
		return 0
	}
	return max(0, len(configRows)-innerHeight)
}

// configPageStep is the number of lines pgup/pgdown scroll the Config panel.
func (model Model) configPageStep() int {
	_, innerHeight := model.configInnerSize()
	step := innerHeight / 2
	if step < 1 {
		step = 1
	}
	return step
}

// configPill is one action pill on the Config panel's bottom border.
type configPill struct {
	action   string
	rendered string
	hit      buttonHit
}

// configPills renders the Save, Reload, and Save & Restart pills right-aligned
// on the Config panel's bottom border and returns their exact screen hit boxes.
func (model Model) configPills() []configPill {
	x, y, width, height := model.configPanelBounds()
	if width < 2 || height < 2 {
		return nil
	}
	saveFg := cDim
	if model.configDirty {
		saveFg = cEmerald
	}
	definitions := []struct {
		label      string
		action     string
		foreground color.Color
	}{
		{"Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
		{"Save & Restart", "restart", cAmber},
	}
	rendered := make([]string, len(definitions))
	total := 0
	for i, definition := range definitions {
		rendered[i] = renderPill(cPillBg, definition.foreground, false, definition.label)
		total += lipgloss.Width(rendered[i])
		if i > 0 {
			total++
		}
	}
	by := y + height - 1
	cursor := x + width - 1 - total
	if cursor < x+1 {
		cursor = x + 1
	}
	var pills []configPill
	for i, definition := range definitions {
		pillWidth := lipgloss.Width(rendered[i])
		if cursor+pillWidth > x+width-1 {
			continue
		}
		pills = append(pills, configPill{
			action:   definition.action,
			rendered: rendered[i],
			hit:      buttonHit{x: cursor, y: by, width: pillWidth},
		})
		cursor += pillWidth + 1
	}
	return pills
}

// renderConfig draws the full-screen Config panel as an interactive form.
func (model Model) renderConfig(canvas *grid, x, y, width, height int) {
	if width < 2 || height < 2 {
		return
	}
	title := ""
	titleFg := cMuted
	if model.configDirty {
		title = "* Unsaved changes"
		titleFg = cAmber
	}
	innerX, innerY, innerWidth, innerHeight := canvas.panelPill(x, y, width, height, title, cPillBg, titleFg, false)
	if model.configStatus != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if model.configStatusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		canvas.put(x+2, y+height-1, truncateStyled(style.Render(model.configStatus), max(0, width-4)))
	}
	for _, pill := range model.configPills() {
		canvas.put(pill.hit.x, pill.hit.y, pill.rendered)
	}
	if innerWidth <= 0 || innerHeight <= 0 {
		return
	}
	if model.configErr != "" {
		message := lipgloss.NewStyle().Foreground(cRose).Render("config error: " + sanitizeText(model.configErr))
		canvas.put(innerX, innerY, fitStyled(message, innerWidth))
		return
	}
	if !model.configLoaded {
		canvas.put(innerX, innerY, fitStyled(dimHint.Render("config not loaded"), innerWidth))
		return
	}
	if len(model.configFields) == 0 {
		canvas.put(innerX, innerY, fitStyled(dimHint.Render("no config fields"), innerWidth))
		return
	}
	scroll := clampInt(model.configScroll, 0, max(0, len(configRows)-innerHeight))
	// Scroll indicator ("↑/↓ more" in cDim) on the bottom-left of the panel
	// border, so a bottom-border status message never overlaps it.
	if len(configRows) > innerHeight {
		above := scroll > 0
		below := scroll+innerHeight < len(configRows)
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
			if maxWidth := width - 4; maxWidth > 0 {
				if lipgloss.Width(styled) > maxWidth {
					styled = truncateStyled(styled, maxWidth)
				}
				canvas.put(x+2, y+height-1, styled)
			}
		}
	}
	labelWidth := configLabelWidth(innerWidth)
	for row := range innerHeight {
		index := scroll + row
		if index >= len(configRows) {
			break
		}
		configRow := configRows[index]
		switch configRow.kind {
		case configRowSection:
			canvas.put(innerX, innerY+row, fitStyled(sectionDivider(configRow.section, innerWidth), innerWidth))
		case configRowField:
			if configRow.fieldIdx < len(model.configFields) {
				canvas.put(innerX, innerY+row, fitStyled(model.renderConfigField(configRow.fieldIdx, labelWidth, innerWidth), innerWidth))
			}
		}
	}
}

// renderConfigField renders one labeled input row. The focused field uses
// calm text with a subtle border and a soft block cursor.
func (model Model) renderConfigField(fieldIdx, labelWidth, innerWidth int) string {
	field := model.configFields[fieldIdx]
	focused := fieldIdx == model.configFocus

	prefix := "  "
	labelStyle := lipgloss.NewStyle().Foreground(cMuted)
	if focused {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		labelStyle = lipgloss.NewStyle().Foreground(cBright)
	}
	label := fitStyled(labelStyle.Render(truncateStyled(field.key, labelWidth)), labelWidth)

	boxWidth := innerWidth - labelWidth - 1 - 2
	if boxWidth < 4 {
		return prefix + label
	}
	innerW := boxWidth - 2
	background := cSurface
	borderStyle := lipgloss.NewStyle().Foreground(cBorder)
	textStyle := lipgloss.NewStyle().Foreground(cText).Background(background)
	if focused {
		background = cPillBg
		borderStyle = lipgloss.NewStyle().Foreground(cDim)
		textStyle = lipgloss.NewStyle().Foreground(cBright).Background(background)
	}
	bgStyle := lipgloss.NewStyle().Background(background)

	isEnum := isConfigReasoningEffortKey(field.key)
	typed := field.isBool || isEnum
	displayStyle := textStyle
	display := field.value
	switch {
	case field.isBool:
		if enabled, err := strconv.ParseBool(strings.TrimSpace(field.value)); err == nil && enabled {
			display = "[x] true"
			displayStyle = lipgloss.NewStyle().Foreground(cEmerald).Background(background)
		} else {
			display = "[ ] false"
			displayStyle = lipgloss.NewStyle().Foreground(cMuted).Background(background)
		}
	case isEnum:
		// Always show cycle arrows so the value reads as a selector; the
		// styled content below recolors them (dim unfocused, bright focused).
		display = "◀ " + field.value + " ▶"
	case isConfigSecretKey(field.key) && !model.configRevealSecret:
		display = maskConfigSecretValue(field.value)
	}
	value := sanitizeConfigLine(display)
	var content string
	if isEnum && innerW >= 6 {
		// Cycle arrows: dim when unfocused, accent when focused.
		arrowFg := color.Color(cDim)
		if focused {
			arrowFg = cIndigo
		}
		arrowStyle := lipgloss.NewStyle().Foreground(arrowFg).Background(background)
		trimmedValue := tailFit(sanitizeConfigLine(field.value), innerW-4)
		pad := max(0, innerW-4-lipgloss.Width(trimmedValue))
		content = arrowStyle.Render("◀ ") + displayStyle.Render(trimmedValue) +
			arrowStyle.Render(" ▶") + bgStyle.Render(strings.Repeat(" ", pad))
	} else if focused && !typed {
		cursor := lipgloss.NewStyle().Foreground(cIndigo).Background(background).Render("█")
		cursorW := lipgloss.Width(cursor)
		available := max(0, innerW-cursorW)
		visibleText := tailFit(value, available)
		pad := max(0, innerW-lipgloss.Width(visibleText)-cursorW)
		content = displayStyle.Render(visibleText) + cursor + bgStyle.Render(strings.Repeat(" ", pad))
	} else {
		visibleText := tailFit(value, innerW)
		pad := max(0, innerW-lipgloss.Width(visibleText))
		content = displayStyle.Render(visibleText) + bgStyle.Render(strings.Repeat(" ", pad))
	}
	box := borderStyle.Render("│") + content + borderStyle.Render("│")
	return prefix + label + " " + box
}
