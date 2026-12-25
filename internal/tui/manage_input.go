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
func (m Model) handleManageKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.manageSearching {
		switch msg.String() {
		case "enter":
			m.manageSearching = false
			return m, nil
		case "esc":
			m.manageSearching = false
			m.manageSearch = ""
			m.resetManageSelection()
			return m, nil
		case "backspace":
			if r := []rune(m.manageSearch); len(r) > 0 {
				m.manageSearch = string(r[:len(r)-1])
				m.resetManageSelection()
			}
			return m, nil
		}
		if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && msg.Text != "" {
			var b strings.Builder
			for _, r := range msg.Text {
				if !unicode.IsControl(r) {
					b.WriteRune(r)
				}
			}
			if b.Len() > 0 {
				m.manageSearch += b.String()
				m.resetManageSelection()
			}
		}
		return m, nil
	}
	l := m.manageLayout()
	switch msg.String() {
	case "/":
		m.manageSearching = true
		return m, nil
	case "esc":
		if m.manageSearch != "" {
			m.manageSearch = ""
			m.resetManageSelection()
		}
		return m, nil
	case "left":
		m.manageCol = 0
	case "right":
		m.manageCol = 1
	case "tab":
		m.manageCol = 1 - m.manageCol
		return m, nil
	case "up":
		m.moveManageFocus(-1)
		return m, nil
	case "down":
		m.moveManageFocus(1)
		return m, nil
	case "enter", "space":
		if m.manageCol == 1 {
			return m.activateManageButton("toggle")
		}
	case "c":
		if m.manageCol == 0 {
			return m.activateManageButton("compact")
		}
	case "d":
		if m.manageCol == 0 {
			return m.activateManageButton("delete")
		}
	case "r":
		return m.activateManageButton("refresh")
	case "pgup":
		if l.ok {
			step := max(1, l.listH/2)
			if m.manageCol == 0 {
				m.manageUserScroll = clampInt(m.manageUserScroll-step, 0, max(0, len(m.filteredManageUsers())-l.listH))
			} else {
				m.manageGroupScroll = clampInt(m.manageGroupScroll-step, 0, max(0, len(m.filteredManageGroups())-l.listH))
			}
		}
	case "pgdown":
		if l.ok {
			step := max(1, l.listH/2)
			if m.manageCol == 0 {
				m.manageUserScroll = clampInt(m.manageUserScroll+step, 0, max(0, len(m.filteredManageUsers())-l.listH))
			} else {
				m.manageGroupScroll = clampInt(m.manageGroupScroll+step, 0, max(0, len(m.filteredManageGroups())-l.listH))
			}
		}
	}
	return m, nil
}

// moveManageFocus moves the active column's selection and keeps it visible.
func (m *Model) moveManageFocus(delta int) {
	l := m.manageLayout()
	listH := 0
	if l.ok {
		listH = l.listH
	}
	if m.manageCol == 0 {
		n := len(m.filteredManageUsers())
		if n == 0 {
			return
		}
		m.manageUserFocus = clampInt(m.manageUserFocus+delta, 0, n-1)
		m.manageUserScroll = ensureManageVisible(m.manageUserFocus, m.manageUserScroll, listH, n)
		return
	}
	n := len(m.filteredManageGroups())
	if n == 0 {
		return
	}
	m.manageGroupFocus = clampInt(m.manageGroupFocus+delta, 0, n-1)
	m.manageGroupScroll = ensureManageVisible(m.manageGroupFocus, m.manageGroupScroll, listH, n)
}

// ensureManageVisible adjusts scroll so focus stays inside a listH-row window.
func ensureManageVisible(focus, scroll, listH, n int) int {
	if listH <= 0 {
		return scroll
	}
	if focus < scroll {
		scroll = focus
	}
	if focus >= scroll+listH {
		scroll = focus - listH + 1
	}
	return clampInt(scroll, 0, max(0, n-listH))
}

