package tui

import (
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
)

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

// renderPromptsFileRow renders one selectable file row in the left list.
func (model Model) renderPromptsFileRow(name string, selected bool) string {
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
		char := runes[i]
		sel := selStart >= 0 && i >= selStart && i < selEnd
		switch {
		case char == '\r':
			continue
		case char == '\t':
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
		case unicode.IsControl(char):
			continue
		default:
			style := textStyle
			cur := isCursor && i == cursorCol
			if sel {
				style = selStyle
			} else if cur {
				style = cursorStyle
			}
			cells = append(cells, editorCell{text: string(char), style: style, cursor: cur})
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
	var builder strings.Builder
	for _, cell := range cells {
		builder.WriteString(cell.style.Render(cell.text))
	}
	return fitStyled(builder.String(), width)
}
