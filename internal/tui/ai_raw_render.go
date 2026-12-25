package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// aiRawGeometry holds the shared master-detail layout geometry for
// rendering, keys, and mouse hit-testing.
type aiRawGeometry struct {
	ok               bool
	x, y, w, h       int // outer panel
	ix, iy, iw, ih   int // inner panel
	leftX, leftW     int
	rightX, rightW   int
	dividerX         int
	listY, listH     int
	detailY, detailH int
}

// aiRawPanelBounds returns the outer rectangle of the AI Raw panel.
func (m Model) aiRawPanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabH + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return 0, tabH, w, h
}

// aiRawLayout computes the ~30/70 master-detail inner layout, reserving the
// header row above the list and detail panes.
func (m Model) aiRawLayout() aiRawGeometry {
	var g aiRawGeometry
	g.x, g.y, g.w, g.h = m.aiRawPanelBounds()
	if g.w < 5 || g.h < 4 {
		return g
	}
	g.ix, g.iy, g.iw, g.ih = g.x+1, g.y+1, g.w-2, g.h-2
	if g.iw < 5 || g.ih < 2 {
		return g
	}
	g.leftW = (g.iw - 1) * 30 / 100
	if g.leftW < 1 {
		g.leftW = 1
	}
	if g.leftW > g.iw-2 {
		g.leftW = g.iw - 2
	}
	g.rightW = g.iw - g.leftW - 1
	if g.leftW < 1 || g.rightW < 1 {
		return g
	}
	g.leftX = g.ix
	g.dividerX = g.ix + g.leftW
	g.rightX = g.dividerX + 1
	g.listY = g.iy + 1
	g.detailY = g.iy + 1
	g.listH = g.ih - 1
	if g.listH < 0 {
		g.listH = 0
	}
	g.detailH = g.listH
	g.ok = true
	return g
}

