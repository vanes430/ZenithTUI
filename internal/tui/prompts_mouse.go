package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// handlePromptsRightClick copies the current prompt when right-clicking
// inside the Prompts panel (mirrors the Logs right-click copy).
func (model Model) handlePromptsRightClick(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseRight {
		return model, nil
	}
	x, y, width, height := model.promptsPanelBounds()
	if message.X < x || message.X >= x+width || message.Y < y || message.Y >= y+height {
		return model, nil
	}
	return model.copyPrompt()
}

// promptsEditorPosAt maps a screen position to a logical (row, runeCol) in
// the Prompts editor, strictly clamped to the right editor pane's text
// region: ok is false outside the body rows or when there is nothing to
// edit, and the returned position never lands in the gutter, the left
// file-list sidebar, or outside the editor body. A pointer dragged above,
// below, left of, or right of the text area clamps to the corresponding
// edge instead of leaking out.
func (model Model) promptsEditorPosAt(x, y int) (row, col int, ok bool) {
	if model.promptsCurrent == "" || len(model.promptsLines) == 0 {
		return 0, 0, false
	}
	layout := model.promptsLayout()
	if !layout.ok || layout.bodyHeight <= 0 || layout.rightWidth <= 0 {
		return 0, 0, false
	}
	gutterWidth := promptsGutterWidth(len(model.promptsLines), layout.rightWidth)
	textWidth := layout.rightWidth - gutterWidth
	if textWidth < 1 {
		textWidth = layout.rightWidth
		gutterWidth = 0
	}
	rows := model.promptVisualRows(textWidth)
	if len(rows) == 0 {
		return 0, 0, false
	}
	scroll := clampInt(model.promptsScroll, 0, max(0, len(rows)-layout.bodyHeight))
	visRow := clampInt(scroll+(y-layout.bodyY), 0, len(rows)-1)
	visualRow := rows[visRow]
	targetDisp := clampInt(x-(layout.rightX+gutterWidth), 0, textWidth)
	runes := []rune(model.promptsLines[visualRow.lineIdx])
	return visualRow.lineIdx, clampInt(promptColumnAtDisplay(runes, visualRow.start, visualRow.end, targetDisp), 0, len(runes)), true
}

// handlePromptsMouseClick anchors a potential Prompts drag selection on a
// left press strictly inside the editor text area (not the file-list
// sidebar, not the gutter), placing the editor cursor at the pressed
// logical position. Presses elsewhere clear any pending selection. The
// cursor-placement-on-press is the editor-focus behavior; the matching
// release (handlePromptsMouse) only finalizes click vs. drag.
func (model Model) handlePromptsMouseClick(message tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseLeft {
		return model, nil
	}
	model.promptsSelActive = false
	model.promptsSelDragging = false
	layout := model.promptsLayout()
	if !layout.ok || layout.bodyHeight <= 0 {
		return model, nil
	}
	if message.X < layout.rightX || message.X >= layout.rightX+layout.rightWidth || message.Y < layout.bodyY || message.Y >= layout.bodyY+layout.bodyHeight {
		return model, nil
	}
	gutterWidth := promptsGutterWidth(len(model.promptsLines), layout.rightWidth)
	if message.X < layout.rightX+gutterWidth {
		return model, nil
	}
	row, col, ok := model.promptsEditorPosAt(message.X, message.Y)
	if !ok {
		return model, nil
	}
	model.promptsCursorRow = row
	model.promptsCursorCol = col
	model.promptsHScroll = 0
	model.ensurePromptsCursorVisible()
	model.promptsSelActive = true
	model.promptsSelDragging = false
	model.promptsSelAnchorRow = row
	model.promptsSelAnchorCol = col
	model.promptsSelEndRow = row
	model.promptsSelEndCol = col
	return model, nil
}

// handlePromptsMouseMotion extends an active Prompts drag selection while
// the left button is held. The end position is mapped through
// promptsEditorPosAt, so it is strictly clamped to the editor text area:
// dragging into the left sidebar or outside the pane clamps to the nearest
// text edge and never highlights or selects outside the editor.
func (model Model) handlePromptsMouseMotion(message tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if !model.promptsSelActive {
		return model, nil
	}
	row, col, ok := model.promptsEditorPosAt(message.X, message.Y)
	if !ok {
		return model, nil
	}
	model.promptsSelEndRow = row
	model.promptsSelEndCol = col
	if row != model.promptsSelAnchorRow || col != model.promptsSelAnchorCol {
		model.promptsSelDragging = true
	}
	return model, nil
}

// promptsSelectionBounds returns the Prompts selection endpoints normalized in
// reading order (start <= end by logical line, then column).
func (model Model) promptsSelectionBounds() (startRow, startCol, endRow, endCol int) {
	startRow, startCol = model.promptsSelAnchorRow, model.promptsSelAnchorCol
	endRow, endCol = model.promptsSelEndRow, model.promptsSelEndCol
	if startRow > endRow || (startRow == endRow && startCol > endCol) {
		startRow, endRow = endRow, startRow
		startCol, endCol = endCol, startCol
	}
	return startRow, startCol, endRow, endCol
}

