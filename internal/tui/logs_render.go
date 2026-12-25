package tui

import (
	"fmt"
	"time"

	"charm.land/lipgloss/v2"
)

const clickHereLabel = "[ Click Here ]"

const bottomPillLabel = "[ ↓ Bottom ]"

// Incoming-message prefixes are added in the rendering layer (after
// sanitizeText) so the emoji survive sanitization. The grid handles their
// wide-rune cell spans when placing them.
const (
	inAcceptedPrefix = "🤖 "
	inBlockedPrefix  = "🚫 "
)

// logTitle returns the Logs panel title, including the scroll offset when
// scrolled away from the bottom.
func logTitle(scroll int) string {
	if scroll > 0 {
		return fmt.Sprintf("Logs (↑%d)", scroll)
	}
	return "Logs"
}

// logFilterDefinition is one clickable Logs filter label.
type logFilterDefinition struct {
	key   string
	label string
}

// logFilterDefinitions are the Logs panel filter labels, in display order.
var logFilterDefinitions = []logFilterDefinition{
	{key: "all", label: "All"},
	{key: "ai", label: "AI"},
	{key: "wa", label: "WA"},
	{key: "err", label: "Err"},
}

// logFilterPill is one rendered Logs filter label and its screen hit box.
type logFilterPill struct {
	key      string
	rendered string
	hit      buttonHit
}

// layoutLogFilters lays out the Logs filter labels on the panel's top border,
// to the right of the title pill and reserving room for the [ ↓ Bottom ] pill
// on the far right. Both rendering and mouse hit-testing use this layout.
// Filters render as clean inline text (no pill background): the active
// filter is indigo, bold, and underlined; inactive filters are dim.
func layoutLogFilters(x, y, width int, title, active string) []logFilterPill {
	if width < 2 {
		return nil
	}
	offset := 2
	maxWidth := width - 1 - offset
	if maxWidth <= 0 {
		return nil
	}
	titleWidth := lipgloss.Width(renderPill(cPillBg, cMuted, false, title))
	if titleWidth > maxWidth {
		titleWidth = maxWidth
	}
	startX := x + offset + titleWidth + 1
	bottomW := lipgloss.Width(renderPill(cCyan, cBg, true, bottomPillLabel))
	// Leave one border cell between the filters and the bottom pill.
	rightLimit := x + width - 1 - bottomW - 1
	if active == "" {
		active = "all"
	}
	var pills []logFilterPill
	for _, definition := range logFilterDefinitions {
		var rendered string
		if definition.key == active {
			rendered = lipgloss.NewStyle().Foreground(cIndigo).Bold(true).Underline(true).Render(definition.label)
		} else {
			rendered = lipgloss.NewStyle().Foreground(cDim).Render(definition.label)
		}
		pillWidth := lipgloss.Width(rendered)
		if pillWidth <= 0 || startX+pillWidth > rightLimit {
			break
		}
		pills = append(pills, logFilterPill{
			key:      definition.key,
			rendered: rendered,
			hit:      buttonHit{x: startX, y: y, width: pillWidth},
		})
		startX += pillWidth + 1
	}
	return pills
}

// logFilterPills returns the current Logs filter labels and hit boxes.
func (model Model) logFilterPills() []logFilterPill {
	x, y, width, height := model.logPanelBounds()
	if width < 3 || height < 2 {
		return nil
	}
	layout := model.layoutLogs(x+1, y+1, width-3, height-2)
	return layoutLogFilters(x, y, width, logTitle(layout.scroll), model.logFilter)
}

// logBottomPill renders the [ ↓ Bottom ] pill and returns its exact screen
// hit box when the Logs panel is paused or scrolled away from the bottom.
func (model Model) logBottomPill() (rendered string, hit buttonHit, ok bool) {
	if !model.logPaused && model.logScroll <= 0 {
		return "", buttonHit{}, false
	}
	x, y, width, height := model.logPanelBounds()
	if width < 2 || height < 2 {
		return "", buttonHit{}, false
	}
	rendered = renderPill(cCyan, cBg, true, bottomPillLabel)
	pillWidth := lipgloss.Width(rendered)
	if pillWidth > width-2 {
		return "", buttonHit{}, false
	}
	offset := 2
	titleWidth := lipgloss.Width(renderPill(cPillBg, cMuted, false, logTitle(max(0, model.logScroll))))
	if maxWidth := width - 1 - offset; maxWidth <= 0 {
		titleWidth = 0
	} else if titleWidth > maxWidth {
		titleWidth = maxWidth
	}
	if offset+titleWidth > width-1-pillWidth {
		return "", buttonHit{}, false
	}
	return rendered, buttonHit{x: x + width - 1 - pillWidth, y: y, width: pillWidth}, true
}

