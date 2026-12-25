package tui

import (
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Config form row kinds.
const (
	configRowBlank = iota
	configRowSection
	configRowField
)

// configRow is one visual row of the Config form: a blank spacer, a section
// header, or an editable field row.
type configRow struct {
	index    int
	kind     int
	section  string
	fieldIdx int
}

var configRows = buildConfigRows()

// buildConfigRows assembles the Config form's visual rows, inserting section
// headers and blank spacers between sections.
func buildConfigRows() []configRow {
	rows := make([]configRow, 0, len(configFieldDefinitions)+9)
	lastSection := ""
	for i, definition := range configFieldDefinitions {
		if definition.section != lastSection {
			if lastSection != "" {
				rows = append(rows, configRow{index: len(rows), kind: configRowBlank, fieldIdx: -1})
			}
			rows = append(rows, configRow{index: len(rows), kind: configRowSection, section: definition.section, fieldIdx: -1})
			lastSection = definition.section
		}
		rows = append(rows, configRow{index: len(rows), kind: configRowField, section: definition.section, fieldIdx: i})
	}
	return rows
}

// configLabelWidth returns the label column width for the Config form.
func configLabelWidth(innerWidth int) int {
	maxKey := 0
	for _, definition := range configFieldDefinitions {
		if keyWidth := lipgloss.Width(definition.key); keyWidth > maxKey {
			maxKey = keyWidth
		}
	}
	if maxKey > innerWidth/3 {
		maxKey = innerWidth / 3
	}
	if maxKey > innerWidth-8 {
		maxKey = max(0, innerWidth-8)
	}
	if maxKey < 0 {
		maxKey = 0
	}
	return maxKey
}

// tailFit returns the rightmost portion of s that fits in n columns, so the
// cursor and the end of a long value stay visible.
func tailFit(text string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if lipgloss.Width(text) <= maxLen {
		return text
	}
	runes := []rune(text)
	width := 0
	i := len(runes)
	for i > 0 {
		glyphWidth := lipgloss.Width(string(runes[i-1]))
		if width+glyphWidth > maxLen {
			break
		}
		width += glyphWidth
		i--
	}
	return string(runes[i:])
}

// sanitizeConfigLine expands tabs and strips terminal control sequences so a
// config line renders on exactly one row without breaking the grid.
func sanitizeConfigLine(line string) string {
	line = ansi.Strip(line)
	line = strings.ReplaceAll(line, "\t", "    ")
	var builder strings.Builder
	builder.Grow(len(line))
	for _, char := range line {
		if char == '\r' || unicode.IsControl(char) {
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}
