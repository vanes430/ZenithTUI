package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// handlePaste routes bracketed-paste text to the active tab: the focused
// Config field, the Prompts editor cursor, or the Dashboard console input.
func (m Model) handlePaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	switch m.activeTab {
	case TabConfig:
		return m.handleConfigPaste(msg.Content)
	case TabPrompts:
		return m.handlePromptsPaste(msg.Content)
	case TabManage, TabAIRaw:
		return m, nil
	default:
		flat := flattenPaste(msg.Content)
		if flat == "" {
			return m, nil
		}
		m.input = append(m.input, []rune(flat)...)
		return m, nil
	}
}

// flattenPaste turns pasted text into a single line: ANSI/control runes are
// stripped and every newline (CRLF, CR, or LF) and tab becomes one space.
func flattenPaste(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