// renderLogs draws the left log panel with color-coded lines.
func (model Model) renderLogs(canvas *grid, x, y, width, height int) {
	layout := model.layoutLogs(x+1, y+1, width-3, height-2)
	innerX, innerY, innerWidth, innerHeight := canvas.panelPill(x, y, width, height, logTitle(layout.scroll), cPillBg, cMuted, false)
	for _, pill := range layoutLogFilters(x, y, width, logTitle(layout.scroll), model.logFilter) {
		canvas.put(pill.hit.x, pill.hit.y, pill.rendered)
	}
	bottomRendered, bottomHit, bottomOK := model.logBottomPill()
	if bottomOK {
		canvas.put(bottomHit.x, bottomHit.y, bottomRendered)
	}
	// Live-search pill on the top border while searching or while a filter
	// stays active; it sits left of the [ ↓ Bottom ] pill, and the copy
	// notice stacks left of it.
	rightLimit := x + width - 1
	if bottomOK {
		rightLimit = bottomHit.x - 1
	}
	if model.logSearching || model.logSearch != "" {
		searchPill := renderPill(cCyan, cBg, true, "/ "+model.logSearch+"█")
		searchW := lipgloss.Width(searchPill)
		searchX := rightLimit - searchW
		if searchX >= x+2 && searchW <= width-4 {
			canvas.put(searchX, y, searchPill)
			rightLimit = searchX - 1
		}
	}
	if time.Now().Before(model.copyNoticeUntil) {
		notice := renderPill(cEmerald, cBg, true, "✓ Copied!")
		noticeWidth := lipgloss.Width(notice)
		noticeX := rightLimit - noticeWidth
		if noticeX >= x+2 && noticeWidth <= width-4 {
			canvas.put(noticeX, y, notice)
		}
	}
	if innerWidth <= 0 || innerHeight <= 0 {
		return
	}
	textWidth := innerWidth - 1
	if textWidth < 0 {
		textWidth = 0
	}
	for i, lineText := range layout.lines {
		canvas.put(innerX, innerY+i, fitStyled(lineText, textWidth))
	}
	if model.selActive && model.selDragging && textWidth > 0 {
		selStyle := lipgloss.NewStyle().
			Foreground(cText).
			Background(cActivePillBg)
		startX, startY, endX, endY := model.selectionBounds()
		for row := clampInt(startY, 0, innerHeight-1); row <= clampInt(endY, 0, innerHeight-1); row++ {
			selectionStart, selectionEnd := 0, textWidth-1
			if row == startY {
				selectionStart = startX
			}
			if row == endY {
				selectionEnd = endX
			}
			selectionStart = clampInt(selectionStart, 0, textWidth-1)
			selectionEnd = clampInt(selectionEnd, 0, textWidth-1)
			gridY := innerY + row
			if gridY < 0 || gridY >= canvas.height {
				continue
			}
			for col := selectionStart; col <= selectionEnd; col++ {
				gridX := innerX + col
				if gridX < 0 || gridX >= canvas.width {
					continue
				}
				// Style the base cell of a wide rune so selecting across an
				// emoji prefix highlights it cleanly.
				if canvas.cells[gridY][gridX].continuation {
					base := gridX - 1
					for base >= innerX && canvas.cells[gridY][base].continuation {
						base--
					}
					if base >= innerX {
						canvas.cells[gridY][base].style = selStyle
					}
				}
				canvas.cells[gridY][gridX].style = selStyle
			}
		}
	}
	if len(model.logs) == 0 && innerHeight > 0 {
		canvas.put(innerX, innerY, fitStyled(dimHint.Render("waiting for events…"), textWidth))
	}
	// Vertical scrollbar on the right inner edge.
	scrollbarX := x + width - 2
	trackStyle := lipgloss.NewStyle().Foreground(cBorder)
	thumbStyle := lipgloss.NewStyle().Foreground(cBorder)
	thumbH := innerHeight
	thumbTop := innerY
	if layout.totalLines > innerHeight {
		thumbH = innerHeight * innerHeight / layout.totalLines
		if thumbH < 1 {
			thumbH = 1
		}
		maxScroll := layout.totalLines - innerHeight
		travel := innerHeight - thumbH
		if maxScroll > 0 && travel > 0 {
			thumbTop = innerY + travel - layout.scroll*travel/maxScroll
		}
	} else {
		thumbStyle = lipgloss.NewStyle().Foreground(cBorder)
	}
	for row := range innerHeight {
		rowY := innerY + row
		canvas.put(scrollbarX, rowY, trackStyle.Render("│"))
		if rowY >= thumbTop && rowY < thumbTop+thumbH {
			canvas.put(scrollbarX, rowY, thumbStyle.Render("█"))
		}
	}
}
