package tui

import (
	"fmt"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
)

// promptsGeometry holds the shared layout geometry for rendering, keys, and
// mouse hit-testing on the Prompts tab.
type promptsGeometry struct {
	ok             bool
	x, y, w, h     int // outer panel
	ix, iy, iw, ih int // inner panel
	leftX, leftW   int
	rightX, rightW int
	headerY        int
	bodyY, bodyH   int
	statusY        int // bottom inner row for the editor status line, or -1
}

// promptsPanelBounds returns the outer rectangle of the Prompts panel.
func (m Model) promptsPanelBounds() (x, y, w, h int) {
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

// promptsLayout computes the two-column inner layout: a ~25% file list with
// a 22-cell minimum and the remaining width for the editor.
func (m Model) promptsLayout() promptsGeometry {
	var g promptsGeometry
	g.x, g.y, g.w, g.h = m.promptsPanelBounds()
	if g.w < 5 || g.h < 4 {
		return g
	}
	g.ix, g.iy, g.iw, g.ih = g.x+1, g.y+1, g.w-2, g.h-2
	if g.iw < 5 || g.ih < 2 {
		return g
	}
	g.leftW = g.iw / 4
	if g.leftW < 22 {
		g.leftW = 22
	}
	if g.leftW > g.iw-2 {
		g.leftW = g.iw - 2
	}
	if g.leftW < 1 {
		return g
	}
	g.rightW = g.iw - g.leftW - 1
	if g.rightW < 1 {
		return g
	}
	g.leftX = g.ix
	g.rightX = g.ix + g.leftW + 1
	g.headerY = g.iy
	g.bodyY = g.iy + 1
	g.statusY = -1
	if g.ih >= 3 {
		// Reserve the bottom inner row for the editor status line.
		g.bodyH = g.ih - 2
		g.statusY = g.bodyY + g.bodyH
	} else {
		g.bodyH = g.ih - 1
	}
	if g.bodyH < 0 {
		g.bodyH = 0
	}
	g.ok = true
	return g
}

// ensurePromptsVisible adjusts scroll so focus stays inside a listH-row window.
func ensurePromptsVisible(focus, scroll, listH, n int) int {
	if listH <= 0 {
		return scroll
	}
	if focus < scroll {
		scroll = focus
	}
	if focus >= scroll+listH {
		scroll = focus - listH + 1
	}
	return clampInt(scroll, 0, max(0, n-listH))
}

// promptTextStyle returns the logical line's syntax tint: indigo for
// markdown headings, violet for XML-looking lines, terminal text otherwise.
func promptTextStyle(line string) lipgloss.Style {
	trimmed := strings.TrimLeft(line, " \t")
	switch {
	case strings.HasPrefix(trimmed, "#"):
		return lipgloss.NewStyle().Foreground(cIndigo)
	case strings.HasPrefix(trimmed, "<") && strings.Contains(trimmed, ">"):
		return lipgloss.NewStyle().Foreground(cViolet)
	default:
		return lipgloss.NewStyle().Foreground(cText)
	}
}

// promptsEditorTextWidth returns the editor content width: right pane width
// minus the line-number gutter (or the full width when no gutter fits).
func (m Model) promptsEditorTextWidth() int { return m.promptsEditorTextWidthFor(m.promptsLayout()) }

// promptsEditorTextWidthFor is promptsEditorTextWidth for a given layout.
func (m Model) promptsEditorTextWidthFor(l promptsGeometry) int {
	if !l.ok || l.rightW <= 0 {
		return 0
	}
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	tw := l.rightW - gw
	if tw < 1 {
		return l.rightW
	}
	return tw
}

// renderPrompts draws the Prompts tab: sorted *.md file list on the left and a
// multi-line text editor with line numbers and cursor on the right.
func (m Model) renderPrompts(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	title := ""
	titleFg := cMuted
	if m.promptsDirty {
		title = "* Unsaved changes"
		titleFg = cAmber
	}
	g.panelPill(x, y, w, h, title, cPillBg, titleFg, false)
	if m.promptsStatus != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if m.promptsStatusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		g.put(x+2, y+h-1, truncateStyled(style.Render(m.promptsStatus), max(0, w-4)))
	}
	for _, p := range m.promptsPills() {
		g.put(p.hit.x, p.hit.y, p.rendered)
	}

	l := m.promptsLayout()
	if !l.ok {
		return
	}
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	for row := 0; row < l.ih; row++ {
		g.put(l.leftX+l.leftW, l.iy+row, sepStyle.Render("│"))
	}

	g.put(l.leftX, l.headerY, sectionDivider(fmt.Sprintf("Files · %d", len(m.promptsFiles)), l.leftW))
	editorTitle := "Select a prompt"
	if m.promptsCurrent != "" {
		editorTitle = sanitizeText(m.promptsCurrent)
		if size, ok := m.promptsSelectedFileSize(); ok {
			meta := fmt.Sprintf("%d B", size)
			if size >= 1024 {
				meta = fmt.Sprintf("%d B (%.1f KB)", size, float64(size)/1024.0)
			}
			editorTitle += " · " + meta
		}
	}
	g.put(l.rightX, l.headerY, sectionDivider(editorTitle, l.rightW))

	// Left column: sorted file list.
	if len(m.promptsFiles) == 0 {
		msg := dimHint.Render("no .md prompts")
		if !m.promptsLoaded {
			msg = dimHint.Render("loading…")
		} else if m.promptsErr != "" {
			msg = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.promptsErr))
		}
		if l.bodyH > 0 {
			g.put(l.leftX, l.bodyY, fitStyled(msg, l.leftW))
		}
	} else {
		scroll := clampInt(m.promptsListScroll, 0, max(0, len(m.promptsFiles)-max(1, l.bodyH)))
		for row := 0; row < l.bodyH; row++ {
			idx := scroll + row
			if idx >= len(m.promptsFiles) {
				break
			}
			line := m.renderPromptsFileRow(m.promptsFiles[idx], idx == m.promptsFocus)
			g.put(l.leftX, l.bodyY+row, fitStyled(line, l.leftW))
		}
		// No standalone file-size row: the size lives in the editor header.
	}

	// Right column: editor.
	if m.promptsErr != "" {
		msg := lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.promptsErr))
		if l.bodyH > 0 {
			g.put(l.rightX, l.bodyY, fitStyled(msg, l.rightW))
		}
		return
	}
	if !m.promptsLoaded {
		if l.bodyH > 0 {
			g.put(l.rightX, l.bodyY, fitStyled(dimHint.Render("prompts not loaded"), l.rightW))
		}
		return
	}
	if m.promptsCurrent == "" {
		if l.bodyH > 0 {
			g.put(l.rightX, l.bodyY, fitStyled(dimHint.Render("select a prompt file"), l.rightW))
		}
		return
	}
	if l.bodyH <= 0 && l.statusY < 0 {
		return
	}

	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	digits := clampInt(gw-3, 0, 12)
	textW := l.rightW - gw
	if textW < 1 {
		textW = l.rightW
		gw = 0
	}
	rows := m.promptVisualRows(textW)
	scroll := clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
	lineNumStyle := lipgloss.NewStyle().Foreground(cDim)
	curNumStyle := lipgloss.NewStyle().Foreground(cText)
	gutterSepStyle := lipgloss.NewStyle().Foreground(cBorder)
	cursorVisRow, _ := -1, 0
	if len(rows) > 0 {
		cursorVisRow, _ = promptCursorVisualRow(rows, clampInt(m.promptsCursorRow, 0, max(0, len(m.promptsLines)-1)), m.promptsCursorCol)
	}
	for row := 0; row < l.bodyH; row++ {
		visIdx := scroll + row
		if visIdx >= len(rows) {
			break
		}
		vr := rows[visIdx]
		idx := vr.lineIdx
		isCurrent := idx == m.promptsCursorRow
		var gutter string
		if gw > 0 {
			if vr.isFirst {
				numStyle := lineNumStyle
				if isCurrent {
					numStyle = curNumStyle
				}
				num := fmt.Sprintf("%*d", digits, idx+1)
				gutter = numStyle.Render(num) + " " + gutterSepStyle.Render("│") + " "
			} else {
				blank := strings.Repeat(" ", max(0, digits))
				gutter = blank + " " + gutterSepStyle.Render("│") + " "
			}
		}
		showCursorHere := isCurrent && visIdx == cursorVisRow
		selStart, selEnd := -1, -1
		if m.promptsSelActive && m.promptsSelDragging {
			sRow, sCol, eRow, eCol := m.promptsSelBounds()
			if idx >= sRow && idx <= eRow {
				selStart, selEnd = 0, len([]rune(m.promptsLines[idx]))
				if idx == sRow {
					selStart = sCol
				}
				if idx == eRow {
					selEnd = eCol
				}
			}
		}
		editorLine := renderPromptEditorSegment(
			m.promptsLines[idx],
			vr.start,
			vr.end,
			m.promptsCursorCol,
			showCursorHere,
			textW,
			selStart,
			selEnd,
		)
		g.put(l.rightX, l.bodyY+row, fitStyled(gutter+editorLine, l.rightW))
	}

	// Editor status line on the reserved bottom inner row of the right pane.
	if l.statusY >= 0 {
		row := 0
		col := 0
		if len(m.promptsLines) > 0 {
			row = clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
			col = clampInt(m.promptsCursorCol, 0, len([]rune(m.promptsLines[row])))
		}
		content := strings.Join(m.promptsLines, "\n")
		totalChars := len([]rune(content))
		tokens := totalChars / 4
		if content != "" && tokens < 1 {
			tokens = 1
		}
		status := fmt.Sprintf("Ln %d, Col %d  ·  %d lines  ·  ~%d tokens", row+1, col+1, len(m.promptsLines), tokens)
		statusLine := lipgloss.NewStyle().Foreground(cDim).Render(status)
		g.put(l.rightX, l.statusY, fitStyled(statusLine, l.rightW))
	}
}

