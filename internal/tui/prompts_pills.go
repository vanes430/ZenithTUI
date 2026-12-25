package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// promptPill is one action pill on the Prompts panel's bottom border.
type promptPill struct {
	action   string
	rendered string
	hit      buttonHit
}

// promptsPills renders the Save and Reload pills right-aligned on the Prompts
// panel's bottom border and returns their exact screen hit boxes.
func (m Model) promptsPills() []promptPill {
	x, y, w, h := m.promptsPanelBounds()
	if w < 2 || h < 2 {
		return nil
	}
	saveFg := cDim
	if m.promptsDirty {
		saveFg = cEmerald
	}
	defs := []struct {
		label  string
		action string
		fg     color.Color
	}{
		{"[Ctrl+S] Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
	}
	rendered := make([]string, len(defs))
	total := 0
	for i, d := range defs {
		rendered[i] = renderPill(cPillBg, d.fg, false, d.label)
		total += lipgloss.Width(rendered[i])
		if i > 0 {
			total++
		}
	}
	by := y + h - 1
	cursor := x + w - 1 - total
	if cursor < x+1 {
		cursor = x + 1
	}
	var pills []promptPill
	for i, d := range defs {
		pw := lipgloss.Width(rendered[i])
		if cursor+pw > x+w-1 {
			continue
		}
		pills = append(pills, promptPill{
			action:   d.action,
			rendered: rendered[i],
			hit:      buttonHit{x: cursor, y: by, w: pw},
		})
		cursor += pw + 1
	}
	return pills
}
