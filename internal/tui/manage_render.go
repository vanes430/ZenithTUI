package tui

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"
)

// mouse hit-testing. Users and Groups are two separate bordered cards side
// by side with a 1-column gap: leftCardW + 1 + rightCardW == w, and both
// cards share the same y/h so they are exactly the same height.
// leftX/leftW and rightX/rightW are the inner content columns (inside the
// card borders) used for rows, buttons, and hit-testing.
type manageGeometry struct {
	ok                     bool
	x, y, w, h             int // area spanning both cards
	leftCardX, leftCardW   int // Users card outer border rect
	rightCardX, rightCardW int // Groups card outer border rect
	leftX, leftW           int // Users inner content column
	rightX, rightW         int // Groups inner content column
	headerY                int
	listY, listH, btnY     int
}

// managePanelBounds returns the outer rectangle of the Manage panel.
func (m Model) managePanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabHeight + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return 0, tabHeight, w, h
}

// manageLayout computes the two-card layout: the Users card on the left and
// the Groups card on the right, separated by a 1-column gap. Both cards
// share y/h (exactly the same height) and their outer widths plus the gap
// sum to the full panel width, so nothing wraps or overflows. Inside each
// card the inner content reserves a header row, the list rows, and a bottom
// button row.
func (m Model) manageLayout() manageGeometry {
	var g manageGeometry
	g.x, g.y, g.w, g.h = m.managePanelBounds()
	if g.w < 7 || g.h < 4 {
		return g
	}
	// Two complete card borders plus the 1-column gap:
	// leftCardW + 1 + rightCardW == w. Groups (right) gets ~25% of avail
	// (half its previous half-width, floored at 22 cols when avail >= 48,
	// otherwise avail/4 clamped to >= 3); Users (left) gets the rest (~75%).
	avail := g.w - 1
	if avail < 6 {
		return g
	}
	g.rightCardW = avail / 4
	if avail >= 48 && g.rightCardW < 22 {
		g.rightCardW = 22
	}
	if g.rightCardW < 3 {
		g.rightCardW = 3
	}
	g.leftCardW = avail - g.rightCardW
	if g.leftCardW < 3 || g.rightCardW < 3 {
		return g
	}
	g.leftCardX = g.x
	g.rightCardX = g.x + g.leftCardW + 1
	ih := g.h - 2
	if ih < 2 {
		return g
	}
	g.leftX = g.leftCardX + 1
	g.leftW = g.leftCardW - 2
	g.rightX = g.rightCardX + 1
	g.rightW = g.rightCardW - 2
	if g.leftW < 1 || g.rightW < 1 {
		return g
	}
	g.headerY = g.y + 1
	g.listY = g.y + 2
	g.btnY = g.y + g.h - 2
	g.listH = ih - 2
	if g.listH < 0 {
		g.listH = 0
	}
	g.ok = true
	return g
}

// manageCardBorder returns the border color for one Manage card: the
// focused card gets the Dracula Violet accent border, the unfocused card
// the muted border.
func manageCardBorder(focused bool) color.Color {
	if focused {
		return cViolet
	}
	return cBorder
}

// drawManageCard draws one complete rounded-border card at (x,y,w,h) in
// borderColor, without any title (headers are drawn inside the card).
func drawManageCard(g *grid, x, y, w, h int, borderColor color.Color) {
	if w < 2 || h < 2 {
		return
	}
	g.put(x, y, borderLine("╭", "─", "╮", w, borderColor))
	if y+h-1 < g.h {
		g.put(x, y+h-1, borderLine("╰", "─", "╯", w, borderColor))
	}
	side := lipgloss.NewStyle().Foreground(borderColor).Render("│")
	for dy := 1; dy < h-1; dy++ {
		if y+dy >= g.h {
			break
		}
		g.put(x, y+dy, side)
		g.put(x+w-1, y+dy, side)
	}
}