// renderPromptsFileRow renders one selectable file row in the left list.
func (m Model) renderPromptsFileRow(name string, selected bool) string {
	if selected {
		marker := lipgloss.NewStyle().Foreground(cDim).Render("· ")
		nameStyle := lipgloss.NewStyle().Foreground(cBright)
		return marker + nameStyle.Render(sanitizeText(name))
	}
	prefix := "  "
	style := lipgloss.NewStyle().Foreground(cText)
	return prefix + style.Render(sanitizeText(name))
}

// renderPromptEditorSegment renders one soft-wrapped visual segment
// [start,end) of a logical line: tab expansion, the logical line's syntax
// tint, and a highlighted cursor cell when the cursor falls on this
// segment. When selStart >= 0 the runes in [selStart,selEnd) of the logical
// line get the Dracula selection background instead (rendered only inside
// the returned editor text cells, so the highlight can never bleed into
// the gutter or the file-list sidebar). No ellipsis truncation: segments
// never exceed width cells.
func renderPromptEditorSegment(line string, start, end, cursorCol int, isCursor bool, width int, selStart, selEnd int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(line)
	start = clampInt(start, 0, len(runes))
	end = clampInt(end, start, len(runes))
	cursorCol = clampInt(cursorCol, 0, len(runes))
	if selStart >= 0 {
		selStart = clampInt(selStart, 0, len(runes))
		selEnd = clampInt(selEnd, selStart, len(runes))
	}
	textStyle := promptTextStyle(line)
	cursorStyle := lipgloss.NewStyle().Foreground(cBg).Background(cCyan)
	selStyle := lipgloss.NewStyle().Foreground(cText).Background(cPillBg)
	type editorCell struct {
		text   string
		style  lipgloss.Style
		cursor bool
	}
	var cells []editorCell
	col := 0
	for i := start; i < end && i < len(runes); i++ {
		r := runes[i]
		sel := selStart >= 0 && i >= selStart && i < selEnd
		switch {
		case r == '\r':
			continue
		case r == '\t':
			for k := 0; k < 4; k++ {
				style := textStyle
				cur := isCursor && i == cursorCol && k == 0
				if sel {
					style = selStyle
				} else if cur {
					style = cursorStyle
				}
				cells = append(cells, editorCell{text: " ", style: style, cursor: cur})
				col++
				_ = col
			}
		case unicode.IsControl(r):
			continue
		default:
			style := textStyle
			cur := isCursor && i == cursorCol
			if sel {
				style = selStyle
			} else if cur {
				style = cursorStyle
			}
			cells = append(cells, editorCell{text: string(r), style: style, cursor: cur})
		}
	}
	// Trailing block cell: the cursor is at the very end of the logical
	// line, or sits on the space skipped at this segment's soft-wrap break.
	if isCursor && cursorCol == end {
		tstyle := cursorStyle
		if selStart >= 0 && cursorCol >= selStart && cursorCol < selEnd {
			tstyle = selStyle
		}
		cells = append(cells, editorCell{text: " ", style: tstyle, cursor: true})
	}
	var b strings.Builder
	for _, cell := range cells {
		b.WriteString(cell.style.Render(cell.text))
	}
	return fitStyled(b.String(), width)
}
