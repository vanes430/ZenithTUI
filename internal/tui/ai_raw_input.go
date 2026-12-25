package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// handleAIRawKey handles key presses while the AI Raw tab is active: ↑/↓
// (and k/j detail scroll) navigate, PgUp/PgDn scroll the payload, Alt+C /
// Ctrl+Y copies the selected payload, e exports the selected payload
// snapshot, c clears the capture ring, f cycles the direction filter
// (all -> req -> res -> all), and / enters live search input mode.
func (m Model) handleAIRawKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// isCopyKey must be checked before the plain "c" clear below: String()
	// hides the Alt modifier on Alt+C presses (see isCopyKey in model.go).
	if isCopyKey(msg) {
		return m.copySelectedAIRawPayload()
	}
	// While searching, printable chars edit the query; Enter keeps the
	// filter active, Esc clears it (see below when not searching).
	if m.aiRawSearching {
		switch msg.String() {
		case "enter":
			m.aiRawSearching = false
			return m, nil
		case "esc":
			m.aiRawSearch = ""
			m.aiRawSearching = false
			m.resetAIRawSelection()
			return m, nil
		case "backspace":
			if r := []rune(m.aiRawSearch); len(r) > 0 {
				m.aiRawSearch = string(r[:len(r)-1])
				m.resetAIRawSelection()
			}
			return m, nil
		}
		if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			text := msg.Text
			if text == "" {
				// Fall back to String() for messages carrying only Code.
				if msg.String() == "space" {
					text = " "
				} else if rs := []rune(msg.String()); len(rs) == 1 {
					text = msg.String()
				}
			}
			var b strings.Builder
			for _, r := range text {
				if !unicode.IsControl(r) {
					b.WriteRune(r)
				}
			}
			if b.Len() > 0 {
				m.aiRawSearch += b.String()
				m.resetAIRawSelection()
			}
		}
		return m, nil
	}
	l := m.aiRawLayout()
	switch msg.String() {
	case "f":
		switch strings.ToLower(strings.TrimSpace(m.aiRawFilter)) {
		case "all", "":
			m.aiRawFilter = "req"
		case "req":
			m.aiRawFilter = "res"
		default:
			m.aiRawFilter = "all"
		}
		m.resetAIRawSelection()
	case "/":
		m.aiRawSearching = true
		return m, nil
	case "e":
		return m, m.startAIRawExport()
	case "esc":
		if m.aiRawSearch != "" {
			m.aiRawSearch = ""
			m.resetAIRawSelection()
		}
	case "up":
		// Newest at top: Up selects the newer entry (storage +1).
		m.moveAIRawFocus(1)
	case "down":
		// Down selects the older entry (storage -1).
		m.moveAIRawFocus(-1)
	case "k":
		m.scrollAIRawDetail(-1)
	case "j":
		m.scrollAIRawDetail(1)
	case "pgup":
		step := 1
		if l.ok && l.detailH > 0 {
			step = l.detailH
		}
		m.scrollAIRawDetail(-step)
	case "pgdown":
		step := 1
		if l.ok && l.detailH > 0 {
			step = l.detailH
		}
		m.scrollAIRawDetail(step)
	case "c":
		n := len(m.aiRawEvents)
		m.aiRawEvents = nil
		m.aiRawFocus = 0
		m.aiRawScroll = 0
		m.aiRawDetailScroll = 0
		m.aiRawCopyNoticeUntil = time.Time{}
		if n > 0 {
			m.setAIRawStatus(fmt.Sprintf("✓ Cleared %d captured event(s)", n), false)
		} else {
			m.setAIRawStatus("✓ Nothing to clear", false)
		}
		return m, nil
	}
	return m, nil
}

// handleAIRawMouse handles left clicks on the captured-events list.
func (m Model) handleAIRawMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	l := m.aiRawLayout()
	if !l.ok {
		return m, nil
	}
	if msg.Y < l.listY || msg.Y >= l.listY+l.listH {
		return m, nil
	}
	if msg.X < l.leftX || msg.X >= l.leftX+l.leftW {
		return m, nil
	}
	filtered := m.filteredAIRawEvents()
	n := len(filtered)
	if n == 0 {
		return m, nil
	}
	scroll := clampInt(m.aiRawScroll, 0, max(0, n-l.listH))
	displayIdx := scroll + (msg.Y - l.listY)
	if displayIdx < 0 || displayIdx >= n {
		return m, nil
	}
	storageIdx := n - 1 - displayIdx
	if storageIdx != m.aiRawFocus {
		m.aiRawDetailScroll = 0
	}
	m.aiRawFocus = storageIdx
	return m, nil
}

// handleAIRawRightClick copies the selected payload when right-clicking
// anywhere inside the AI Raw panel (mirrors the Logs right-click copy).
func (m Model) handleAIRawRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseRight {
		return m, nil
	}
	x, y, w, h := m.aiRawPanelBounds()
	if msg.X < x || msg.X >= x+w || msg.Y < y || msg.Y >= y+h {
		return m, nil
	}
	return m.copySelectedAIRawPayload()
}

// handleAIRawWheel scrolls the hovered pane: the left list or the detail.
func (m Model) handleAIRawWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	l := m.aiRawLayout()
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
	if msg.X >= l.rightX && msg.X < l.rightX+l.rightW {
		m.scrollAIRawDetail(delta)
	} else if msg.X >= l.leftX && msg.X < l.leftX+l.leftW {
		m.aiRawScroll = clampInt(m.aiRawScroll+delta, 0, max(0, len(m.filteredAIRawEvents())-l.listH))
	}
	return m, nil
}
