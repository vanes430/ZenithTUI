package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// handlePaste routes bracketed-paste text to the active tab: the focused
// Config field, the Prompts editor cursor, or the Dashboard console input.
func (model Model) handlePaste(message tea.PasteMsg) (tea.Model, tea.Cmd) {
	switch model.activeTab {
	case TabConfig:
		return model.handleConfigPaste(message.Content)
	case TabPrompts:
		return model.handlePromptsPaste(message.Content)
	case TabManage:
		if model.manageNotes.open {
			return model.handleManageNotesPaste(message.Content)
		}
		return model, nil
	case TabAIRaw:
		return model, nil
	default:
		flat := flattenPaste(message.Content)
		if flat == "" {
			return model, nil
		}
		model.input = append(model.input, []rune(flat)...)
		return model, nil
	}
}

// flattenPaste turns pasted text into a single line: ANSI/control runes are
// stripped and every newline (CRLF, CR, or LF) and tab becomes one space.
func flattenPaste(text string) string {
	text = ansi.Strip(text)
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "\t", " ")
	var builder strings.Builder
	builder.Grow(len(text))
	for _, char := range text {
		if unicode.IsControl(char) {
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}
