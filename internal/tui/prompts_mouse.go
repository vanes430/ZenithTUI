package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// handlePromptsRightClick copies the current prompt when right-clicking
// inside the Prompts panel (mirrors the Logs right-click copy).
func (m Model) handlePromptsRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseRight {
		return m, nil
	}
	x, y, w, h := m.promptsPanelBounds()
	if msg.X < x || msg.X >= x+w || msg.Y < y || msg.Y >= y+h {
		return m, nil
	}
	return m.copyPrompt()
}

// promptsEditorPosAt maps a screen position to a logical (row, runeCol) in
// the Prompts editor, strictly clamped to the right editor pane's text
// region: ok is false outside the body rows or when there is nothing to
// edit, and the returned position never lands in the gutter, the left
// file-list sidebar, or outside the editor body. A pointer dragged above,
// below, left of, or right of the text area clamps to the corresponding
// edge instead of leaking out.
func (m Model) promptsEditorPosAt(x, y int) (row, col int, ok bool) {
	if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
		return 0, 0, false
	}
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 || l.rightW <= 0 {
		return 0, 0, false
	}
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	textW := l.rightW - gw
	if textW < 1 {
		textW = l.rightW
		gw = 0
	}
	rows := m.promptVisualRows(textW)
	if len(rows) == 0 {
		return 0, 0, false
	}
	scroll := clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
	visRow := clampInt(scroll+(y-l.bodyY), 0, len(rows)-1)
	vr := rows[visRow]
	targetDisp := clampInt(x-(l.rightX+gw), 0, textW)
	runes := []rune(m.promptsLines[vr.lineIdx])
	return vr.lineIdx, clampInt(promptColAtDisplay(runes, vr.start, vr.end, targetDisp), 0, len(runes)), true
}

// handlePromptsMouseClick anchors a potential Prompts drag selection on a
// left press strictly inside the editor text area (not the file-list
// sidebar, not the gutter), placing the editor cursor at the pressed
// logical position. Presses elsewhere clear any pending selection. The
// cursor-placement-on-press is the editor-focus behavior; the matching
// release (handlePromptsMouse) only finalizes click vs. drag.
func (m Model) handlePromptsMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	m.promptsSelActive = false
	m.promptsSelDragging = false
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 {
		return m, nil
	}
	if msg.X < l.rightX || msg.X >= l.rightX+l.rightW || msg.Y < l.bodyY || msg.Y >= l.bodyY+l.bodyH {
		return m, nil
	}
	gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
	if msg.X < l.rightX+gw {
		return m, nil
	}
	row, col, ok := m.promptsEditorPosAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	m.promptsCursorRow = row
	m.promptsCursorCol = col
	m.promptsHScroll = 0
	m.ensurePromptsCursorVisible()
	m.promptsSelActive = true
	m.promptsSelDragging = false
	m.promptsSelAnchorRow = row
	m.promptsSelAnchorCol = col
	m.promptsSelEndRow = row
	m.promptsSelEndCol = col
	return m, nil
}

// handlePromptsMouseMotion extends an active Prompts drag selection while
// the left button is held. The end position is mapped through
// promptsEditorPosAt, so it is strictly clamped to the editor text area:
// dragging into the left sidebar or outside the pane clamps to the nearest
// text edge and never highlights or selects outside the editor.
func (m Model) handlePromptsMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if !m.promptsSelActive {
		return m, nil
	}
	row, col, ok := m.promptsEditorPosAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	m.promptsSelEndRow = row
	m.promptsSelEndCol = col
	if row != m.promptsSelAnchorRow || col != m.promptsSelAnchorCol {
		m.promptsSelDragging = true
	}
	return m, nil
}