// handleManageMouse handles left clicks on rows and capsule buttons inside
// the two cards. leftX/leftW and rightX/rightW are the inner content columns
// (inside each card's borders, with the 1-column gap between the cards), so
// clicks on a border or in the gap are ignored.
func (m Model) handleManageMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	l := m.manageLayout()
	if !l.ok {
		return m, nil
	}
	for _, b := range m.manageButtons(l) {
		if msg.Y == b.hit.y && msg.X >= b.hit.x && msg.X < b.hit.x+b.hit.w {
			return m.activateManageButton(b.action)
		}
	}
	if msg.Y < l.listY || msg.Y >= l.listY+l.listH {
		return m, nil
	}
	row := msg.Y - l.listY
	if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		idx := m.manageUserScroll + row
		if idx >= 0 && idx < len(m.filteredManageUsers()) {
			m.manageUserFocus = idx
			m.manageCol = 0
		} else {
			m.manageCol = 0
		}
	} else if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		idx := m.manageGroupScroll + row
		if idx >= 0 && idx < len(m.filteredManageGroups()) {
			m.manageGroupFocus = idx
			m.manageCol = 1
		} else {
			m.manageCol = 1
		}
	}
	return m, nil
}

// handleManageWheel scrolls the hovered card with the mouse wheel. The
// inner columns are inside each card's borders and separated by the
// 1-column gap, so wheel events over a border or the gap do nothing.
func (m Model) handleManageWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	l := m.manageLayout()
	if !l.ok {
		return m, nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -3
	case tea.MouseWheelDown:
		delta = 3
	default:
		return m, nil
	}
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW && msg.Y >= l.y && msg.Y < l.y+l.h {
		m.manageGroupScroll = clampInt(m.manageGroupScroll+delta, 0, max(0, len(m.filteredManageGroups())-l.listH))
	} else if msg.X >= l.leftX && msg.X < l.leftX+l.leftW && msg.Y >= l.y && msg.Y < l.y+l.h {
		m.manageUserScroll = clampInt(m.manageUserScroll+delta, 0, max(0, len(m.filteredManageUsers())-l.listH))
	}
	return m, nil
}

// manageButton is one rendered Manage capsule button and its screen hit box.
type manageButton struct {
	action   string
	rendered string
	hit      buttonHit
}

// manageButtons returns the capsule buttons at the bottom of both columns,
// using the same geometry as rendering and click hit-testing.
func (m Model) manageButtons(l manageGeometry) []manageButton {
	if !l.ok {
		return nil
	}
	_, hasUser := m.selectedManageUser()
	group, hasGroup := m.selectedManageGroup()

	leftDefs := []struct {
		action  string
		label   string
		fg      color.Color
		enabled bool
	}{
		{"compact", "[c] Compact", cIndigo, hasUser},
		{"delete", "[d] Delete", cRose, hasUser},
		{"refresh", "[r] Refresh", cEmerald, true},
	}
	var buttons []manageButton
	cursor := l.leftX
	for _, d := range leftDefs {
		bg, fg, bold := color.Color(cPillBg), d.fg, false
		if !d.enabled {
			fg = cDim
		}
		rendered := renderPill(bg, fg, bold, d.label)
		pw := lipgloss.Width(rendered)
		if pw > l.leftW || cursor+pw > l.leftX+l.leftW {
			break
		}
		buttons = append(buttons, manageButton{
			action:   d.action,
			rendered: rendered,
			hit:      buttonHit{x: cursor, y: l.btnY, w: pw},
		})
		cursor += pw + 1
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
	pw := lipgloss.Width(rendered)
	if pw <= l.rightW {
		x := l.rightX + l.rightW - pw
		buttons = append(buttons, manageButton{
			action:   "toggle",
			rendered: rendered,
			hit:      buttonHit{x: x, y: l.btnY, w: pw},
		})
	}
	return buttons
}
