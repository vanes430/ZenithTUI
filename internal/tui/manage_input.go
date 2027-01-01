package tui

import (
	"image/color"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// handleManageKey handles key presses while the Manage tab is active:
// navigation between columns, row selection, and the footer shortcuts
// (c compact, d delete, r refresh, Enter/Space lock/unlock).
func (model Model) handleManageKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if model.manageSearching {
		switch message.String() {
		case "enter":
			model.manageSearching = false
			return model, nil
		case "esc":
			model.manageSearching = false
			model.manageSearch = ""
			model.resetManageSelection()
			return model, nil
		case "backspace":
			if runes := []rune(model.manageSearch); len(runes) > 0 {
				model.manageSearch = string(runes[:len(runes)-1])
				model.resetManageSelection()
			}
			return model, nil
		}
		if message.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && message.Text != "" {
			var builder strings.Builder
			for _, char := range message.Text {
				if !unicode.IsControl(char) {
					builder.WriteRune(char)
				}
			}
			if builder.Len() > 0 {
				model.manageSearch += builder.String()
				model.resetManageSelection()
			}
		}
		return model, nil
	}
	layout := model.manageLayout()
	switch message.String() {
	case "/":
		model.manageSearching = true
		return model, nil
	case "esc":
		if model.manageSearch != "" {
			model.manageSearch = ""
			model.resetManageSelection()
		}
		return model, nil
	case "left":
		model.manageCol = 0
	case "right":
		model.manageCol = 1
	case "tab":
		model.manageCol = 1 - model.manageCol
		return model, nil
	case "up":
		model.moveManageFocus(-1)
		return model, nil
	case "down":
		model.moveManageFocus(1)
		return model, nil
	case "enter", "space":
		if model.manageCol == 1 {
			return model.activateManageButton("toggle")
		}
	case "c":
		if model.manageCol == 0 {
			return model.activateManageButton("compact")
		}
	case "d":
		if model.manageCol == 0 {
			return model.activateManageButton("delete")
		}
	case "s":
		model.cycleManageSort(model.manageCol)
	case "o":
		model.toggleManageSortOrder(model.manageCol)
	case "n":
		if model.manageCol == 1 {
			return model.openManageNotes()
		}
	case "r":
		return model.activateManageButton("refresh")
	case "pgup":
		if layout.ok {
			step := max(1, layout.listHeight/2)
			if model.manageCol == 0 {
				model.manageUserScroll = clampInt(model.manageUserScroll-step, 0, max(0, len(model.filteredManageUsers())-layout.listHeight))
			} else {
				model.manageGroupScroll = clampInt(model.manageGroupScroll-step, 0, max(0, len(model.filteredManageGroups())-layout.listHeight))
			}
		}
	case "pgdown":
		if layout.ok {
			step := max(1, layout.listHeight/2)
			if model.manageCol == 0 {
				model.manageUserScroll = clampInt(model.manageUserScroll+step, 0, max(0, len(model.filteredManageUsers())-layout.listHeight))
			} else {
				model.manageGroupScroll = clampInt(model.manageGroupScroll+step, 0, max(0, len(model.filteredManageGroups())-layout.listHeight))
			}
		}
	}
	return model, nil
}

// moveManageFocus moves the active column's selection and keeps it visible.
func (model *Model) moveManageFocus(delta int) {
	layout := model.manageLayout()
	listHeight := 0
	if layout.ok {
		listHeight = layout.listHeight
	}
	if model.manageCol == 0 {
		count := len(model.filteredManageUsers())
		if count == 0 {
			return
		}
		model.manageUserFocus = clampInt(model.manageUserFocus+delta, 0, count-1)
		model.manageUserScroll = ensureManageVisible(model.manageUserFocus, model.manageUserScroll, listHeight, count)
		return
	}
	count := len(model.filteredManageGroups())
	if count == 0 {
		return
	}
	model.manageGroupFocus = clampInt(model.manageGroupFocus+delta, 0, count-1)
	model.manageGroupScroll = ensureManageVisible(model.manageGroupFocus, model.manageGroupScroll, listHeight, count)
}

// ensureManageVisible adjusts scroll so focus stays inside a listH-row window.
func ensureManageVisible(focus, scroll, listHeight, count int) int {
	if listHeight <= 0 {
		return scroll
	}
	if focus < scroll {
		scroll = focus
	}
	if focus >= scroll+listHeight {
		scroll = focus - listHeight + 1
	}
	return clampInt(scroll, 0, max(0, count-listHeight))
}

