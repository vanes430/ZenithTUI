package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// fitStyled pads/truncates an ANSI-styled string to exactly n visible
// columns. Truncation walks runes while skipping escape sequences so ANSI
// codes are never cut mid-sequence; the style is closed before the cut.
func fitStyled(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(s) && col < n {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			// Copy the whole CSI sequence verbatim.
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				b.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			// Copy the whole OSC sequence verbatim and track OSC 8 links.
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			seq := s[i:j]
			b.WriteString(seq)
			if target, ok := hyperlinkTarget(seq); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		// Wide runes occupy multiple columns; stop if they would overflow.
		w := runeWidth(r)
		if col+w > n {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if linkOpen {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	// Close any open style before padding.
	b.WriteString(ansi.ResetStyle)
	// Pad with spaces to reach n columns.
	if col < n {
		b.WriteString(strings.Repeat(" ", n-col))
	}
	return b.String()
}

// truncateStyled truncates an ANSI-styled string to at most n visible
// columns, skipping escape sequences and closing any open style/link.
func truncateStyled(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(s) && col < n {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				b.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			seq := s[i:j]
			b.WriteString(seq)
			if target, ok := hyperlinkTarget(seq); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		w := runeWidth(r)
		if col+w > n {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if linkOpen {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	b.WriteString(ansi.ResetStyle)
	return b.String()
}