// renderManage draws the full-screen Manage tab as two separate bordered
// cards side by side with a 1-column gap: Users (left) and Groups (right).
// The focused card carries the violet accent border; the unfocused card
// stays muted.
func (m Model) renderManage(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}

	l := m.manageLayout()
	if l.ok {
		drawManageCard(g, l.leftCardX, y, l.leftCardW, l.h, manageCardBorder(m.manageCol == 0))
		drawManageCard(g, l.rightCardX, y, l.rightCardW, l.h, manageCardBorder(m.manageCol == 1))
	} else {
		g.panel(x, y, w, h, "")
	}

	if m.manageSearching || m.manageSearch != "" {
		label := "/ " + sanitizeText(m.manageSearch)
		if m.manageSearching {
			label += "█"
		}
		searchPill := renderPill(cIndigo, cBg, m.manageSearching, label)
		// On the Users card's top border, clamped so it never crosses the
		// 1-column gap into the Groups card.
		cardLeft, cardRight := x, x+w-1
		if l.ok {
			cardLeft, cardRight = l.leftCardX, l.leftCardX+l.leftCardW-1
		}
		if maxW := cardRight - (cardLeft + 2) - 1; maxW > 0 {
			if lipgloss.Width(searchPill) > maxW {
				searchPill = truncateStyled(searchPill, maxW)
			}
			g.put(cardLeft+2, y, searchPill)
		}
	}
	if m.manageStatus != "" {
		fg := color.Color(cEmerald)
		if m.manageStatusErr {
			fg = cRose
		}
		pill := renderPill(cPillBg, fg, false, " "+sanitizeText(m.manageStatus)+" ")
		// On the Groups card's top border (the shared area's top-right when
		// the layout is too small for two cards), clear of the bottom buttons.
		cardLeft, cardRight := x, x+w-1
		if l.ok {
			cardLeft, cardRight = l.rightCardX, l.rightCardX+l.rightCardW-1
		}
		if maxW := cardRight - cardLeft - 2; maxW > 0 {
			pw := lipgloss.Width(pill)
			if pw > maxW {
				pill = truncateStyled(pill, maxW)
				pw = lipgloss.Width(pill)
			}
			if sx := cardRight - pw + 1; sx >= cardLeft+1 {
				g.put(sx, y, pill)
			}
		}
	}

	if !l.ok {
		return
	}
	users := m.filteredManageUsers()
	groups := m.filteredManageGroups()
	filtering := m.manageSearchQuery() != ""
	userTitle := fmt.Sprintf("Users · %d", len(m.manageUsers))
	groupTitle := fmt.Sprintf("Groups · %d", len(m.manageGroups))
	if filtering {
		userTitle = fmt.Sprintf("Users · %d/%d", len(users), len(m.manageUsers))
		groupTitle = fmt.Sprintf("Groups · %d/%d", len(groups), len(m.manageGroups))
	}
	g.put(l.leftX, l.headerY, sectionDivider(userTitle, l.leftW))
	g.put(l.rightX, l.headerY, sectionDivider(groupTitle, l.rightW))

	// Left column: Users list.
	if len(users) == 0 {
		msg := dimHint.Render("no users yet")
		if filtering {
			msg = dimHint.Render("no matching users")
		}
		if m.manageLoading {
			msg = dimHint.Render("loading…")
		} else if m.manageErr != "" {
			msg = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.manageErr))
		} else if !m.manageLoaded {
			msg = dimHint.Render("open Refresh to load")
		}
		if l.listH > 0 {
			g.put(l.leftX, l.listY, fitStyled(msg, l.leftW))
		}
	} else {
		scroll := clampInt(m.manageUserScroll, 0, max(0, len(users)-l.listH))
		for row := 0; row < l.listH; row++ {
			idx := scroll + row
			if idx >= len(users) {
				break
			}
			selected := idx == m.manageUserFocus
			line := m.renderManageUserRow(users[idx], selected, m.manageCol == 0, l.leftW)
			g.put(l.leftX, l.listY+row, fitStyled(line, l.leftW))
		}
	}

	// Right column: Groups list.
	if len(groups) == 0 {
		msg := dimHint.Render("no groups")
		if filtering {
			msg = dimHint.Render("no matching groups")
		}
		if m.manageLoading {
			msg = dimHint.Render("loading…")
		} else if m.manageErr != "" {
			msg = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(m.manageErr))
		} else if !m.manageLoaded {
			msg = dimHint.Render("open Refresh to load")
		}
		if l.listH > 0 {
			g.put(l.rightX, l.listY, fitStyled(msg, l.rightW))
		}
	} else {
		scroll := clampInt(m.manageGroupScroll, 0, max(0, len(groups)-l.listH))
		for row := 0; row < l.listH; row++ {
			idx := scroll + row
			if idx >= len(groups) {
				break
			}
			selected := idx == m.manageGroupFocus
			line := m.renderManageGroupRow(groups[idx], selected, m.manageCol == 1, l.rightW)
			g.put(l.rightX, l.listY+row, fitStyled(line, l.rightW))
		}
	}

	for _, b := range m.manageButtons(l) {
		g.put(b.hit.x, b.hit.y, b.rendered)
	}
}
