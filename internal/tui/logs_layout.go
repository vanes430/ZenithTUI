package tui

import (
	"fmt"
)

// logBadgeHit is the screen rectangle of one visible log badge.
type logBadgeHit struct {
	id      int
	x, y, w int
}

// logsLayout is the visible Logs panel content plus its badge hit boxes.
type logsLayout struct {
	lines      []string
	rowLogID   []int // log ID for each visible row
	hits       []logBadgeHit
	scroll     int // effective scroll offset after clamping
	totalLines int
}

// logEntryLayout is one log entry rendered for a given inner width.
type logEntryLayout struct {
	lines    []string
	badgeCol int
	badgeW   int
	id       int
}

// logEntries lays out every log entry for the given inner width and returns
// the entries plus the total number of visual lines.
func (m Model) logEntries(iw int) ([]logEntryLayout, int) {
	entries := make([]logEntryLayout, 0, len(m.logs))
	totalLines := 0
	for _, l := range m.logs {
		if !m.logVisible(l) {
			continue
		}
		var lines []string
		badgeCol, badgeW := -1, 0
		if m.expandedLogs[l.ID] {
			lines, badgeCol, badgeW = m.expandedLogLayout(l, iw)
		} else {
			var line string
			line, badgeCol, badgeW = collapsedLogLine(l, iw)
			lines = []string{line}
		}
		entries = append(entries, logEntryLayout{
			lines:    lines,
			badgeCol: badgeCol,
			badgeW:   badgeW,
			id:       l.ID,
		})
		totalLines += len(lines)
	}
	return entries, totalLines
}

// logScrollLimit returns the maximum scroll offset for the current Logs panel
// size and content.
func (m Model) logScrollLimit() int {
	iw, ih := m.logInnerSize()
	if iw <= 0 || ih <= 0 {
		return 0
	}
	_, totalLines := m.logEntries(iw)
	if totalLines > ih {
		return totalLines - ih
	}
	return 0
}

// logInnerSize returns the usable Logs text width (inner width minus the
// scrollbar column) and inner height, matching View.
func (m Model) logInnerSize() (iw, ih int) {
	_, _, w, h := m.logPanelBounds()
	if w < 3 || h < 2 {
		return 0, 0
	}
	return w - 3, h - 2
}

// logPageStep is the number of lines pgup/pgdown scroll the Logs panel.
func (m Model) logPageStep() int {
	_, ih := m.logInnerSize()
	step := ih / 2
	if step < 1 {
		step = 1
	}
	return step
}

// layoutLogs computes the visible Logs panel lines and the exact hit boxes of
// the visible expand/collapse badges. renderLogs and handleMouse both use it
// so rendered cells and mouse targets always agree.
func (m Model) layoutLogs(ix, iy, iw, ih int) logsLayout {
	if iw <= 0 || ih <= 0 {
		return logsLayout{}
	}
	entries, totalLines := m.logEntries(iw)
	scroll := clampInt(m.logScroll, 0, max(0, totalLines-ih))
	start := 0
	if totalLines > ih {
		start = totalLines - ih
	}
	start -= scroll
	if start < 0 {
		start = 0
	}
	out := logsLayout{scroll: scroll, totalLines: totalLines}
	lineIdx := 0
	for _, el := range entries {
		for j, ln := range el.lines {
			row := lineIdx - start
			if row >= 0 && row < ih {
				out.lines = append(out.lines, ln)
				out.rowLogID = append(out.rowLogID, el.id)
				if j == 0 && el.badgeCol >= 0 {
					out.hits = append(out.hits, logBadgeHit{
						id: el.id,
						x:  ix + el.badgeCol,
						y:  iy + row,
						w:  el.badgeW,
					})
				}
			}
			lineIdx++
		}
	}
	return out
}

// repeatSuffixPlain returns the plain coalesced-duplicate counter for l
// (" x2", " x3", …), or "" for a single occurrence.
func repeatSuffixPlain(l LogEvent) string {
	if l.Repeat > 1 {
		return fmt.Sprintf(" x%d", l.Repeat)
	}
	return ""
}
