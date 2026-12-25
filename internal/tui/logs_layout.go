package tui

import (
	"fmt"
)

// logBadgeHit is the screen rectangle of one visible log badge.
type logBadgeHit struct {
	id          int
	x, y, width int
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
	lines       []string
	badgeColumn int
	badgeWidth  int
	id          int
}

// logEntries lays out every log entry for the given inner width and returns
// the entries plus the total number of visual lines.
func (model Model) logEntries(innerWidth int) ([]logEntryLayout, int) {
	entries := make([]logEntryLayout, 0, len(model.logs))
	totalLines := 0
	for _, entry := range model.logs {
		if !model.logVisible(entry) {
			continue
		}
		var lines []string
		badgeColumn, badgeWidth := -1, 0
		if model.expandedLogs[entry.ID] {
			lines, badgeColumn, badgeWidth = model.expandedLogLayout(entry, innerWidth)
		} else {
			var line string
			line, badgeColumn, badgeWidth = collapsedLogLine(entry, innerWidth)
			lines = []string{line}
		}
		entries = append(entries, logEntryLayout{
			lines:       lines,
			badgeColumn: badgeColumn,
			badgeWidth:  badgeWidth,
			id:          entry.ID,
		})
		totalLines += len(lines)
	}
	return entries, totalLines
}

// logScrollLimit returns the maximum scroll offset for the current Logs panel
// size and content.
func (model Model) logScrollLimit() int {
	innerWidth, innerHeight := model.logInnerSize()
	if innerWidth <= 0 || innerHeight <= 0 {
		return 0
	}
	_, totalLines := model.logEntries(innerWidth)
	if totalLines > innerHeight {
		return totalLines - innerHeight
	}
	return 0
}

// logInnerSize returns the usable Logs text width (inner width minus the
// scrollbar column) and inner height, matching View.
func (model Model) logInnerSize() (innerWidth, innerHeight int) {
	_, _, width, height := model.logPanelBounds()
	if width < 3 || height < 2 {
		return 0, 0
	}
	return width - 3, height - 2
}

// logPageStep is the number of lines pgup/pgdown scroll the Logs panel.
func (model Model) logPageStep() int {
	_, innerHeight := model.logInnerSize()
	step := innerHeight / 2
	if step < 1 {
		step = 1
	}
	return step
}

// layoutLogs computes the visible Logs panel lines and the exact hit boxes of
// the visible expand/collapse badges. renderLogs and handleMouse both use it
// so rendered cells and mouse targets always agree.
func (model Model) layoutLogs(innerX, innerY, innerWidth, innerHeight int) logsLayout {
	if innerWidth <= 0 || innerHeight <= 0 {
		return logsLayout{}
	}
	entries, totalLines := model.logEntries(innerWidth)
	scroll := clampInt(model.logScroll, 0, max(0, totalLines-innerHeight))
	start := 0
	if totalLines > innerHeight {
		start = totalLines - innerHeight
	}
	start -= scroll
	if start < 0 {
		start = 0
	}
	out := logsLayout{scroll: scroll, totalLines: totalLines}
	lineIdx := 0
	for _, entry := range entries {
		for j, lineText := range entry.lines {
			row := lineIdx - start
			if row >= 0 && row < innerHeight {
				out.lines = append(out.lines, lineText)
				out.rowLogID = append(out.rowLogID, entry.id)
				if j == 0 && entry.badgeColumn >= 0 {
					out.hits = append(out.hits, logBadgeHit{
						id:    entry.id,
						x:     innerX + entry.badgeColumn,
						y:     innerY + row,
						width: entry.badgeWidth,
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
func repeatSuffixPlain(entry LogEvent) string {
	if entry.Repeat > 1 {
		return fmt.Sprintf(" x%d", entry.Repeat)
	}
	return ""
}
