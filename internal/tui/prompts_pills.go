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
func (model Model) promptsPills() []promptPill {
	x, y, width, height := model.promptsPanelBounds()
	if width < 2 || height < 2 {
		return nil
	}
	saveFg := cDim
	if model.promptsDirty {
		saveFg = cEmerald
	}
	definitions := []struct {
		label      string
		action     string
		foreground color.Color
	}{
		{"[Ctrl+S] Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
	}
	rendered := make([]string, len(definitions))
	total := 0
	for i, definition := range definitions {
		rendered[i] = renderPill(cPillBg, definition.foreground, false, definition.label)
		total += lipgloss.Width(rendered[i])
		if i > 0 {
			total++
		}
	}
	by := y + height - 1
	cursor := x + width - 1 - total
	if cursor < x+1 {
		cursor = x + 1
	}
	var pills []promptPill
	for i, definition := range definitions {
		pillWidth := lipgloss.Width(rendered[i])
		if cursor+pillWidth > x+width-1 {
			continue
		}
		pills = append(pills, promptPill{
			action:   definition.action,
			rendered: rendered[i],
			hit:      buttonHit{x: cursor, y: by, width: pillWidth},
		})
		cursor += pillWidth + 1
	}
	return pills
}