// handleManageMouse handles left clicks on rows and capsule buttons inside
// the two cards. leftX/leftW and rightX/rightW are the inner content columns
// (inside each card's borders, with the 1-column gap between the cards), so
// clicks on a border or in the gap are ignored.
func (model Model) handleManageMouse(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseLeft {
		return model, nil
	}
	layout := model.manageLayout()
	if !layout.ok {
		return model, nil
	}
	for _, button := range model.manageButtons(layout) {
		if message.Y == button.hit.y && message.X >= button.hit.x && message.X < button.hit.x+button.hit.width {
			return model.activateManageButton(button.action)
		}
	}
	for _, column := range []int{0, 1} {
		pill := model.manageSortPill(layout, layout.x, layout.y, layout.width, column)
		if pill.ok && message.Y == pill.hit.y && message.X >= pill.hit.x && message.X < pill.hit.x+pill.hit.width {
			model.manageCol = column
			model.cycleManageSort(column)
			return model, nil
		}
	}
	if message.Y < layout.listY || message.Y >= layout.listY+layout.listHeight {
		return model, nil
	}
	row := message.Y - layout.listY
	if message.X >= layout.leftX && message.X < layout.leftX+layout.leftWidth {
		index := model.manageUserScroll + row
		if index >= 0 && index < len(model.filteredManageUsers()) {
			model.manageUserFocus = index
			model.manageCol = 0
		} else {
			model.manageCol = 0
		}
	} else if message.X >= layout.rightX && message.X < layout.rightX+layout.rightWidth {
		index := model.manageGroupScroll + row
		if index >= 0 && index < len(model.filteredManageGroups()) {
			model.manageGroupFocus = index
			model.manageCol = 1
		} else {
			model.manageCol = 1
		}
	}
	return model, nil
}

// handleManageWheel scrolls the hovered card with the mouse wheel. The
// inner columns are inside each card's borders and separated by the
// 1-column gap, so wheel events over a border or the gap do nothing.
func (model Model) handleManageWheel(message tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	layout := model.manageLayout()
	if !layout.ok {
		return model, nil
	}
	delta := 0
	switch message.Button {
	case tea.MouseWheelUp:
		delta = -3
	case tea.MouseWheelDown:
		delta = 3
	default:
		return model, nil
	}
	if message.X >= layout.rightX && message.X < layout.rightX+layout.rightWidth && message.Y >= layout.y && message.Y < layout.y+layout.height {
		model.manageGroupScroll = clampInt(model.manageGroupScroll+delta, 0, max(0, len(model.filteredManageGroups())-layout.listHeight))
	} else if message.X >= layout.leftX && message.X < layout.leftX+layout.leftWidth && message.Y >= layout.y && message.Y < layout.y+layout.height {
		model.manageUserScroll = clampInt(model.manageUserScroll+delta, 0, max(0, len(model.filteredManageUsers())-layout.listHeight))
	}
	return model, nil
}

// manageButton is one rendered Manage capsule button and its screen hit box.
type manageButton struct {
	action   string
	rendered string
	hit      buttonHit
}

// manageButtons returns the capsule buttons at the bottom of both columns,
// using the same geometry as rendering and click hit-testing.
func (model Model) manageButtons(layout manageGeometry) []manageButton {
	if !layout.ok {
		return nil
	}
	_, hasUser := model.selectedManageUser()
	group, hasGroup := model.selectedManageGroup()

	leftDefs := []struct {
		action     string
		label      string
		foreground color.Color
		enabled    bool
	}{
		{"compact", "[c] Compact", cIndigo, hasUser},
		{"delete", "[d] Delete", cRose, hasUser},
		{"refresh", "[r] Refresh", cEmerald, true},
	}
	var buttons []manageButton
	cursor := layout.leftX
	for _, definition := range leftDefs {
		background, foreground, bold := color.Color(cPillBg), definition.foreground, false
		if !definition.enabled {
			foreground = cDim
		}
		rendered := renderPill(background, foreground, bold, definition.label)
		pillWidth := lipgloss.Width(rendered)
		if pillWidth > layout.leftWidth || cursor+pillWidth > layout.leftX+layout.leftWidth {
			break
		}
		buttons = append(buttons, manageButton{
			action:   definition.action,
			rendered: rendered,
			hit:      buttonHit{x: cursor, y: layout.btnY, width: pillWidth},
		})
		cursor += pillWidth + 1
	}

	toggleLabel := "[Space] Unlock"
	toggleFg := color.Color(cEmerald)
	if hasGroup && group.Unlocked {
		toggleLabel = "[Space] Lock"
		toggleFg = cAmber
	}
	if !hasGroup {
		toggleFg = cDim
	}
	rendered := renderPill(cPillBg, toggleFg, false, toggleLabel)
	pillWidth := lipgloss.Width(rendered)
	if pillWidth <= layout.rightWidth {
		x := layout.rightX + layout.rightWidth - pillWidth
		notesFg := color.Color(cIndigo)
		if !hasGroup {
			notesFg = cDim
		}
		notesRendered := renderPill(cPillBg, notesFg, false, "[n] Notes")
		notesWidth := lipgloss.Width(notesRendered)
		if layout.rightX+notesWidth+1 <= x {
			buttons = append(buttons, manageButton{
				action:   "notes",
				rendered: notesRendered,
				hit:      buttonHit{x: layout.rightX, y: layout.btnY, width: notesWidth},
			})
		}
		buttons = append(buttons, manageButton{
			action:   "toggle",
			rendered: rendered,
			hit:      buttonHit{x: x, y: layout.btnY, width: pillWidth},
		})
	}
	return buttons
}
