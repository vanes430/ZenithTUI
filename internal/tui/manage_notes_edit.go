package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// insertManageNotesText splices text at the cursor, normalizing newlines and
// stripping ANSI/control runes except tab (rendered as spaces).
func (model *Model) insertManageNotesText(content string) {
	if len(model.manageNotes.lines) == 0 {
		model.manageNotes.lines = []string{""}
	}
	content = ansi.Strip(content)
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	parts := strings.Split(content, "\n")
	for i, part := range parts {
		var builder strings.Builder
		for _, char := range part {
			if char == '\t' || !unicode.IsControl(char) {
				builder.WriteRune(char)
			}
		}
		if i > 0 {
			model.manageNotesInsertNewline()
		}
		if builder.Len() > 0 {
			model.insertManageNotesRunes([]rune(builder.String()))
		}
	}
	model.manageNotes.dirty = true
}

func (model *Model) manageNotesCurrentLine() string {
	if len(model.manageNotes.lines) == 0 {
		return ""
	}
	row := clampInt(model.manageNotes.cursorRow, 0, len(model.manageNotes.lines)-1)
	model.manageNotes.cursorRow = row
	return model.manageNotes.lines[row]
}

func (model *Model) insertManageNotesRunes(insert []rune) {
	line := []rune(model.manageNotesCurrentLine())
	col := clampInt(model.manageNotes.cursorCol, 0, len(line))
	out := make([]rune, 0, len(line)+len(insert))
	out = append(out, line[:col]...)
	out = append(out, insert...)
	out = append(out, line[col:]...)
	model.manageNotes.lines[model.manageNotes.cursorRow] = string(out)
	model.manageNotes.cursorCol = col + len(insert)
	model.manageNotes.dirty = true
}

func (model *Model) manageNotesInsertNewline() {
	line := []rune(model.manageNotesCurrentLine())
	col := clampInt(model.manageNotes.cursorCol, 0, len(line))
	before := string(line[:col])
	after := string(line[col:])
	row := model.manageNotes.cursorRow
	lines := model.manageNotes.lines
	lines = append(lines, "")
	copy(lines[row+2:], lines[row+1:])
	lines[row] = before
	lines[row+1] = after
	model.manageNotes.lines = lines
	model.manageNotes.cursorRow = row + 1
	model.manageNotes.cursorCol = 0
	model.manageNotes.dirty = true
}

func (model *Model) manageNotesBackspace() {
	line := []rune(model.manageNotesCurrentLine())
	col := clampInt(model.manageNotes.cursorCol, 0, len(line))
	if col > 0 {
		out := append(line[:col-1], line[col:]...)
		model.manageNotes.lines[model.manageNotes.cursorRow] = string(out)
		model.manageNotes.cursorCol = col - 1
		model.manageNotes.dirty = true
		return
	}
	row := model.manageNotes.cursorRow
	if row <= 0 {
		return
	}
	prev := []rune(model.manageNotes.lines[row-1])
	model.manageNotes.lines[row-1] = string(prev) + string(line)
	model.manageNotes.lines = append(model.manageNotes.lines[:row], model.manageNotes.lines[row+1:]...)
	model.manageNotes.cursorRow = row - 1
	model.manageNotes.cursorCol = len(prev)
	model.manageNotes.dirty = true
}

func (model *Model) manageNotesDelete() {
	line := []rune(model.manageNotesCurrentLine())
	col := clampInt(model.manageNotes.cursorCol, 0, len(line))
	row := model.manageNotes.cursorRow
	if col < len(line) {
		out := append(line[:col], line[col+1:]...)
		model.manageNotes.lines[row] = string(out)
		model.manageNotes.dirty = true
		return
	}
	if row >= len(model.manageNotes.lines)-1 {
		return
	}
	model.manageNotes.lines[row] = string(line) + model.manageNotes.lines[row+1]
	model.manageNotes.lines = append(model.manageNotes.lines[:row+1], model.manageNotes.lines[row+2:]...)
	model.manageNotes.dirty = true
}

func (model *Model) moveManageNotesCursor(deltaRow, deltaCol int) {
	if len(model.manageNotes.lines) == 0 {
		model.manageNotes.lines = []string{""}
	}
	if deltaRow != 0 {
		row := clampInt(model.manageNotes.cursorRow+deltaRow, 0, len(model.manageNotes.lines)-1)
		model.manageNotes.cursorRow = row
		lineLen := len([]rune(model.manageNotes.lines[row]))
		if model.manageNotes.cursorCol > lineLen {
			model.manageNotes.cursorCol = lineLen
		}
	}
	if deltaCol != 0 {
		lineLen := len([]rune(model.manageNotesCurrentLine()))
		col := model.manageNotes.cursorCol + deltaCol
		if col < 0 && model.manageNotes.cursorRow > 0 {
			model.manageNotes.cursorRow--
			model.manageNotes.cursorCol = len([]rune(model.manageNotesCurrentLine()))
		} else if col > lineLen && model.manageNotes.cursorRow < len(model.manageNotes.lines)-1 {
			model.manageNotes.cursorRow++
			model.manageNotes.cursorCol = 0
		} else {
			model.manageNotes.cursorCol = clampInt(col, 0, lineLen)
		}
	}
}

func (model *Model) ensureManageNotesCursorVisible() {
	body := model.manageNotesBodyHeight()
	scroll := model.manageNotes.scroll
	if model.manageNotes.cursorRow < scroll {
		scroll = model.manageNotes.cursorRow
	}
	if model.manageNotes.cursorRow >= scroll+body {
		scroll = model.manageNotes.cursorRow - body + 1
	}
	model.manageNotes.scroll = clampInt(scroll, 0, max(0, len(model.manageNotes.lines)-body))
}

func (model Model) manageNotesBodyHeight() int {
	height := model.contentHeight(model.height)
	body := height - 3 // panel borders (2) + status/help row (1)
	if body < 1 {
		body = 1
	}
	return body
}

// handleManageNotesWheel scrolls the notes modal with the mouse wheel.
func (model Model) handleManageNotesWheel(message tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	delta := 0
	switch message.Button {
	case tea.MouseWheelUp:
		delta = -3
	case tea.MouseWheelDown:
		delta = 3
	default:
		return model, nil
	}
	body := model.manageNotesBodyHeight()
	model.manageNotes.scroll = clampInt(model.manageNotes.scroll+delta, 0, max(0, len(model.manageNotes.lines)-body))
	return model, nil
}
