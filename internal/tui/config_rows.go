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
	idx      int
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
	for i, def := range configFieldDefinitions {
		if def.section != lastSection {
			if lastSection != "" {
				rows = append(rows, configRow{idx: len(rows), kind: configRowBlank, fieldIdx: -1})
			}
			rows = append(rows, configRow{idx: len(rows), kind: configRowSection, section: def.section, fieldIdx: -1})
			lastSection = def.section
		}
		rows = append(rows, configRow{idx: len(rows), kind: configRowField, section: def.section, fieldIdx: i})
	}
	return rows
}

// configLabelWidth returns the label column width for the Config form.
func configLabelWidth(iw int) int {
	maxKey := 0
	for _, d := range configFieldDefinitions {
		if n := lipgloss.Width(d.key); n > maxKey {
			maxKey = n
		}
	}
	if maxKey > iw/3 {
		maxKey = iw / 3
	}
	if maxKey > iw-8 {
		maxKey = max(0, iw-8)
	}
	if maxKey < 0 {
		maxKey = 0
	}
	return maxKey
}

// tailFit returns the rightmost portion of s that fits in n columns, so the
// cursor and the end of a long value stay visible.
func tailFit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= n {
		return s
	}
	rs := []rune(s)
	w := 0
	i := len(rs)
	for i > 0 {
		rw := lipgloss.Width(string(rs[i-1]))
		if w+rw > n {
			break
		}
		w += rw
		i--
	}
	return string(rs[i:])
}

// sanitizeConfigLine expands tabs and strips terminal control sequences so a
// config line renders on exactly one row without breaking the grid.
func sanitizeConfigLine(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\t", "    ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\r' || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
