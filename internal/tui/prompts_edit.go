package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// handlePromptsKey handles key presses while the Prompts tab is active:
// ctrl+s saves, arrows/typing edit the focused prompt file, and tab cycles
// through the sorted file list.
func (m Model) handlePromptsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isCopyKey(msg) {
		return m.copyPrompt()
	}
	switch msg.String() {
	case "ctrl+s":
		return m, m.startPromptSave()
	case "tab":
		if len(m.promptsFiles) > 0 && (m.promptsFocus+1)%len(m.promptsFiles) != m.promptsFocus {
			if m.guardDiscardUnsaved("switch-file") {
				return m, m.startPromptFileLoad((m.promptsFocus + 1) % len(m.promptsFiles))
			}
		}
		return m, nil
	case "shift+tab":
		if len(m.promptsFiles) > 0 && (m.promptsFocus-1+len(m.promptsFiles))%len(m.promptsFiles) != m.promptsFocus {
			if m.guardDiscardUnsaved("switch-file") {
				return m, m.startPromptFileLoad((m.promptsFocus - 1 + len(m.promptsFiles)) % len(m.promptsFiles))
			}
		}
		return m, nil
	case "up":
		m.movePromptsCursor(-1, 0)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "down":
		m.movePromptsCursor(1, 0)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "left":
		m.movePromptsCursor(0, -1)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "right":
		m.movePromptsCursor(0, 1)
		m.ensurePromptsCursorVisible()
		return m, nil
	case "home":
		m.promptsCursorCol = 0
		m.ensurePromptsCursorVisible()
		return m, nil
	case "end":
		if len(m.promptsLines) > 0 {
			row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
			m.promptsCursorCol = len([]rune(m.promptsLines[row]))
		}
		m.ensurePromptsCursorVisible()
		return m, nil
	case "ctrl+home":
		if len(m.promptsLines) > 0 {
			m.promptsCursorRow = 0
			m.promptsCursorCol = 0
			m.ensurePromptsCursorVisible()
		}
		return m, nil
	case "ctrl+end":
		if len(m.promptsLines) > 0 {
			m.promptsCursorRow = len(m.promptsLines) - 1
			m.promptsCursorCol = len([]rune(m.promptsLines[m.promptsCursorRow]))
			m.ensurePromptsCursorVisible()
		}
		return m, nil
	case "enter":
		m.insertPromptNewline()
		m.ensurePromptsCursorVisible()
		return m, nil
	case "backspace":
		m.deletePromptBackward()
		m.ensurePromptsCursorVisible()
		return m, nil
	case "delete":
		m.deletePromptForward()
		m.ensurePromptsCursorVisible()
		return m, nil
	case "pgup", "pgdown":
		l := m.promptsLayout()
		if l.ok && l.bodyH > 0 {
			step := max(1, l.bodyH)
			delta := -step
			if msg.String() == "pgdown" {
				delta = step
			}
			rows := m.promptVisualRows(m.promptsEditorTextWidth())
			m.promptsScroll = clampInt(m.promptsScroll+delta, 0, max(0, len(rows)-l.bodyH))
		}
		return m, nil
	}

	if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
		return m, nil
	}
	if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && msg.Text != "" {
		for _, r := range msg.Text {
			if r == '\r' {
				continue
			}
			if r == '\n' {
				m.insertPromptNewline()
				continue
			}
			if unicode.IsControl(r) {
				continue
			}
			m.insertPromptRune(r)
		}
		m.ensurePromptsCursorVisible()
	}
	return m, nil
}

// handlePromptsPaste inserts pasted text at the editor cursor, preserving
// line breaks, and scrolls so the cursor stays visible.
func (m Model) handlePromptsPaste(content string) (tea.Model, tea.Cmd) {
	if m.promptsCurrent == "" || len(m.promptsLines) == 0 {
		return m, nil
	}
	m.insertPromptsText(content)
	m.ensurePromptsCursorVisible()
	return m, nil
}