// promptsSelectedText extracts the plain text of the current Prompts drag
// selection across logical lines: the first line runs from the selection
// start to its end, middle lines are taken whole, and the last line up to
// the selection end. Soft-wrap breaks inside a line contribute no
// characters, so wrapped rows copy accurately.
func (model Model) promptsSelectedText() string {
	if len(model.promptsLines) == 0 {
		return ""
	}
	startRow, startCol, endRow, endCol := model.promptsSelectionBounds()
	startRow = clampInt(startRow, 0, len(model.promptsLines)-1)
	endRow = clampInt(endRow, 0, len(model.promptsLines)-1)
	var out []string
	for row := startRow; row <= endRow; row++ {
		runes := []rune(model.promptsLines[row])
		from, to := 0, len(runes)
		if row == startRow {
			from = clampInt(startCol, 0, len(runes))
		}
		if row == endRow {
			to = clampInt(endCol, 0, len(runes))
		}
		if from > to {
			from = to
		}
		out = append(out, string(runes[from:to]))
	}
	return strings.Join(out, "\n")
}

// handlePromptsMouse handles left-click releases on the Prompts tab: the
// Save/Reload pills, the sorted file list, and clicks inside the editor
// (which place the cursor on the wrapped visual row's logical position).
func (model Model) handlePromptsMouse(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseLeft {
		return model, nil
	}
	for _, pill := range model.promptsPills() {
		if message.Y == pill.hit.y && message.X >= pill.hit.x && message.X < pill.hit.x+pill.hit.width {
			switch pill.action {
			case "reload":
				if model.guardDiscardUnsaved("reload") {
					return model, model.startPromptsLoad()
				}
			case "save":
				return model, model.startPromptSave()
			}
			return model, nil
		}
	}
	layout := model.promptsLayout()
	if !layout.ok || layout.bodyHeight <= 0 {
		return model, nil
	}
	if message.Y < layout.bodyY || message.Y >= layout.bodyY+layout.bodyHeight {
		return model, nil
	}
	if message.X >= layout.leftX && message.X < layout.leftX+layout.leftWidth {
		row := message.Y - layout.bodyY
		index := model.promptsListScroll + row
		if index >= 0 && index < len(model.promptsFiles) && index != model.promptsFocus {
			if model.guardDiscardUnsaved("switch-file") {
				return model, model.startPromptFileLoad(index)
			}
		}
		return model, nil
	}
	if message.X >= layout.rightX && message.X < layout.rightX+layout.rightWidth {
		if model.promptsCurrent == "" || len(model.promptsLines) == 0 {
			return model, nil
		}
		gutterWidth := promptsGutterWidth(len(model.promptsLines), layout.rightWidth)
		if message.X < layout.rightX+gutterWidth {
			return model, nil
		}
		row, col, ok := model.promptsEditorPosAt(message.X, message.Y)
		if !ok {
			return model, nil
		}
		// A single click (no drag) just places the cursor; the press in
		// handlePromptsMouseClick already anchored it here, so the
		// release keeps the cursor at the clicked position and touches
		// nothing else. Re-applying the mapped position also covers
		// releases delivered without a preceding press.
		model.promptsCursorRow = row
		model.promptsCursorCol = col
		model.promptsHScroll = 0
		model.ensurePromptsCursorVisible()
	}
	return model, nil
}

// handlePromptsWheel scrolls the hovered pane with the mouse wheel: the file
// list, or the editor's wrapped visual rows vertically. Horizontal wheel
// motion maps to the same vertical visual scroll because long lines now
// soft-wrap instead of scrolling sideways.
func (model Model) handlePromptsWheel(message tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if message.Y < tabHeight {
		return model, nil
	}
	layout := model.promptsLayout()
	if !layout.ok {
		return model, nil
	}
	if message.X >= layout.rightX && message.X < layout.rightX+layout.rightWidth {
		rows := model.promptVisualRows(model.promptsEditorTextWidthFor(layout))
		maxScroll := max(0, len(rows)-max(1, layout.bodyHeight))
		model.promptsHScroll = 0
		switch message.Button {
		case tea.MouseWheelUp, tea.MouseWheelLeft:
			model.promptsScroll = clampInt(model.promptsScroll-3, 0, maxScroll)
		case tea.MouseWheelDown, tea.MouseWheelRight:
			model.promptsScroll = clampInt(model.promptsScroll+3, 0, maxScroll)
		}
		return model, nil
	}
	if message.X >= layout.leftX && message.X < layout.leftX+layout.leftWidth {
		switch message.Button {
		case tea.MouseWheelUp:
			model.promptsListScroll = clampInt(model.promptsListScroll-3, 0, max(0, len(model.promptsFiles)-max(1, layout.bodyHeight)))
		case tea.MouseWheelDown:
			model.promptsListScroll = clampInt(model.promptsListScroll+3, 0, max(0, len(model.promptsFiles)-max(1, layout.bodyHeight)))
		}
	}
	return model, nil
}
