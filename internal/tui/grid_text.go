package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// fitStyled pads/truncates an ANSI-styled string to exactly n visible
// columns. Truncation walks runes while skipping escape sequences so ANSI
// codes are never cut mid-sequence; the style is closed before the cut.
func fitStyled(text string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	var builder strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(text) && col < maxWidth {
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == '[' {
			// Copy the whole CSI sequence verbatim.
			j := i + 2
			for j < len(text) && !(text[j] >= 0x40 && text[j] <= 0x7e) {
				j++
			}
			if j < len(text) {
				builder.WriteString(text[i : j+1])
				i = j + 1
				continue
			}
		}
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == ']' {
			// Copy the whole OSC sequence verbatim and track OSC 8 links.
			j := i + 2
			for j < len(text) {
				if text[j] == 0x07 {
					j++
					break
				}
				if text[j] == 0x1b && j+1 < len(text) && text[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			sequence := text[i:j]
			builder.WriteString(sequence)
			if target, ok := hyperlinkTarget(sequence); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		glyph, size := utf8.DecodeRuneInString(text[i:])
		i += size
		// Wide runes occupy multiple columns; stop if they would overflow.
		width := runeWidth(glyph)
		if col+width > maxWidth {
			break
		}
		builder.WriteRune(glyph)
		col += width
	}
	if linkOpen {
		builder.WriteString("\x1b]8;;\x1b\\")
	}
	// Close any open style before padding.
	builder.WriteString(ansi.ResetStyle)
	// Pad with spaces to reach n columns.
	if col < maxWidth {
		builder.WriteString(strings.Repeat(" ", maxWidth-col))
	}
	return builder.String()
}

// truncateStyled truncates an ANSI-styled string to at most n visible
// columns, skipping escape sequences and closing any open style/link.
func truncateStyled(text string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	var builder strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(text) && col < maxWidth {
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == '[' {
			j := i + 2
			for j < len(text) && !(text[j] >= 0x40 && text[j] <= 0x7e) {
				j++
			}
			if j < len(text) {
				builder.WriteString(text[i : j+1])
				i = j + 1
				continue
			}
		}
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == ']' {
			j := i + 2
			for j < len(text) {
				if text[j] == 0x07 {
					j++
					break
				}
				if text[j] == 0x1b && j+1 < len(text) && text[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			sequence := text[i:j]
			builder.WriteString(sequence)
			if target, ok := hyperlinkTarget(sequence); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		glyph, size := utf8.DecodeRuneInString(text[i:])
		i += size
		width := runeWidth(glyph)
		if col+width > maxWidth {
			break
		}
		builder.WriteRune(glyph)
		col += width
	}
	if linkOpen {
		builder.WriteString("\x1b]8;;\x1b\\")
	}
	builder.WriteString(ansi.ResetStyle)
	return builder.String()
}
