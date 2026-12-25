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
func (model Model) handleAIRawKey(message tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// isCopyKey must be checked before the plain "c" clear below: String()
	// hides the Alt modifier on Alt+C presses (see isCopyKey in model.go).
	if isCopyKey(message) {
		return model.copySelectedAIRawPayload()
	}
	// While searching, printable chars edit the query; Enter keeps the
	// filter active, Esc clears it (see below when not searching).
	if model.aiRawSearching {
		switch message.String() {
		case "enter":
			model.aiRawSearching = false
			return model, nil
		case "esc":
			model.aiRawSearch = ""
			model.aiRawSearching = false
			model.resetAIRawSelection()
			return model, nil
		case "backspace":
			if runes := []rune(model.aiRawSearch); len(runes) > 0 {
				model.aiRawSearch = string(runes[:len(runes)-1])
				model.resetAIRawSelection()
			}
			return model, nil
		}
		if message.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			text := message.Text
			if text == "" {
				// Fall back to String() for messages carrying only Code.
				if message.String() == "space" {
					text = " "
				} else if runes := []rune(message.String()); len(runes) == 1 {
					text = message.String()
				}
			}
			var builder strings.Builder
			for _, char := range text {
				if !unicode.IsControl(char) {
					builder.WriteRune(char)
				}
			}
			if builder.Len() > 0 {
				model.aiRawSearch += builder.String()
				model.resetAIRawSelection()
			}
		}
		return model, nil
	}
	layout := model.aiRawLayout()
	switch message.String() {
	case "f":
		switch strings.ToLower(strings.TrimSpace(model.aiRawFilter)) {
		case "all", "":
			model.aiRawFilter = "req"
		case "req":
			model.aiRawFilter = "res"
		default:
			model.aiRawFilter = "all"
		}
		model.resetAIRawSelection()
	case "/":
		model.aiRawSearching = true
		return model, nil
	case "e":
		return model, model.startAIRawExport()
	case "esc":
		if model.aiRawSearch != "" {
			model.aiRawSearch = ""
			model.resetAIRawSelection()
		}
	case "up":
		// Newest at top: Up selects the newer entry (storage +1).
		model.moveAIRawFocus(1)
	case "down":
		// Down selects the older entry (storage -1).
		model.moveAIRawFocus(-1)
	case "k":
		model.scrollAIRawDetail(-1)
	case "j":
		model.scrollAIRawDetail(1)
	case "pgup":
		step := 1
		if layout.ok && layout.detailHeight > 0 {
			step = layout.detailHeight
		}
		model.scrollAIRawDetail(-step)
	case "pgdown":
		step := 1
		if layout.ok && layout.detailHeight > 0 {
			step = layout.detailHeight
		}
		model.scrollAIRawDetail(step)
	case "c":
		count := len(model.aiRawEvents)
		model.aiRawEvents = nil
		model.aiRawFocus = 0
		model.aiRawScroll = 0
		model.aiRawDetailScroll = 0
		model.aiRawCopyNoticeUntil = time.Time{}
		if count > 0 {
			model.setAIRawStatus(fmt.Sprintf("✓ Cleared %d captured event(s)", count), false)
		} else {
			model.setAIRawStatus("✓ Nothing to clear", false)
		}
		return model, nil
	}
	return model, nil
}

// handleAIRawMouse handles left clicks on the captured-events list.
func (model Model) handleAIRawMouse(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseLeft {
		return model, nil
	}
	layout := model.aiRawLayout()
	if !layout.ok {
		return model, nil
	}
	if message.Y < layout.listY || message.Y >= layout.listY+layout.listHeight {
		return model, nil
	}
	if message.X < layout.leftX || message.X >= layout.leftX+layout.leftWidth {
		return model, nil
	}
	filtered := model.filteredAIRawEvents()
	count := len(filtered)
	if count == 0 {
		return model, nil
	}
	scroll := clampInt(model.aiRawScroll, 0, max(0, count-layout.listHeight))
	displayIdx := scroll + (message.Y - layout.listY)
	if displayIdx < 0 || displayIdx >= count {
		return model, nil
	}
	storageIdx := count - 1 - displayIdx
	if storageIdx != model.aiRawFocus {
		model.aiRawDetailScroll = 0
	}
	model.aiRawFocus = storageIdx
	return model, nil
}

// handleAIRawRightClick copies the selected payload when right-clicking
// anywhere inside the AI Raw panel (mirrors the Logs right-click copy).
func (model Model) handleAIRawRightClick(message tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if message.Button != tea.MouseRight {
		return model, nil
	}
	x, y, width, height := model.aiRawPanelBounds()
	if message.X < x || message.X >= x+width || message.Y < y || message.Y >= y+height {
		return model, nil
	}
	return model.copySelectedAIRawPayload()
}

// handleAIRawWheel scrolls the hovered pane: the left list or the detail.
func (model Model) handleAIRawWheel(message tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	layout := model.aiRawLayout()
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
	if message.X >= layout.rightX && message.X < layout.rightX+layout.rightWidth {
		model.scrollAIRawDetail(delta)
	} else if message.X >= layout.leftX && message.X < layout.leftX+layout.leftWidth {
		model.aiRawScroll = clampInt(model.aiRawScroll+delta, 0, max(0, len(model.filteredAIRawEvents())-layout.listHeight))
	}
	return model, nil
}