// insertPromptsText splices pasted text into promptsLines at the cursor.
// CRLF/CR normalize to LF, ANSI sequences and control runes (except tab)
// are stripped, and the cursor lands right after the inserted text.
func (m *Model) insertPromptsText(content string) {
	content = ansi.Strip(content)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	parts := strings.Split(content, "\n")
	for i, part := range parts {
		var b strings.Builder
		b.Grow(len(part))
		for _, r := range part {
			if r == '\t' || !unicode.IsControl(r) {
				b.WriteRune(r)
			}
		}
		parts[i] = b.String()
	}
	changed := len(parts) > 1
	if !changed {
		for _, part := range parts {
			if part != "" {
				changed = true
				break
			}
		}
	}
	if changed {
		m.promptsDirty = true
	}
	if len(m.promptsLines) == 0 {
		m.promptsLines = []string{""}
		m.promptsCursorRow = 0
		m.promptsCursorCol = 0
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	prefix, suffix := string(rs[:col]), string(rs[col:])
	if len(parts) == 1 {
		m.promptsLines[row] = prefix + parts[0] + suffix
		m.promptsCursorRow = row
		m.promptsCursorCol = col + len([]rune(parts[0]))
		return
	}
	inserted := make([]string, 0, len(parts))
	inserted = append(inserted, prefix+parts[0])
	inserted = append(inserted, parts[1:len(parts)-1]...)
	inserted = append(inserted, parts[len(parts)-1]+suffix)
	lines := make([]string, 0, len(m.promptsLines)+len(inserted)-1)
	lines = append(lines, m.promptsLines[:row]...)
	lines = append(lines, inserted...)
	lines = append(lines, m.promptsLines[row+1:]...)
	m.promptsLines = lines
	m.promptsCursorRow = row + len(parts) - 1
	m.promptsCursorCol = len([]rune(parts[len(parts)-1]))
}

// copyPrompt copies the current prompt file content to the clipboard.
func (m Model) copyPrompt() (tea.Model, tea.Cmd) {
	if m.promptsCurrent == "" {
		m.promptsStatus = "✗ no prompt file selected"
		m.promptsStatusErr = true
		return m, nil
	}
	m.promptsStatus = "✓ Copied prompt"
	m.promptsStatusErr = false
	return m, tea.SetClipboard(strings.Join(m.promptsLines, "\n"))
}

// movePromptsCursor moves the editor cursor by dRow visual rows or dCol
// columns. Vertical motion steps through soft-wrapped visual rows at the
// current editor width (clamping the visual column offset to the target
// segment) and falls back to logical-line motion when the width is
// unknown; horizontal motion past start/end wraps to the adjacent line.
func (m *Model) movePromptsCursor(dRow, dCol int) {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if dRow != 0 {
		tw := m.promptsEditorTextWidth()
		if tw >= 1 {
			rows := m.promptVisualRows(tw)
			if len(rows) > 0 {
				visRow, visOff := promptCursorVisualRow(rows, row, col)
				target := clampInt(visRow+dRow, 0, len(rows)-1)
				tvr := rows[target]
				trunes := []rune(m.promptsLines[tvr.lineIdx])
				tcol := tvr.start + visOff
				if tcol > tvr.end {
					tcol = tvr.end
				}
				m.promptsCursorRow = tvr.lineIdx
				m.promptsCursorCol = clampInt(tcol, 0, len(trunes))
				return
			}
		}
		row = clampInt(row+dRow, 0, len(m.promptsLines)-1)
		lineRunes := []rune(m.promptsLines[row])
		if col > len(lineRunes) {
			col = len(lineRunes)
		}
	} else if dCol != 0 {
		col += dCol
		if col < 0 {
			if row > 0 {
				row--
				col = len([]rune(m.promptsLines[row]))
			} else {
				col = 0
			}
		} else if col > len(rs) {
			if row < len(m.promptsLines)-1 {
				row++
				col = 0
			} else {
				col = len(rs)
			}
		}
	}
	m.promptsCursorRow = row
	m.promptsCursorCol = col
}

// insertPromptRune inserts r at the editor cursor.
func (m *Model) insertPromptRune(r rune) {
	if len(m.promptsLines) == 0 {
		m.promptsLines = []string{""}
		m.promptsCursorRow = 0
		m.promptsCursorCol = 0
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	next := make([]rune, 0, len(rs)+1)
	next = append(next, rs[:col]...)
	next = append(next, r)
	next = append(next, rs[col:]...)
	m.promptsLines[row] = string(next)
	m.promptsDirty = true
	m.promptsCursorRow = row
	m.promptsCursorCol = col + 1
}

// insertPromptNewline splits the current line at the cursor.
func (m *Model) insertPromptNewline() {
	m.promptsDirty = true
	if len(m.promptsLines) == 0 {
		m.promptsLines = []string{"", ""}
		m.promptsCursorRow = 1
		m.promptsCursorCol = 0
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	lines := make([]string, len(m.promptsLines)+1)
	copy(lines, m.promptsLines[:row+1])
	lines[row] = string(rs[:col])
	lines[row+1] = string(rs[col:])
	copy(lines[row+2:], m.promptsLines[row+1:])
	m.promptsLines = lines
	m.promptsCursorRow = row + 1
	m.promptsCursorCol = 0
}

// deletePromptBackward deletes the rune before the cursor or joins with the
// previous line when the cursor is at column zero.
func (m *Model) deletePromptBackward() {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if col > 0 {
		next := make([]rune, 0, len(rs)-1)
		next = append(next, rs[:col-1]...)
		next = append(next, rs[col:]...)
		m.promptsLines[row] = string(next)
		m.promptsDirty = true
		m.promptsCursorRow = row
		m.promptsCursorCol = col - 1
		return
	}
	if row == 0 {
		m.promptsCursorCol = 0
		return
	}
	prev := []rune(m.promptsLines[row-1])
	merged := make([]rune, 0, len(prev)+len(rs))
	merged = append(merged, prev...)
	merged = append(merged, rs...)
	m.promptsLines[row-1] = string(merged)
	m.promptsLines = append(m.promptsLines[:row], m.promptsLines[row+1:]...)
	m.promptsDirty = true
	m.promptsCursorRow = row - 1
	m.promptsCursorCol = len(prev)
}

// deletePromptForward deletes the rune under the cursor or joins with the
// next line when the cursor is at the end of the current line.
func (m *Model) deletePromptForward() {
	if len(m.promptsLines) == 0 {
		return
	}
	row := clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	rs := []rune(m.promptsLines[row])
	col := clampInt(m.promptsCursorCol, 0, len(rs))
	if col < len(rs) {
		next := make([]rune, 0, len(rs)-1)
		next = append(next, rs[:col]...)
		next = append(next, rs[col+1:]...)
		m.promptsLines[row] = string(next)
		m.promptsDirty = true
		return
	}
	if row >= len(m.promptsLines)-1 {
		return
	}
	merged := append(rs, []rune(m.promptsLines[row+1])...)
	m.promptsLines[row] = string(merged)
	m.promptsDirty = true
	m.promptsLines = append(m.promptsLines[:row+1], m.promptsLines[row+2:]...)
}

// ensurePromptsCursorVisible scrolls the editor so the cursor's visual row
// stays inside the visible text area. promptsScroll is a visual-row index
// (wrapped lines occupy several rows), so the cursor is mapped through the
// soft-wrap row map at the current editor width.
func (m *Model) ensurePromptsCursorVisible() {
	if len(m.promptsLines) == 0 {
		return
	}
	m.promptsCursorRow = clampInt(m.promptsCursorRow, 0, len(m.promptsLines)-1)
	lineRunes := []rune(m.promptsLines[m.promptsCursorRow])
	m.promptsCursorCol = clampInt(m.promptsCursorCol, 0, len(lineRunes))
	l := m.promptsLayout()
	if !l.ok || l.bodyH <= 0 {
		return
	}
	m.promptsHScroll = 0
	textW := m.promptsEditorTextWidthFor(l)
	if textW < 1 {
		return
	}
	rows := m.promptVisualRows(textW)
	if len(rows) == 0 {
		return
	}
	visRow, _ := promptCursorVisualRow(rows, m.promptsCursorRow, m.promptsCursorCol)
	m.promptsScroll = clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
	if visRow < m.promptsScroll {
		m.promptsScroll = visRow
	}
	if visRow >= m.promptsScroll+l.bodyH {
		m.promptsScroll = visRow - l.bodyH + 1
	}
	m.promptsScroll = clampInt(m.promptsScroll, 0, max(0, len(rows)-l.bodyH))
}