// promptsSelBounds returns the Prompts selection endpoints normalized in
// reading order (start <= end by logical line, then column).
func (m Model) promptsSelBounds() (startRow, startCol, endRow, endCol int) {
	startRow, startCol = m.promptsSelAnchorRow, m.promptsSelAnchorCol
	endRow, endCol = m.promptsSelEndRow, m.promptsSelEndCol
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
func (m Model) promptsSelectedText() string {
	if len(m.promptsLines) == 0 {
		return ""
	}
	startRow, startCol, endRow, endCol := m.promptsSelBounds()
	startRow = clampInt(startRow, 0, len(m.promptsLines)-1)
	endRow = clampInt(endRow, 0, len(m.promptsLines)-1)
	var out []string
	for row := startRow; row <= endRow; row++ {
		rs := []rune(m.promptsLines[row])
		from, to := 0, len(rs)
		if row == startRow {
			from = clampInt(startCol, 0, len(rs))
		}
		if row == endRow {
			to = clampInt(endCol, 0, len(rs))
		}
		if from > to {
			from = to
		}
		out = append(out, string(rs[from:to]))
	}
	return strings.Join(out, "\n")
}

// handlePromptsMouse handles left-click releases on the Prompts tab: the
// Save/Reload pills, the sorted file list, and clicks inside the editor
// (which place the cursor on the wrapped visual row's logical position).
func (m Model) handlePromptsMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	for _, p := range m.promptsPills() {
		if msg.Y == p.hit.y && msg.X >= p.hit.x && msg.X < p.hit.x+p.hit.w {
			switch p.action {
			case "reload":
				if m.guardDiscardUnsaved("reload") {
					return m, m.startPromptsLoad()
				}
			case "save":
				return m, m.startPromptSave()
			}
			return m, nil
		}
	}
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 {
		return m, nil
	}
	if msg.Y < l.bodyY || msg.Y >= l.bodyY+l.bodyH {
		return m, nil
	}
	if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		row := msg.Y - l.bodyY
		idx := m.promptsListScroll + row
		if idx >= 0 && idx < len(m.promptsFiles) && idx != m.promptsFocus {
			if m.guardDiscardUnsaved("switch-file") {
				return m, m.startPromptFileLoad(idx)
			}
		}
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
			return m, nil
		}
		gw := promptsGutterWidth(len(m.promptsLines), l.rightW)
		if msg.X < l.rightX+gw {
			return m, nil
		}
		row, col, ok := m.promptsEditorPosAt(msg.X, msg.Y)
		if !ok {
			return m, nil
		}
		// A single click (no drag) just places the cursor; the press in
		// handlePromptsMouseClick already anchored it here, so the
		// release keeps the cursor at the clicked position and touches
		// nothing else. Re-applying the mapped position also covers
		// releases delivered without a preceding press.
		m.promptsCursorRow = row
		m.promptsCursorCol = col
		m.promptsHScroll = 0
		m.ensurePromptsCursorVisible()
	}
	return m, nil
}

// handlePromptsWheel scrolls the hovered pane with the mouse wheel: the file
// list, or the editor's wrapped visual rows vertically. Horizontal wheel
// motion maps to the same vertical visual scroll because long lines now
// soft-wrap instead of scrolling sideways.
func (m Model) handlePromptsWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if msg.Y < tabH {
		return m, nil
	}
	l := m.promptsLayout()
	if !l.ok {
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		rows := m.promptVisualRows(m.promptsEditorTextWidthFor(l))
		maxScroll := max(0, len(rows)-max(1, l.bodyH))
		m.promptsHScroll = 0
		switch msg.Button {
		case tea.MouseWheelUp, tea.MouseWheelLeft:
			m.promptsScroll = clampInt(m.promptsScroll-3, 0, maxScroll)
		case tea.MouseWheelDown, tea.MouseWheelRight:
			m.promptsScroll = clampInt(m.promptsScroll+3, 0, maxScroll)
		}
		return m, nil
	}
	if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		switch msg.Button {
		case tea.MouseWheelUp:
			m.promptsListScroll = clampInt(m.promptsListScroll-3, 0, max(0, len(m.promptsFiles)-max(1, l.bodyH)))
		case tea.MouseWheelDown:
			m.promptsListScroll = clampInt(m.promptsListScroll+3, 0, max(0, len(m.promptsFiles)-max(1, l.bodyH)))
		}
	}
	return m, nil
}

// promptPill is one action pill on the Prompts panel's bottom border.
type promptPill struct {
	action   string
	rendered string
	hit      btnHit
}

// promptsPills renders the Save and Reload pills right-aligned on the Prompts
// panel's bottom border and returns their exact screen hit boxes.
func (m Model) promptsPills() []promptPill {
	x, y, w, h := m.promptsPanelBounds()
	if w < 2 || h < 2 {
		return nil
	}
	saveFg := cDim
	if m.promptsDirty {
		saveFg = cEmerald
	}
	defs := []struct {
		label  string
		action string
		fg     color.Color
	}{
		{"[Ctrl+S] Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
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
	var pills []promptPill
	for i, d := range defs {
		pw := lipgloss.Width(rendered[i])
		if cursor+pw > x+w-1 {
			continue
		}
		pills = append(pills, promptPill{
			action:   d.action,
			rendered: rendered[i],
			hit:      btnHit{x: cursor, y: by, w: pw},
		})
		cursor += pw + 1
	}
	return pills
}
