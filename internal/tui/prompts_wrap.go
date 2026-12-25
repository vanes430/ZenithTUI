package tui

import (
	"strconv"
	"unicode"
)

// promptsGutterWidth returns the line-number gutter width used for lineCount
// lines, or 0 when the editor is too narrow to show a gutter.
func promptsGutterWidth(lineCount, rightW int) int {
	digits := len(strconv.Itoa(max(1, lineCount)))
	if digits < 2 {
		digits = 2
	}
	gw := digits + 3 // "<num> │ "
	minTextW := 8
	if gw+minTextW > rightW {
		if rightW > 2 {
			return rightW - 2
		}
		return 0
	}
	return gw
}

// promptLineDisplayWidth returns the cell width of runes as rendered in the
// editor (tabs expand to four spaces, control runes are skipped).
func promptLineDisplayWidth(runes []rune) int {
	w := 0
	for _, r := range runes {
		switch {
		case r == '\r':
			continue
		case r == '\t':
			w += 4
		case unicode.IsControl(r):
			continue
		default:
			w += runeWidth(r)
		}
	}
	return w
}

// promptRuneDisplayWidth returns the display width of a single rune in the
// editor (tabs occupy four cells, '\r' and other control runes occupy none).
func promptRuneDisplayWidth(r rune) int {
	switch {
	case r == '\r':
		return 0
	case r == '\t':
		return 4
	case unicode.IsControl(r):
		return 0
	default:
		return runeWidth(r)
	}
}

// promptVisualRow is one soft-wrapped visual row of a logical editor line.
// The first row of a logical line carries its line number; continuation rows
// leave the gutter blank.
type promptVisualRow struct {
	lineIdx int // logical line index in promptsLines
	start   int // rune index of the first rune on this visual row
	end     int // rune index just past the last rune on this visual row
	isFirst bool
}

// wrapPromptLine soft-wraps runes into visual rows of at most width display
// cells. It prefers breaking at the last space inside the fitting prefix
// (skipping the break space to the next row, like a word processor); a word
// longer than the width falls back to hard character wrap. Empty lines
// yield one empty row.
func wrapPromptLine(line string, width int) []promptVisualRow {
	runes := []rune(line)
	w := width
	if w < 1 {
		w = 1
	}
	var segs [][2]int
	if len(runes) == 0 {
		segs = append(segs, [2]int{0, 0})
	} else {
		start := 0
		for start < len(runes) {
			fitEnd, fitW := 0, 0
			for i := start; i < len(runes); i++ {
				rw := promptRuneDisplayWidth(runes[i])
				if fitW+rw > w {
					break
				}
				fitW += rw
				fitEnd = i + 1
			}
			if fitEnd == start {
				// Single rune wider than the row: force it onto its own row.
				fitEnd = start + 1
			}
			end := fitEnd
			if fitEnd < len(runes) {
				breakAt := -1
				for i := fitEnd - 1; i > start; i-- {
					if runes[i] == ' ' || runes[i] == '\t' {
						breakAt = i
						break
					}
				}
				if breakAt > start {
					end = breakAt
					segEnd := breakAt
					next := segEnd + 1
					segs = append(segs, [2]int{start, segEnd})
					start = next
					continue
				}
			}
			segs = append(segs, [2]int{start, end})
			start = end
		}
	}
	rows := make([]promptVisualRow, len(segs))
	for i, s := range segs {
		rows[i] = promptVisualRow{start: s[0], end: s[1], isFirst: i == 0}
	}
	return rows
}

// promptVisualRows builds the visual-row map for the whole buffer at width.
func (m Model) promptVisualRows(width int) []promptVisualRow {
	if len(m.promptsLines) == 0 {
		return nil
	}
	if width < 1 {
		width = 1
	}
	var rows []promptVisualRow
	for idx, line := range m.promptsLines {
		segs := wrapPromptLine(line, width)
		for _, seg := range segs {
			seg.lineIdx = idx
			rows = append(rows, seg)
		}
	}
	return rows
}

// promptCursorVisualRow returns the index into rows where the cursor
// (cursorRow, cursorCol) falls, plus its rune offset within that row.
// Boundaries prefer the following row except for a cursor at the very end
// of the logical line, which stays on the last row.
func promptCursorVisualRow(rows []promptVisualRow, cursorRow, cursorCol int) (int, int) {
	last := -1
	for i, vr := range rows {
		if vr.lineIdx != cursorRow {
			continue
		}
		last = i
		if cursorCol < vr.start || cursorCol > vr.end {
			continue
		}
		// An equal boundary belongs to the next row when a following row of
		// the same logical line starts exactly here (hard wrap) or further
		// along (soft wrap after a skipped space), unless the cursor is at
		// the logical line end (this is the last row, handled above).
		if cursorCol == vr.end && i+1 < len(rows) && rows[i+1].lineIdx == cursorRow {
			continue
		}
		return i, cursorCol - vr.start
	}
	if last >= 0 {
		vr := rows[last]
		if cursorCol > vr.end {
			return last, vr.end - vr.start
		}
		return last, 0
	}
	return 0, 0
}

// promptColumnAtDisplay maps a target display cell within a logical line to
// the nearest rune-column boundary in [start, end]. Clicking past the last
// cell lands at end; clicking inside a tab lands at its trailing edge.
func promptColumnAtDisplay(runes []rune, start, end, targetDisp int) int {
	if targetDisp < 0 {
		targetDisp = 0
	}
	disp := 0
	for i := start; i < end && i < len(runes); i++ {
		rw := promptRuneDisplayWidth(runes[i])
		if rw == 0 {
			continue
		}
		if disp+rw > targetDisp {
			// Target cell lies inside this rune (or its exact right edge
			// when disp+rw == targetDisp+1 handled by < below): the
			// boundary before the rune wins when the click is on its
			// first cell, otherwise the boundary after it.
			if disp >= targetDisp {
				return i
			}
			return i + 1
		}
		disp += rw
		if disp == targetDisp {
			return i + 1
		}
	}
	return end
}