// wrapAIRawPayload splits a raw payload into visual lines of at most width
// cells, preserving blank lines. Tabs become two spaces so JSON alignment
// is not expanded by the terminal.
func wrapAIRawPayload(payload string, width int) []string {
	if width <= 0 {
		width = 1
	}
	if payload == "" {
		return []string{""}
	}
	rawLines := strings.Split(payload, "\n")
	out := make([]string, 0, len(rawLines))
	for _, rl := range rawLines {
		rl = ansi.Strip(rl)
		rl = strings.ReplaceAll(rl, "\t", "  ")
		if rl == "" {
			out = append(out, "")
			continue
		}
		out = append(out, strings.Split(ansi.Wrap(rl, width, ""), "\n")...)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// renderAIRaw draws the full-screen AI Raw tab: captured REQ/RES list on the
// left (~30%) and the selected raw payload on the right (~70%), separated by
// a crisp vertical divider like the Manage tab.
func (m Model) renderAIRaw(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	g.panel(x, y, w, h, "")

	l := m.aiRawLayout()
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	if l.ok {
		g.put(l.dividerX, y, sepStyle.Render("┬"))
		for row := 0; row < l.ih; row++ {
			g.put(l.dividerX, l.iy+row, sepStyle.Render("│"))
		}
		if y+h-1 < g.h {
			g.put(l.dividerX, y+h-1, sepStyle.Render("┴"))
		}
	}

	// Status pill on the top-right border (like Manage), or the transient
	// "✓ Copied!" notice right after a copy.
	topLeftLimit := x + w - 1
	statusText := m.aiRawStatus
	statusErr := m.aiRawStatusErr
	if statusText == "" && time.Now().Before(m.aiRawCopyNoticeUntil) {
		statusText = "✓ Copied!"
		statusErr = false
	}
	if statusText != "" {
		fg := color.Color(cEmerald)
		if statusErr {
			fg = color.Color(cRose)
		}
		pill := renderPill(cPillBg, fg, false, " "+sanitizeText(statusText)+" ")
		if maxW := w - 4; maxW > 0 {
			if lipgloss.Width(pill) > maxW {
				pill = truncateStyled(pill, maxW)
			}
			if sx := x + w - 1 - lipgloss.Width(pill); sx >= x+1 {
				g.put(sx, y, pill)
				topLeftLimit = sx - 1
			}
		}
	}
	// Live-search pill on the top border while searching or while the
	// query stays active.
	if m.aiRawSearching || m.aiRawSearch != "" {
		label := "/ " + sanitizeText(m.aiRawSearch)
		if m.aiRawSearching {
			label += "█"
		}
		searchPill := renderPill(cCyan, cBg, true, label)
		// Leave one border cell between the search bar and the status pill.
		if maxW := topLeftLimit - (x + 2) - 1; maxW > 0 {
			if lipgloss.Width(searchPill) > maxW {
				searchPill = truncateStyled(searchPill, maxW)
			}
			g.put(x+2, y, searchPill)
			topLeftLimit = x + 2 + lipgloss.Width(searchPill)
		}
	}
	// Subtle direction-filter indicator pill on the top border when a
	// non-"all" filter is active, right-aligned before the status pill.
	filterNorm := strings.ToLower(strings.TrimSpace(m.aiRawFilter))
	if filterNorm != "" && filterNorm != "all" {
		filterPill := renderPill(cPillBg, cMuted, false, " "+strings.ToUpper(filterNorm)+" ")
		pw := lipgloss.Width(filterPill)
		if maxW := topLeftLimit - (x + 2); maxW > 0 {
			if pw > maxW {
				filterPill = truncateStyled(filterPill, maxW)
				pw = lipgloss.Width(filterPill)
			}
			if sx := topLeftLimit - pw; sx >= x+2 {
				g.put(sx, y, filterPill)
			}
		}
	}

	if !l.ok {
		return
	}

	// Headers.
	filtered := m.filteredAIRawEvents()
	leftTitle := fmt.Sprintf("Captured · %d", len(m.aiRawEvents))
	if len(filtered) != len(m.aiRawEvents) {
		leftTitle = fmt.Sprintf("Captured · %d/%d", len(filtered), len(m.aiRawEvents))
	}
	if fn := strings.ToLower(strings.TrimSpace(m.aiRawFilter)); fn != "" && fn != "all" {
		leftTitle += " [" + strings.ToUpper(fn) + "]"
	}
	g.put(l.leftX, l.iy, sectionDivider(leftTitle, l.leftW))
	ev, has := m.selectedAIRawEvent()
	rightTitle := "Payload"
	if has {
		dir := sanitizeText(ev.Direction)
		if dir == "" {
			dir = "REQ"
		}
		rightTitle = "Payload · " + dir
		if model := sanitizeText(ev.Model); model != "" {
			rightTitle += " · " + model
		}
		if summary := sanitizeText(ev.Summary); summary != "" {
			rightTitle += " · " + summary
		}
		if m.aiRawDetailScroll > 0 {
			rightTitle += fmt.Sprintf(" ↑%d", m.aiRawDetailScroll)
		}
	}
	g.put(l.rightX, l.iy, sectionDivider(rightTitle, l.rightW))

	// Left pane: newest entry at the top.
	n := len(filtered)
	if n == 0 {
		if l.listH > 0 {
			msg := "no captured AI traffic yet"
			if len(m.aiRawEvents) > 0 {
				msg = "no matching AI traffic"
			}
			g.put(l.leftX, l.listY, fitStyled(dimHint.Render(msg), l.leftW))
		}
	} else {
		scroll := clampInt(m.aiRawScroll, 0, max(0, n-l.listH))
		for row := 0; row < l.listH; row++ {
			displayIdx := scroll + row
			if displayIdx >= n {
				break
			}
			storageIdx := n - 1 - displayIdx
			line := m.renderAIRawRow(filtered[storageIdx], storageIdx == m.aiRawFocus, l.leftW)
			g.put(l.leftX, l.listY+row, fitStyled(line, l.leftW))
		}
	}

	// Right pane: scrollable raw payload for the selected entry.
	if !has {
		if l.detailH > 0 {
			g.put(l.rightX, l.detailY, fitStyled(dimHint.Render("waiting for AI traffic…"), l.rightW))
		}
		return
	}
	lines := wrapAIRawPayload(ev.Payload, l.rightW)
	detailScroll := clampInt(m.aiRawDetailScroll, 0, max(0, len(lines)-l.detailH))
	textStyle := lipgloss.NewStyle().Foreground(cText)
	for row := 0; row < l.detailH; row++ {
		idx := detailScroll + row
		if idx >= len(lines) {
			break
		}
		g.put(l.rightX, l.detailY+row, fitStyled(textStyle.Render(lines[idx]), l.rightW))
	}
}

// renderAIRawRow renders one captured entry: selection prefix, timestamp,
// colored direction (REQ cyan, RES emerald), user, and summary.
func (m Model) renderAIRawRow(ev AIRawEvent, selected bool, width int) string {
	dir := sanitizeText(ev.Direction)
	if dir == "" {
		dir = "REQ"
	}
	dirStyle := lipgloss.NewStyle().Foreground(cMuted)
	switch strings.ToUpper(dir) {
	case "REQ":
		dirStyle = lipgloss.NewStyle().Foreground(cCyan)
	case "RES":
		dirStyle = lipgloss.NewStyle().Foreground(cEmerald)
	}
	ts := ev.At.Format("15:04:05")
	user := sanitizeText(ev.User)
	summary := sanitizeText(ev.Summary)

	var prefix string
	userStyle := lipgloss.NewStyle().Foreground(cText)
	if selected {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		userStyle = lipgloss.NewStyle().Foreground(cBright)
	} else {
		prefix = "  "
	}
	head := prefix + lipgloss.NewStyle().Foreground(cDim).Render(ts) + " " + dirStyle.Render(dir)
	headW := lipgloss.Width(head)
	if width <= 0 || headW >= width {
		return truncateStyled(head, max(width, 0))
	}
	// Remaining room for " user summary" (one separator space before user,
	// one before summary).
	room := width - headW - 1
	if room <= 0 {
		return truncateStyled(head, width)
	}
	userShown := user
	if lipgloss.Width(userShown) > room {
		if room == 1 {
			userShown = ansi.Truncate(userShown, room, "")
		} else {
			userShown = ansi.Truncate(userShown, room, "…")
		}
		summary = ""
	} else if summary != "" {
		sumRoom := room - lipgloss.Width(userShown) - 1
		if sumRoom <= 0 {
			summary = ""
		} else if lipgloss.Width(summary) > sumRoom {
			if sumRoom == 1 {
				summary = ansi.Truncate(summary, sumRoom, "")
			} else {
				summary = ansi.Truncate(summary, sumRoom, "…")
			}
		}
	}
	line := head
	if userShown != "" {
		line += " " + userStyle.Render(userShown)
	}
	if summary != "" {
		line += " " + lipgloss.NewStyle().Foreground(cMuted).Render(summary)
	}
	return truncateStyled(line, width)
}
