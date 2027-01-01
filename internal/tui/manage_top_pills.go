package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// manageTopPill is a rendered pill placed on a Manage card's top border.
type manageTopPill struct {
	rendered string
	hit      buttonHit
	ok       bool
}

// manageSearchPill returns the live filter pill and its hit box, placed on
// the Users card's top border (clamped so it never crosses the gap into the
// Groups card when the two-card layout is active).
func (model Model) manageSearchPill(layout manageGeometry, x, y, width int) manageTopPill {
	if !model.manageSearching && model.manageSearch == "" {
		return manageTopPill{}
	}
	label := "/ " + sanitizeText(model.manageSearch)
	if model.manageSearching {
		label += "█"
	}
	pill := renderPill(cIndigo, cBg, model.manageSearching, label)
	cardLeft, cardRight := x, x+width-1
	if layout.ok {
		cardLeft, cardRight = layout.leftCardX, layout.leftCardX+layout.leftCardWidth-1
	}
	maxWidth := cardRight - (cardLeft + 2) - 1
	if maxWidth <= 0 {
		return manageTopPill{}
	}
	if lipgloss.Width(pill) > maxWidth {
		pill = truncateStyled(pill, maxWidth)
	}
	return manageTopPill{
		rendered: pill,
		hit:      buttonHit{x: cardLeft + 2, y: y, width: lipgloss.Width(pill)},
		ok:       true,
	}
}

// manageStatusPill returns the status pill and its hit box, right-aligned on
// the Groups card's top border (or the shared panel border when too narrow
// for two cards).
func (model Model) manageStatusPill(layout manageGeometry, x, y, width int) manageTopPill {
	if model.manageStatus == "" {
		return manageTopPill{}
	}
	foreground := color.Color(cEmerald)
	if model.manageStatusErr {
		foreground = cRose
	}
	pill := renderPill(cPillBg, foreground, false, " "+sanitizeText(model.manageStatus)+" ")
	cardLeft, cardRight := x, x+width-1
	if layout.ok {
		cardLeft, cardRight = layout.rightCardX, layout.rightCardX+layout.rightCardWidth-1
	}
	maxWidth := cardRight - cardLeft - 2
	if maxWidth <= 0 {
		return manageTopPill{}
	}
	pillWidth := lipgloss.Width(pill)
	if pillWidth > maxWidth {
		pill = truncateStyled(pill, maxWidth)
		pillWidth = lipgloss.Width(pill)
	}
	startX := cardRight - pillWidth + 1
	if startX < cardLeft+1 {
		return manageTopPill{}
	}
	return manageTopPill{
		rendered: pill,
		hit:      buttonHit{x: startX, y: y, width: pillWidth},
		ok:       true,
	}
}

// manageSortLabel returns "[s] <mode><arrow>" content for one column's sort
// pill. Column 0 is Users, column 1 is Groups.
func (model Model) manageSortLabel(column int) string {
	if column == 0 {
		return manageUserSortLabel(model.manageUserSort) + manageSortArrow(model.manageUserSortDesc)
	}
	return manageGroupSortLabel(model.manageGroupSort) + manageSortArrow(model.manageGroupSortDesc)
}

// manageSortPill returns the clickable sort pill for a column, placed on that
// card's top border: right-aligned on the Users card, left-aligned on the
// Groups card. It is omitted when the card is too narrow or it would collide
// with the search or status pill.
func (model Model) manageSortPill(layout manageGeometry, x, y, width, column int) manageTopPill {
	if !layout.ok {
		return manageTopPill{}
	}
	foreground := color.Color(cMuted)
	if model.manageCol == column {
		foreground = cIndigo
	}
	pill := renderPill(cPillBg, foreground, false, "[s] "+model.manageSortLabel(column))
	pillWidth := lipgloss.Width(pill)
	if column == 0 {
		cardLeft := layout.leftCardX
		cardRight := layout.leftCardX + layout.leftCardWidth - 1
		minStart := cardLeft + 2
		if searchPill := model.manageSearchPill(layout, x, y, width); searchPill.ok {
			minStart = searchPill.hit.x + searchPill.hit.width + 1
		}
		startX := cardRight - pillWidth // keep the right corner visible
		if startX < minStart || startX+pillWidth > cardRight {
			return manageTopPill{}
		}
		return manageTopPill{
			rendered: pill,
			hit:      buttonHit{x: startX, y: y, width: pillWidth},
			ok:       true,
		}
	}
	cardLeft := layout.rightCardX
	cardRight := layout.rightCardX + layout.rightCardWidth - 1
	maxEnd := cardRight // exclusive, keep the right corner visible
	if statusPill := model.manageStatusPill(layout, x, y, width); statusPill.ok {
		maxEnd = statusPill.hit.x - 1
	}
	startX := cardLeft + 2
	if startX+pillWidth > maxEnd {
		return manageTopPill{}
	}
	return manageTopPill{
		rendered: pill,
		hit:      buttonHit{x: startX, y: y, width: pillWidth},
		ok:       true,
	}
}
