package tui

import (
	"fmt"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// sanitizeNoteLine strips terminal control/ANSI bytes for notes display while
// preserving indentation and tabs (tabs expand to 4 spaces).
func sanitizeNoteLine(line string) string {
	line = ansi.Strip(line)
	var b strings.Builder
	for _, char := range line {
		if char == '\t' {
			b.WriteString("    ")
			continue
		}
		if unicode.IsControl(char) {
			continue
		}
		b.WriteRune(char)
	}
	return b.String()
}

// renderManageNotes draws the full-screen group notes viewer/editor modal.
func (model Model) renderManageNotes(canvas *grid, x, y, width, height int) {
	if width < 2 || height < 2 {
		return
	}
	title := "Group Notes · " + model.manageNotes.groupName
	innerX, innerY, innerWidth, innerHeight := canvas.panelPill(x, y, width, height, title, cPillBg, cMuted, false)
	if innerWidth <= 0 || innerHeight <= 1 {
		return
	}
	// Header row: controls + status/updated info.
	statusText := model.manageNotes.status
	statusErr := model.manageNotes.statusErr
	if statusText == "" && model.manageNotes.updated != "" {
		statusText = "updated " + model.manageNotes.updated
	}
	header := lipgloss.NewStyle().Foreground(cMuted).Render("Ctrl+S save · Ctrl+X clear · Esc close  ")
	if statusText != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if statusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		header += style.Render(sanitizeText(statusText))
	}
	if model.manageNotes.dirty {
		header += lipgloss.NewStyle().Foreground(cAmber).Render("  * unsaved")
	}
	canvas.put(innerX, innerY, fitStyled(header, innerWidth))

	body := innerHeight - 1
	if body <= 0 {
		return
	}
	scroll := clampInt(model.manageNotes.scroll, 0, max(0, len(model.manageNotes.lines)-body))
	model.manageNotes.scroll = scroll
	gutterWidth := 6 // "%3d │ "
	textWidth := innerWidth - gutterWidth
	if textWidth < 1 {
		textWidth = 1
	}
	cursorStyle := lipgloss.NewStyle().Foreground(cBg).Background(cCyan)
	gutterStyle := lipgloss.NewStyle().Foreground(cDim)
	textStyle := lipgloss.NewStyle().Foreground(cText)
	for row := 0; row < body; row++ {
		lineIdx := scroll + row
		if lineIdx >= len(model.manageNotes.lines) {
			break
		}
		gutter := gutterStyle.Render(fmt.Sprintf("%3d │ ", lineIdx+1))
		lineRunes := []rune(sanitizeNoteLine(model.manageNotes.lines[lineIdx]))
		start := 0
		if lineIdx == model.manageNotes.cursorRow && model.manageNotes.cursorCol >= textWidth {
			start = model.manageNotes.cursorCol - textWidth + 1
		}
		if start > len(lineRunes) {
			start = len(lineRunes)
		}
		end := min(len(lineRunes), start+textWidth)
		var lineBuilder strings.Builder
		lineBuilder.WriteString(gutter)
		visibleCount := 0
		for i := start; i < end; i++ {
			if lineIdx == model.manageNotes.cursorRow && i == model.manageNotes.cursorCol {
				lineBuilder.WriteString(cursorStyle.Render(string(lineRunes[i])))
			} else {
				lineBuilder.WriteString(textStyle.Render(string(lineRunes[i])))
			}
			visibleCount++
		}
		if lineIdx == model.manageNotes.cursorRow && model.manageNotes.cursorCol >= len(lineRunes) && visibleCount < textWidth {
			lineBuilder.WriteString(cursorStyle.Render(" "))
		}
		canvas.put(innerX, innerY+1+row, fitStyled(lineBuilder.String(), innerWidth))
	}
}
