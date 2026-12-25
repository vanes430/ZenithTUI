package tui

// movePromptsCursor moves the editor cursor by dRow visual rows or dCol
// columns. Vertical motion steps through soft-wrapped visual rows at the
// current editor width (clamping the visual column offset to the target
// segment) and falls back to logical-line motion when the width is
// unknown; horizontal motion past start/end wraps to the adjacent line.
func (model *Model) movePromptsCursor(dRow, dCol int) {
	if len(model.promptsLines) == 0 {
		return
	}
	row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	runes := []rune(model.promptsLines[row])
	col := clampInt(model.promptsCursorCol, 0, len(runes))
	if dRow != 0 {
		textWidth := model.promptsEditorTextWidth()
		if textWidth >= 1 {
			rows := model.promptVisualRows(textWidth)
			if len(rows) > 0 {
				visRow, visOff := promptCursorVisualRow(rows, row, col)
				target := clampInt(visRow+dRow, 0, len(rows)-1)
				tvr := rows[target]
				trunes := []rune(model.promptsLines[tvr.lineIdx])
				tcol := tvr.start + visOff
				if tcol > tvr.end {
					tcol = tvr.end
				}
				model.promptsCursorRow = tvr.lineIdx
				model.promptsCursorCol = clampInt(tcol, 0, len(trunes))
				return
			}
		}
		row = clampInt(row+dRow, 0, len(model.promptsLines)-1)
		lineRunes := []rune(model.promptsLines[row])
		if col > len(lineRunes) {
			col = len(lineRunes)
		}
	} else if dCol != 0 {
		col += dCol
		if col < 0 {
			if row > 0 {
				row--
				col = len([]rune(model.promptsLines[row]))
			} else {
				col = 0
			}
		} else if col > len(runes) {
			if row < len(model.promptsLines)-1 {
				row++
				col = 0
			} else {
				col = len(runes)
			}
		}
	}
	model.promptsCursorRow = row
	model.promptsCursorCol = col
}

// insertPromptRune inserts r at the editor cursor.
func (model *Model) insertPromptRune(char rune) {
	if len(model.promptsLines) == 0 {
		model.promptsLines = []string{""}
		model.promptsCursorRow = 0
		model.promptsCursorCol = 0
	}
	row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	runes := []rune(model.promptsLines[row])
	col := clampInt(model.promptsCursorCol, 0, len(runes))
	next := make([]rune, 0, len(runes)+1)
	next = append(next, runes[:col]...)
	next = append(next, char)
	next = append(next, runes[col:]...)
	model.promptsLines[row] = string(next)
	model.promptsDirty = true
	model.promptsCursorRow = row
	model.promptsCursorCol = col + 1
}

// insertPromptNewline splits the current line at the cursor.
func (model *Model) insertPromptNewline() {
	model.promptsDirty = true
	if len(model.promptsLines) == 0 {
		model.promptsLines = []string{"", ""}
		model.promptsCursorRow = 1
		model.promptsCursorCol = 0
		return
	}
	row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	runes := []rune(model.promptsLines[row])
	col := clampInt(model.promptsCursorCol, 0, len(runes))
	lines := make([]string, len(model.promptsLines)+1)
	copy(lines, model.promptsLines[:row+1])
	lines[row] = string(runes[:col])
	lines[row+1] = string(runes[col:])
	copy(lines[row+2:], model.promptsLines[row+1:])
	model.promptsLines = lines
	model.promptsCursorRow = row + 1
	model.promptsCursorCol = 0
}

// deletePromptBackward deletes the rune before the cursor or joins with the
// previous line when the cursor is at column zero.
func (model *Model) deletePromptBackward() {
	if len(model.promptsLines) == 0 {
		return
	}
	row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	runes := []rune(model.promptsLines[row])
	col := clampInt(model.promptsCursorCol, 0, len(runes))
	if col > 0 {
		next := make([]rune, 0, len(runes)-1)
		next = append(next, runes[:col-1]...)
		next = append(next, runes[col:]...)
		model.promptsLines[row] = string(next)
		model.promptsDirty = true
		model.promptsCursorRow = row
		model.promptsCursorCol = col - 1
		return
	}
	if row == 0 {
		model.promptsCursorCol = 0
		return
	}
	prev := []rune(model.promptsLines[row-1])
	merged := make([]rune, 0, len(prev)+len(runes))
	merged = append(merged, prev...)
	merged = append(merged, runes...)
	model.promptsLines[row-1] = string(merged)
	model.promptsLines = append(model.promptsLines[:row], model.promptsLines[row+1:]...)
	model.promptsDirty = true
	model.promptsCursorRow = row - 1
	model.promptsCursorCol = len(prev)
}

// deletePromptForward deletes the rune under the cursor or joins with the
// next line when the cursor is at the end of the current line.
func (model *Model) deletePromptForward() {
	if len(model.promptsLines) == 0 {
		return
	}
	row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	runes := []rune(model.promptsLines[row])
	col := clampInt(model.promptsCursorCol, 0, len(runes))
	if col < len(runes) {
		next := make([]rune, 0, len(runes)-1)
		next = append(next, runes[:col]...)
		next = append(next, runes[col+1:]...)
		model.promptsLines[row] = string(next)
		model.promptsDirty = true
		return
	}
	if row >= len(model.promptsLines)-1 {
		return
	}
	merged := append(runes, []rune(model.promptsLines[row+1])...)
	model.promptsLines[row] = string(merged)
	model.promptsDirty = true
	model.promptsLines = append(model.promptsLines[:row+1], model.promptsLines[row+2:]...)
}

// ensurePromptsCursorVisible scrolls the editor so the cursor's visual row
// stays inside the visible text area. promptsScroll is a visual-row index
// (wrapped lines occupy several rows), so the cursor is mapped through the
// soft-wrap row map at the current editor width.
func (model *Model) ensurePromptsCursorVisible() {
	if len(model.promptsLines) == 0 {
		return
	}
	model.promptsCursorRow = clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	lineRunes := []rune(model.promptsLines[model.promptsCursorRow])
	model.promptsCursorCol = clampInt(model.promptsCursorCol, 0, len(lineRunes))
	layout := model.promptsLayout()
	if !layout.ok || layout.bodyHeight <= 0 {
		return
	}
	model.promptsHScroll = 0
	textWidth := model.promptsEditorTextWidthFor(layout)
	if textWidth < 1 {
		return
	}
	rows := model.promptVisualRows(textWidth)
	if len(rows) == 0 {
		return
	}
	visRow, _ := promptCursorVisualRow(rows, model.promptsCursorRow, model.promptsCursorCol)
	model.promptsScroll = clampInt(model.promptsScroll, 0, max(0, len(rows)-layout.bodyHeight))
	if visRow < model.promptsScroll {
		model.promptsScroll = visRow
	}
	if visRow >= model.promptsScroll+layout.bodyHeight {
		model.promptsScroll = visRow - layout.bodyHeight + 1
	}
	model.promptsScroll = clampInt(model.promptsScroll, 0, max(0, len(rows)-layout.bodyHeight))
}
