package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// promptsGeometry holds the shared layout geometry for rendering, keys, and
// mouse hit-testing on the Prompts tab.
type promptsGeometry struct {
	ok                                      bool
	x, y, width, height                     int // outer panel
	innerX, innerY, innerWidth, innerHeight int // inner panel
	leftX, leftWidth                        int
	rightX, rightWidth                      int
	headerY                                 int
	bodyY, bodyHeight                       int
	statusY                                 int // bottom inner row for the editor status line, or -1
}

// promptsPanelBounds returns the outer rectangle of the Prompts panel.
func (model Model) promptsPanelBounds() (x, y, width, height int) {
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

// promptsLayout computes the two-column inner layout: a ~25% file list with
// a 22-cell minimum and the remaining width for the editor.
func (model Model) promptsLayout() promptsGeometry {
	var geometry promptsGeometry
	geometry.x, geometry.y, geometry.width, geometry.height = model.promptsPanelBounds()
	if geometry.width < 5 || geometry.height < 4 {
		return geometry
	}
	geometry.innerX, geometry.innerY, geometry.innerWidth, geometry.innerHeight = geometry.x+1, geometry.y+1, geometry.width-2, geometry.height-2
	if geometry.innerWidth < 5 || geometry.innerHeight < 2 {
		return geometry
	}
	geometry.leftWidth = geometry.innerWidth / 4
	if geometry.leftWidth < 22 {
		geometry.leftWidth = 22
	}
	if geometry.leftWidth > geometry.innerWidth-2 {
		geometry.leftWidth = geometry.innerWidth - 2
	}
	if geometry.leftWidth < 1 {
		return geometry
	}
	geometry.rightWidth = geometry.innerWidth - geometry.leftWidth - 1
	if geometry.rightWidth < 1 {
		return geometry
	}
	geometry.leftX = geometry.innerX
	geometry.rightX = geometry.innerX + geometry.leftWidth + 1
	geometry.headerY = geometry.innerY
	geometry.bodyY = geometry.innerY + 1
	geometry.statusY = -1
	if geometry.innerHeight >= 3 {
		// Reserve the bottom inner row for the editor status line.
		geometry.bodyHeight = geometry.innerHeight - 2
		geometry.statusY = geometry.bodyY + geometry.bodyHeight
	} else {
		geometry.bodyHeight = geometry.innerHeight - 1
	}
	if geometry.bodyHeight < 0 {
		geometry.bodyHeight = 0
	}
	geometry.ok = true
	return geometry
}

// ensurePromptsVisible adjusts scroll so focus stays inside a listH-row window.
func ensurePromptsVisible(focus, scroll, listHeight, count int) int {
	if listHeight <= 0 {
		return scroll
	}
	if focus < scroll {
		scroll = focus
	}
	if focus >= scroll+listHeight {
		scroll = focus - listHeight + 1
	}
	return clampInt(scroll, 0, max(0, count-listHeight))
}

// promptsEditorTextWidth returns the editor content width: right pane width
// minus the line-number gutter (or the full width when no gutter fits).
func (model Model) promptsEditorTextWidth() int {
	return model.promptsEditorTextWidthFor(model.promptsLayout())
}

// promptsEditorTextWidthFor is promptsEditorTextWidth for a given layout.
func (model Model) promptsEditorTextWidthFor(layout promptsGeometry) int {
	if !layout.ok || layout.rightWidth <= 0 {
		return 0
	}
	gutterWidth := promptsGutterWidth(len(model.promptsLines), layout.rightWidth)
	textWidth := layout.rightWidth - gutterWidth
	if textWidth < 1 {
		return layout.rightWidth
	}
	return textWidth
}

// renderPrompts draws the Prompts tab: sorted *.md file list on the left and a
// multi-line text editor with line numbers and cursor on the right.
func (model Model) renderPrompts(canvas *grid, x, y, width, height int) {
	if width < 2 || height < 2 {
		return
	}
	title := ""
	titleFg := cMuted
	if model.promptsDirty {
		title = "* Unsaved changes"
		titleFg = cAmber
	}
	canvas.panelPill(x, y, width, height, title, cPillBg, titleFg, false)
	if model.promptsStatus != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if model.promptsStatusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		canvas.put(x+2, y+height-1, truncateStyled(style.Render(model.promptsStatus), max(0, width-4)))
	}
	for _, pill := range model.promptsPills() {
		canvas.put(pill.hit.x, pill.hit.y, pill.rendered)
	}

	layout := model.promptsLayout()
	if !layout.ok {
		return
	}
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	for row := 0; row < layout.innerHeight; row++ {
		canvas.put(layout.leftX+layout.leftWidth, layout.innerY+row, sepStyle.Render("│"))
	}

	canvas.put(layout.leftX, layout.headerY, sectionDivider(fmt.Sprintf("Files · %d", len(model.promptsFiles)), layout.leftWidth))
	editorTitle := "Select a prompt"
	if model.promptsCurrent != "" {
		editorTitle = sanitizeText(model.promptsCurrent)
		if size, ok := model.promptsSelectedFileSize(); ok {
			meta := fmt.Sprintf("%d B", size)
			if size >= 1024 {
				meta = fmt.Sprintf("%d B (%.1f KB)", size, float64(size)/1024.0)
			}
			editorTitle += " · " + meta
		}
	}
	canvas.put(layout.rightX, layout.headerY, sectionDivider(editorTitle, layout.rightWidth))

	// Left column: sorted file list.
	if len(model.promptsFiles) == 0 {
		message := dimHint.Render("no .md prompts")
		if !model.promptsLoaded {
			message = dimHint.Render("loading…")
		} else if model.promptsErr != "" {
			message = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(model.promptsErr))
		}
		if layout.bodyHeight > 0 {
			canvas.put(layout.leftX, layout.bodyY, fitStyled(message, layout.leftWidth))
		}
	} else {
		scroll := clampInt(model.promptsListScroll, 0, max(0, len(model.promptsFiles)-max(1, layout.bodyHeight)))
		for row := 0; row < layout.bodyHeight; row++ {
			index := scroll + row
			if index >= len(model.promptsFiles) {
				break
			}
			line := model.renderPromptsFileRow(model.promptsFiles[index], index == model.promptsFocus)
			canvas.put(layout.leftX, layout.bodyY+row, fitStyled(line, layout.leftWidth))
		}
		// No standalone file-size row: the size lives in the editor header.
	}

	// Right column: editor.
	if model.promptsErr != "" {
		message := lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(model.promptsErr))
		if layout.bodyHeight > 0 {
			canvas.put(layout.rightX, layout.bodyY, fitStyled(message, layout.rightWidth))
		}
		return
	}
	if !model.promptsLoaded {
		if layout.bodyHeight > 0 {
			canvas.put(layout.rightX, layout.bodyY, fitStyled(dimHint.Render("prompts not loaded"), layout.rightWidth))
		}
		return
	}
	if model.promptsCurrent == "" {
		if layout.bodyHeight > 0 {
			canvas.put(layout.rightX, layout.bodyY, fitStyled(dimHint.Render("select a prompt file"), layout.rightWidth))
		}
		return
	}
	if layout.bodyHeight <= 0 && layout.statusY < 0 {
		return
	}

	gutterWidth := promptsGutterWidth(len(model.promptsLines), layout.rightWidth)
	digits := clampInt(gutterWidth-3, 0, 12)
	textWidth := layout.rightWidth - gutterWidth
	if textWidth < 1 {
		textWidth = layout.rightWidth
		gutterWidth = 0
	}
	rows := model.promptVisualRows(textWidth)
	scroll := clampInt(model.promptsScroll, 0, max(0, len(rows)-layout.bodyHeight))
	lineNumStyle := lipgloss.NewStyle().Foreground(cDim)
	curNumStyle := lipgloss.NewStyle().Foreground(cText)
	gutterSepStyle := lipgloss.NewStyle().Foreground(cBorder)
	cursorVisRow, _ := -1, 0
	if len(rows) > 0 {
		cursorVisRow, _ = promptCursorVisualRow(rows, clampInt(model.promptsCursorRow, 0, max(0, len(model.promptsLines)-1)), model.promptsCursorCol)
	}
	for row := 0; row < layout.bodyHeight; row++ {
		visIdx := scroll + row
		if visIdx >= len(rows) {
			break
		}
		visualRow := rows[visIdx]
		index := visualRow.lineIdx
		isCurrent := index == model.promptsCursorRow
		var gutter string
		if gutterWidth > 0 {
			if visualRow.isFirst {
				numStyle := lineNumStyle
				if isCurrent {
					numStyle = curNumStyle
				}
				num := fmt.Sprintf("%*d", digits, index+1)
				gutter = numStyle.Render(num) + " " + gutterSepStyle.Render("│") + " "
			} else {
				blank := strings.Repeat(" ", max(0, digits))
				gutter = blank + " " + gutterSepStyle.Render("│") + " "
			}
		}
		showCursorHere := isCurrent && visIdx == cursorVisRow
		selStart, selEnd := -1, -1
		if model.promptsSelActive && model.promptsSelDragging {
			sRow, sCol, eRow, eCol := model.promptsSelectionBounds()
			if index >= sRow && index <= eRow {
				selStart, selEnd = 0, len([]rune(model.promptsLines[index]))
				if index == sRow {
					selStart = sCol
				}
				if index == eRow {
					selEnd = eCol
				}
			}
		}
		editorLine := renderPromptEditorSegment(
			model.promptsLines[index],
			visualRow.start,
			visualRow.end,
			model.promptsCursorCol,
			showCursorHere,
			textWidth,
			selStart,
			selEnd,
		)
		canvas.put(layout.rightX, layout.bodyY+row, fitStyled(gutter+editorLine, layout.rightWidth))
	}

	// Editor status line on the reserved bottom inner row of the right pane.
	if layout.statusY >= 0 {
		row := 0
		col := 0
		if len(model.promptsLines) > 0 {
			row = clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
			col = clampInt(model.promptsCursorCol, 0, len([]rune(model.promptsLines[row])))
		}
		content := strings.Join(model.promptsLines, "\n")
		totalChars := len([]rune(content))
		tokens := totalChars / 4
		if content != "" && tokens < 1 {
			tokens = 1
		}
		status := fmt.Sprintf("Ln %d, Col %d  ·  %d lines  ·  ~%d tokens", row+1, col+1, len(model.promptsLines), tokens)
		statusLine := lipgloss.NewStyle().Foreground(cDim).Render(status)
		canvas.put(layout.rightX, layout.statusY, fitStyled(statusLine, layout.rightWidth))
	}
}
