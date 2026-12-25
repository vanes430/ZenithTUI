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
