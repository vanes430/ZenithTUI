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
	ok                         bool
	x, y, width, height        int // area spanning both cards
	leftCardX, leftCardWidth   int // Users card outer border rect
	rightCardX, rightCardWidth int // Groups card outer border rect
	leftX, leftWidth           int // Users inner content column
	rightX, rightWidth         int // Groups inner content column
	headerY                    int
	listY, listHeight, btnY    int
}

// managePanelBounds returns the outer rectangle of the Manage panel.
func (model Model) managePanelBounds() (x, y, width, height int) {
	width = model.width
	if width <= 0 {
		width = 120
	}
	height = model.height
	if height <= 0 {
		height = 40
	}
	height -= tabHeight + model.footerHeight()
	if height < 0 {
		height = 0
	}
	return 0, tabHeight, width, height
}

// manageLayout computes the two-card layout: the Users card on the left and
// the Groups card on the right, separated by a 1-column gap. Both cards
// share y/h (exactly the same height) and their outer widths plus the gap
// sum to the full panel width, so nothing wraps or overflows. Inside each
// card the inner content reserves a header row, the list rows, and a bottom
// button row.
func (model Model) manageLayout() manageGeometry {
	var geometry manageGeometry
	geometry.x, geometry.y, geometry.width, geometry.height = model.managePanelBounds()
	if geometry.width < 7 || geometry.height < 4 {
		return geometry
	}
	// Two complete card borders plus the 1-column gap:
	// leftCardW + 1 + rightCardW == w. Groups (right) gets ~25% of avail
	// (half its previous half-width, floored at 22 cols when avail >= 48,
	// otherwise avail/4 clamped to >= 3); Users (left) gets the rest (~75%).
	available := geometry.width - 1
	if available < 6 {
		return geometry
	}
	geometry.rightCardWidth = available / 4
	if available >= 48 && geometry.rightCardWidth < 22 {
		geometry.rightCardWidth = 22
	}
	if geometry.rightCardWidth < 3 {
		geometry.rightCardWidth = 3
	}
	geometry.leftCardWidth = available - geometry.rightCardWidth
	if geometry.leftCardWidth < 3 || geometry.rightCardWidth < 3 {
		return geometry
	}
	geometry.leftCardX = geometry.x
	geometry.rightCardX = geometry.x + geometry.leftCardWidth + 1
	innerHeight := geometry.height - 2
	if innerHeight < 2 {
		return geometry
	}
	geometry.leftX = geometry.leftCardX + 1
	geometry.leftWidth = geometry.leftCardWidth - 2
	geometry.rightX = geometry.rightCardX + 1
	geometry.rightWidth = geometry.rightCardWidth - 2
	if geometry.leftWidth < 1 || geometry.rightWidth < 1 {
		return geometry
	}
	geometry.headerY = geometry.y + 1
	geometry.listY = geometry.y + 2
	geometry.btnY = geometry.y + geometry.height - 2
	geometry.listHeight = innerHeight - 2
	if geometry.listHeight < 0 {
		geometry.listHeight = 0
	}
	geometry.ok = true
	return geometry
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
func drawManageCard(canvas *grid, x, y, width, height int, borderColor color.Color) {
	if width < 2 || height < 2 {
		return
	}
	canvas.put(x, y, borderLine("╭", "─", "╮", width, borderColor))
	if y+height-1 < canvas.height {
		canvas.put(x, y+height-1, borderLine("╰", "─", "╯", width, borderColor))
	}
	side := lipgloss.NewStyle().Foreground(borderColor).Render("│")
	for offsetY := 1; offsetY < height-1; offsetY++ {
		if y+offsetY >= canvas.height {
			break
		}
		canvas.put(x, y+offsetY, side)
		canvas.put(x+width-1, y+offsetY, side)
	}
}

// renderManage draws the full-screen Manage tab as two separate bordered
// cards side by side with a 1-column gap: Users (left) and Groups (right).
// The focused card carries the violet accent border; the unfocused card
// stays muted.
func (model Model) renderManage(canvas *grid, x, y, width, height int) {
	if width < 2 || height < 2 {
		return
	}

	layout := model.manageLayout()
	if layout.ok {
		drawManageCard(canvas, layout.leftCardX, y, layout.leftCardWidth, layout.height, manageCardBorder(model.manageCol == 0))
		drawManageCard(canvas, layout.rightCardX, y, layout.rightCardWidth, layout.height, manageCardBorder(model.manageCol == 1))
	} else {
		canvas.panel(x, y, width, height, "")
	}

	if model.manageSearching || model.manageSearch != "" {
		label := "/ " + sanitizeText(model.manageSearch)
		if model.manageSearching {
			label += "█"
		}
		searchPill := renderPill(cIndigo, cBg, model.manageSearching, label)
		// On the Users card's top border, clamped so it never crosses the
		// 1-column gap into the Groups card.
		cardLeft, cardRight := x, x+width-1
		if layout.ok {
			cardLeft, cardRight = layout.leftCardX, layout.leftCardX+layout.leftCardWidth-1
		}
		if maxWidth := cardRight - (cardLeft + 2) - 1; maxWidth > 0 {
			if lipgloss.Width(searchPill) > maxWidth {
				searchPill = truncateStyled(searchPill, maxWidth)
			}
			canvas.put(cardLeft+2, y, searchPill)
		}
	}
	if model.manageStatus != "" {
		foreground := color.Color(cEmerald)
		if model.manageStatusErr {
			foreground = cRose
		}
		pill := renderPill(cPillBg, foreground, false, " "+sanitizeText(model.manageStatus)+" ")
		// On the Groups card's top border (the shared area's top-right when
		// the layout is too small for two cards), clear of the bottom buttons.
		cardLeft, cardRight := x, x+width-1
		if layout.ok {
			cardLeft, cardRight = layout.rightCardX, layout.rightCardX+layout.rightCardWidth-1
		}
		if maxWidth := cardRight - cardLeft - 2; maxWidth > 0 {
			pillWidth := lipgloss.Width(pill)
			if pillWidth > maxWidth {
				pill = truncateStyled(pill, maxWidth)
				pillWidth = lipgloss.Width(pill)
			}
			if startX := cardRight - pillWidth + 1; startX >= cardLeft+1 {
				canvas.put(startX, y, pill)
			}
		}
	}

	if !layout.ok {
		return
	}
	users := model.filteredManageUsers()
	groups := model.filteredManageGroups()
	filtering := model.manageSearchQuery() != ""
	userTitle := fmt.Sprintf("Users · %d", len(model.manageUsers))
	groupTitle := fmt.Sprintf("Groups · %d", len(model.manageGroups))
	if filtering {
		userTitle = fmt.Sprintf("Users · %d/%d", len(users), len(model.manageUsers))
		groupTitle = fmt.Sprintf("Groups · %d/%d", len(groups), len(model.manageGroups))
	}
	canvas.put(layout.leftX, layout.headerY, sectionDivider(userTitle, layout.leftWidth))
	canvas.put(layout.rightX, layout.headerY, sectionDivider(groupTitle, layout.rightWidth))

	// Left column: Users list.
	if len(users) == 0 {
		message := dimHint.Render("no users yet")
		if filtering {
			message = dimHint.Render("no matching users")
		}
		if model.manageLoading {
			message = dimHint.Render("loading…")
		} else if model.manageErr != "" {
			message = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(model.manageErr))
		} else if !model.manageLoaded {
			message = dimHint.Render("open Refresh to load")
		}
		if layout.listHeight > 0 {
			canvas.put(layout.leftX, layout.listY, fitStyled(message, layout.leftWidth))
		}
	} else {
		scroll := clampInt(model.manageUserScroll, 0, max(0, len(users)-layout.listHeight))
		for row := 0; row < layout.listHeight; row++ {
			index := scroll + row
			if index >= len(users) {
				break
			}
			selected := index == model.manageUserFocus
			line := model.renderManageUserRow(users[index], selected, model.manageCol == 0, layout.leftWidth)
			canvas.put(layout.leftX, layout.listY+row, fitStyled(line, layout.leftWidth))
		}
	}

	// Right column: Groups list.
	if len(groups) == 0 {
		message := dimHint.Render("no groups")
		if filtering {
			message = dimHint.Render("no matching groups")
		}
		if model.manageLoading {
			message = dimHint.Render("loading…")
		} else if model.manageErr != "" {
			message = lipgloss.NewStyle().Foreground(cRose).Render("error: " + sanitizeText(model.manageErr))
		} else if !model.manageLoaded {
			message = dimHint.Render("open Refresh to load")
		}
		if layout.listHeight > 0 {
			canvas.put(layout.rightX, layout.listY, fitStyled(message, layout.rightWidth))
		}
	} else {
		scroll := clampInt(model.manageGroupScroll, 0, max(0, len(groups)-layout.listHeight))
		for row := 0; row < layout.listHeight; row++ {
			index := scroll + row
			if index >= len(groups) {
				break
			}
			selected := index == model.manageGroupFocus
			line := model.renderManageGroupRow(groups[index], selected, model.manageCol == 1, layout.rightWidth)
			canvas.put(layout.rightX, layout.listY+row, fitStyled(line, layout.rightWidth))
		}
	}

	for _, button := range model.manageButtons(layout) {
		canvas.put(button.hit.x, button.hit.y, button.rendered)
	}
}
