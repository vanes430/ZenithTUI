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
func (model Model) handlePromptsKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isCopyKey(message) {
		return model.copyPrompt()
	}
	switch message.String() {
	case "ctrl+s":
		return model, model.startPromptSave()
	case "tab":
		if len(model.promptsFiles) > 0 && (model.promptsFocus+1)%len(model.promptsFiles) != model.promptsFocus {
			if model.guardDiscardUnsaved("switch-file") {
				return model, model.startPromptFileLoad((model.promptsFocus + 1) % len(model.promptsFiles))
			}
		}
		return model, nil
	case "shift+tab":
		if len(model.promptsFiles) > 0 && (model.promptsFocus-1+len(model.promptsFiles))%len(model.promptsFiles) != model.promptsFocus {
			if model.guardDiscardUnsaved("switch-file") {
				return model, model.startPromptFileLoad((model.promptsFocus - 1 + len(model.promptsFiles)) % len(model.promptsFiles))
			}
		}
		return model, nil
	case "up":
		model.movePromptsCursor(-1, 0)
		model.ensurePromptsCursorVisible()
		return model, nil
	case "down":
		model.movePromptsCursor(1, 0)
		model.ensurePromptsCursorVisible()
		return model, nil
	case "left":
		model.movePromptsCursor(0, -1)
		model.ensurePromptsCursorVisible()
		return model, nil
	case "right":
		model.movePromptsCursor(0, 1)
		model.ensurePromptsCursorVisible()
		return model, nil
	case "home":
		model.promptsCursorCol = 0
		model.ensurePromptsCursorVisible()
		return model, nil
	case "end":
		if len(model.promptsLines) > 0 {
			row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
			model.promptsCursorCol = len([]rune(model.promptsLines[row]))
		}
		model.ensurePromptsCursorVisible()
		return model, nil
	case "ctrl+home":
		if len(model.promptsLines) > 0 {
			model.promptsCursorRow = 0
			model.promptsCursorCol = 0
			model.ensurePromptsCursorVisible()
		}
		return model, nil
	case "ctrl+end":
		if len(model.promptsLines) > 0 {
			model.promptsCursorRow = len(model.promptsLines) - 1
			model.promptsCursorCol = len([]rune(model.promptsLines[model.promptsCursorRow]))
			model.ensurePromptsCursorVisible()
		}
		return model, nil
	case "enter":
		model.insertPromptNewline()
		model.ensurePromptsCursorVisible()
		return model, nil
	case "backspace":
		model.deletePromptBackward()
		model.ensurePromptsCursorVisible()
		return model, nil
	case "delete":
		model.deletePromptForward()
		model.ensurePromptsCursorVisible()
		return model, nil
	case "pgup", "pgdown":
		layout := model.promptsLayout()
		if layout.ok && layout.bodyHeight > 0 {
			step := max(1, layout.bodyHeight)
			delta := -step
			if message.String() == "pgdown" {
				delta = step
			}
			rows := model.promptVisualRows(model.promptsEditorTextWidth())
			model.promptsScroll = clampInt(model.promptsScroll+delta, 0, max(0, len(rows)-layout.bodyHeight))
		}
		return model, nil
	}

	if model.promptsCurrent == "" || len(model.promptsLines) == 0 {
		return model, nil
	}
	if message.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && message.Text != "" {
		for _, char := range message.Text {
			if char == '\r' {
				continue
			}
			if char == '\n' {
				model.insertPromptNewline()
				continue
			}
			if unicode.IsControl(char) {
				continue
			}
			model.insertPromptRune(char)
		}
		model.ensurePromptsCursorVisible()
	}
	return model, nil
}

// handlePromptsPaste inserts pasted text at the editor cursor, preserving
// line breaks, and scrolls so the cursor stays visible.
func (model Model) handlePromptsPaste(content string) (tea.Model, tea.Cmd) {
	if model.promptsCurrent == "" || len(model.promptsLines) == 0 {
		return model, nil
	}
	model.insertPromptsText(content)
	model.ensurePromptsCursorVisible()
	return model, nil
}

// insertPromptsText splices pasted text into promptsLines at the cursor.
// CRLF/CR normalize to LF, ANSI sequences and control runes (except tab)
// are stripped, and the cursor lands right after the inserted text.
func (model *Model) insertPromptsText(content string) {
	content = ansi.Strip(content)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	parts := strings.Split(content, "\n")
	for i, part := range parts {
		var builder strings.Builder
		builder.Grow(len(part))
		for _, char := range part {
			if char == '\t' || !unicode.IsControl(char) {
				builder.WriteRune(char)
			}
		}
		parts[i] = builder.String()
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
		model.promptsDirty = true
	}
	if len(model.promptsLines) == 0 {
		model.promptsLines = []string{""}
		model.promptsCursorRow = 0
		model.promptsCursorCol = 0
	}
	row := clampInt(model.promptsCursorRow, 0, len(model.promptsLines)-1)
	runes := []rune(model.promptsLines[row])
	col := clampInt(model.promptsCursorCol, 0, len(runes))
	prefix, suffix := string(runes[:col]), string(runes[col:])
	if len(parts) == 1 {
		model.promptsLines[row] = prefix + parts[0] + suffix
		model.promptsCursorRow = row
		model.promptsCursorCol = col + len([]rune(parts[0]))
		return
	}
	inserted := make([]string, 0, len(parts))
	inserted = append(inserted, prefix+parts[0])
	inserted = append(inserted, parts[1:len(parts)-1]...)
	inserted = append(inserted, parts[len(parts)-1]+suffix)
	lines := make([]string, 0, len(model.promptsLines)+len(inserted)-1)
	lines = append(lines, model.promptsLines[:row]...)
	lines = append(lines, inserted...)
	lines = append(lines, model.promptsLines[row+1:]...)
	model.promptsLines = lines
	model.promptsCursorRow = row + len(parts) - 1
	model.promptsCursorCol = len([]rune(parts[len(parts)-1]))
}

// copyPrompt copies the current prompt file content to the clipboard.
func (model Model) copyPrompt() (tea.Model, tea.Cmd) {
	if model.promptsCurrent == "" {
		model.promptsStatus = "✗ no prompt file selected"
		model.promptsStatusErr = true
		return model, nil
	}
	model.promptsStatus = "✓ Copied prompt"
	model.promptsStatusErr = false
	return model, tea.SetClipboard(strings.Join(model.promptsLines, "\n"))
}
