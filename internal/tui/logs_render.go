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
func layoutLogFilters(x, y, w int, title, active string) []logFilterPill {
	if w < 2 {
		return nil
	}
	offset := 2
	maxW := w - 1 - offset
	if maxW <= 0 {
		return nil
	}
	titleW := lipgloss.Width(renderPill(cPillBg, cMuted, false, title))
	if titleW > maxW {
		titleW = maxW
	}
	startX := x + offset + titleW + 1
	bottomW := lipgloss.Width(renderPill(cCyan, cBg, true, bottomPillLabel))
	// Leave one border cell between the filters and the bottom pill.
	rightLimit := x + w - 1 - bottomW - 1
	if active == "" {
		active = "all"
	}
	var pills []logFilterPill
	for _, f := range logFilterDefinitions {
		var rendered string
		if f.key == active {
			rendered = lipgloss.NewStyle().Foreground(cIndigo).Bold(true).Underline(true).Render(f.label)
		} else {
			rendered = lipgloss.NewStyle().Foreground(cDim).Render(f.label)
		}
		pw := lipgloss.Width(rendered)
		if pw <= 0 || startX+pw > rightLimit {
			break
		}
		pills = append(pills, logFilterPill{
			key:      f.key,
			rendered: rendered,
			hit:      buttonHit{x: startX, y: y, w: pw},
		})
		startX += pw + 1
	}
	return pills
}

// logFilterPills returns the current Logs filter labels and hit boxes.
func (m Model) logFilterPills() []logFilterPill {
	x, y, w, h := m.logPanelBounds()
	if w < 3 || h < 2 {
		return nil
	}
	layout := m.layoutLogs(x+1, y+1, w-3, h-2)
	return layoutLogFilters(x, y, w, logTitle(layout.scroll), m.logFilter)
}

// logBottomPill renders the [ ↓ Bottom ] pill and returns its exact screen
// hit box when the Logs panel is paused or scrolled away from the bottom.
func (m Model) logBottomPill() (rendered string, hit buttonHit, ok bool) {
	if !m.logPaused && m.logScroll <= 0 {
		return "", buttonHit{}, false
	}
	x, y, w, h := m.logPanelBounds()
	if w < 2 || h < 2 {
		return "", buttonHit{}, false
	}
	rendered = renderPill(cCyan, cBg, true, bottomPillLabel)
	pw := lipgloss.Width(rendered)
	if pw > w-2 {
		return "", buttonHit{}, false
	}
	offset := 2
	tw := lipgloss.Width(renderPill(cPillBg, cMuted, false, logTitle(max(0, m.logScroll))))
	if maxW := w - 1 - offset; maxW <= 0 {
		tw = 0
	} else if tw > maxW {
		tw = maxW
	}
	if offset+tw > w-1-pw {
		return "", buttonHit{}, false
	}
	return rendered, buttonHit{x: x + w - 1 - pw, y: y, w: pw}, true
}

// renderLogs draws the left log panel with color-coded lines.
func (m Model) renderLogs(g *grid, x, y, w, h int) {
	layout := m.layoutLogs(x+1, y+1, w-3, h-2)
	ix, iy, iw, ih := g.panelPill(x, y, w, h, logTitle(layout.scroll), cPillBg, cMuted, false)
	for _, pill := range layoutLogFilters(x, y, w, logTitle(layout.scroll), m.logFilter) {
		g.put(pill.hit.x, pill.hit.y, pill.rendered)
	}
	bottomRendered, bottomHit, bottomOK := m.logBottomPill()
	if bottomOK {
		g.put(bottomHit.x, bottomHit.y, bottomRendered)
	}
	// Live-search pill on the top border while searching or while a filter
	// stays active; it sits left of the [ ↓ Bottom ] pill, and the copy
	// notice stacks left of it.
	rightLimit := x + w - 1
	if bottomOK {
		rightLimit = bottomHit.x - 1
	}
	if m.logSearching || m.logSearch != "" {
		searchPill := renderPill(cCyan, cBg, true, "/ "+m.logSearch+"█")
		searchW := lipgloss.Width(searchPill)
		searchX := rightLimit - searchW
		if searchX >= x+2 && searchW <= w-4 {
			g.put(searchX, y, searchPill)
			rightLimit = searchX - 1
		}
	}
	if time.Now().Before(m.copyNoticeUntil) {
		notice := renderPill(cEmerald, cBg, true, "✓ Copied!")
		nw := lipgloss.Width(notice)
		nx := rightLimit - nw
		if nx >= x+2 && nw <= w-4 {
			g.put(nx, y, notice)
		}
	}
	if iw <= 0 || ih <= 0 {
		return
	}
	textW := iw - 1
	if textW < 0 {
		textW = 0
	}
	for i, ln := range layout.lines {
		g.put(ix, iy+i, fitStyled(ln, textW))
	}
	if m.selActive && m.selDragging && textW > 0 {
		selStyle := lipgloss.NewStyle().
			Foreground(cText).
			Background(cActivePillBg)
		startX, startY, endX, endY := m.selectionBounds()
		for row := clampInt(startY, 0, ih-1); row <= clampInt(endY, 0, ih-1); row++ {
			c0, c1 := 0, textW-1
			if row == startY {
				c0 = startX
			}
			if row == endY {
				c1 = endX
			}
			c0 = clampInt(c0, 0, textW-1)
			c1 = clampInt(c1, 0, textW-1)
			gy := iy + row
			if gy < 0 || gy >= g.h {
				continue
			}
			for col := c0; col <= c1; col++ {
				gx := ix + col
				if gx < 0 || gx >= g.w {
					continue
				}
				// Style the base cell of a wide rune so selecting across an
				// emoji prefix highlights it cleanly.
				if g.cells[gy][gx].cont {
					b := gx - 1
					for b >= ix && g.cells[gy][b].cont {
						b--
					}
					if b >= ix {
						g.cells[gy][b].style = selStyle
					}
				}
				g.cells[gy][gx].style = selStyle
			}
		}
	}
	if len(m.logs) == 0 && ih > 0 {
		g.put(ix, iy, fitStyled(dimHint.Render("waiting for events…"), textW))
	}
	// Vertical scrollbar on the right inner edge.
	sx := x + w - 2
	trackStyle := lipgloss.NewStyle().Foreground(cBorder)
	thumbStyle := lipgloss.NewStyle().Foreground(cBorder)
	thumbH := ih
	thumbTop := iy
	if layout.totalLines > ih {
		thumbH = ih * ih / layout.totalLines
		if thumbH < 1 {
			thumbH = 1
		}
		maxScroll := layout.totalLines - ih
		travel := ih - thumbH
		if maxScroll > 0 && travel > 0 {
			thumbTop = iy + travel - layout.scroll*travel/maxScroll
		}
	} else {
		thumbStyle = lipgloss.NewStyle().Foreground(cBorder)
	}
	for row := range ih {
		sy := iy + row
		g.put(sx, sy, trackStyle.Render("│"))
		if sy >= thumbTop && sy < thumbTop+thumbH {
			g.put(sx, sy, thumbStyle.Render("█"))
		}
	}
}
