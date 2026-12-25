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
	ok                                      bool
	x, y, width, height                     int // outer panel
	innerX, innerY, innerWidth, innerHeight int // inner panel
	leftX, leftWidth                        int
	rightX, rightWidth                      int
	dividerX                                int
	listY, listHeight                       int
	detailY, detailHeight                   int
}

// aiRawPanelBounds returns the outer rectangle of the AI Raw panel.
func (model Model) aiRawPanelBounds() (x, y, width, height int) {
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

// aiRawLayout computes the ~30/70 master-detail inner layout, reserving the
// header row above the list and detail panes.
func (model Model) aiRawLayout() aiRawGeometry {
	var geometry aiRawGeometry
	geometry.x, geometry.y, geometry.width, geometry.height = model.aiRawPanelBounds()
	if geometry.width < 5 || geometry.height < 4 {
		return geometry
	}
	geometry.innerX, geometry.innerY, geometry.innerWidth, geometry.innerHeight = geometry.x+1, geometry.y+1, geometry.width-2, geometry.height-2
	if geometry.innerWidth < 5 || geometry.innerHeight < 2 {
		return geometry
	}
	geometry.leftWidth = (geometry.innerWidth - 1) * 30 / 100
	if geometry.leftWidth < 1 {
		geometry.leftWidth = 1
	}
	if geometry.leftWidth > geometry.innerWidth-2 {
		geometry.leftWidth = geometry.innerWidth - 2
	}
	geometry.rightWidth = geometry.innerWidth - geometry.leftWidth - 1
	if geometry.leftWidth < 1 || geometry.rightWidth < 1 {
		return geometry
	}
	geometry.leftX = geometry.innerX
	geometry.dividerX = geometry.innerX + geometry.leftWidth
	geometry.rightX = geometry.dividerX + 1
	geometry.listY = geometry.innerY + 1
	geometry.detailY = geometry.innerY + 1
	geometry.listHeight = geometry.innerHeight - 1
	if geometry.listHeight < 0 {
		geometry.listHeight = 0
	}
	geometry.detailHeight = geometry.listHeight
	geometry.ok = true
	return geometry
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
	for _, rawLine := range rawLines {
		rawLine = ansi.Strip(rawLine)
		rawLine = strings.ReplaceAll(rawLine, "\t", "  ")
		if rawLine == "" {
			out = append(out, "")
			continue
		}
		out = append(out, strings.Split(ansi.Wrap(rawLine, width, ""), "\n")...)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// renderAIRaw draws the full-screen AI Raw tab: captured REQ/RES list on the
// left (~30%) and the selected raw payload on the right (~70%), separated by
// a crisp vertical divider like the Manage tab.
func (model Model) renderAIRaw(canvas *grid, x, y, width, height int) {
	if width < 2 || height < 2 {
		return
	}
	canvas.panel(x, y, width, height, "")

	layout := model.aiRawLayout()
	sepStyle := lipgloss.NewStyle().Foreground(cBorder)
	if layout.ok {
		canvas.put(layout.dividerX, y, sepStyle.Render("┬"))
		for row := 0; row < layout.innerHeight; row++ {
			canvas.put(layout.dividerX, layout.innerY+row, sepStyle.Render("│"))
		}
		if y+height-1 < canvas.height {
			canvas.put(layout.dividerX, y+height-1, sepStyle.Render("┴"))
		}
	}

	// Status pill on the top-right border (like Manage), or the transient
	// "✓ Copied!" notice right after a copy.
	topLeftLimit := x + width - 1
	statusText := model.aiRawStatus
	statusErr := model.aiRawStatusErr
	if statusText == "" && time.Now().Before(model.aiRawCopyNoticeUntil) {
		statusText = "✓ Copied!"
		statusErr = false
	}
	if statusText != "" {
		foreground := color.Color(cEmerald)
		if statusErr {
			foreground = color.Color(cRose)
		}
		pill := renderPill(cPillBg, foreground, false, " "+sanitizeText(statusText)+" ")
		if maxWidth := width - 4; maxWidth > 0 {
			if lipgloss.Width(pill) > maxWidth {
				pill = truncateStyled(pill, maxWidth)
			}
			if startX := x + width - 1 - lipgloss.Width(pill); startX >= x+1 {
				canvas.put(startX, y, pill)
				topLeftLimit = startX - 1
			}
		}
	}
	// Live-search pill on the top border while searching or while the
	// query stays active.
	if model.aiRawSearching || model.aiRawSearch != "" {
		label := "/ " + sanitizeText(model.aiRawSearch)
		if model.aiRawSearching {
			label += "█"
		}
		searchPill := renderPill(cCyan, cBg, true, label)
		// Leave one border cell between the search bar and the status pill.
		if maxWidth := topLeftLimit - (x + 2) - 1; maxWidth > 0 {
			if lipgloss.Width(searchPill) > maxWidth {
				searchPill = truncateStyled(searchPill, maxWidth)
			}
			canvas.put(x+2, y, searchPill)
			topLeftLimit = x + 2 + lipgloss.Width(searchPill)
		}
	}
	// Subtle direction-filter indicator pill on the top border when a
	// non-"all" filter is active, right-aligned before the status pill.
	filterNorm := strings.ToLower(strings.TrimSpace(model.aiRawFilter))
	if filterNorm != "" && filterNorm != "all" {
		filterPill := renderPill(cPillBg, cMuted, false, " "+strings.ToUpper(filterNorm)+" ")
		pillWidth := lipgloss.Width(filterPill)
		if maxWidth := topLeftLimit - (x + 2); maxWidth > 0 {
			if pillWidth > maxWidth {
				filterPill = truncateStyled(filterPill, maxWidth)
				pillWidth = lipgloss.Width(filterPill)
			}
			if startX := topLeftLimit - pillWidth; startX >= x+2 {
				canvas.put(startX, y, filterPill)
			}
		}
	}

	if !layout.ok {
		return
	}

	// Headers.
	filtered := model.filteredAIRawEvents()
	leftTitle := fmt.Sprintf("Captured · %d", len(model.aiRawEvents))
	if len(filtered) != len(model.aiRawEvents) {
		leftTitle = fmt.Sprintf("Captured · %d/%d", len(filtered), len(model.aiRawEvents))
	}
	if filter := strings.ToLower(strings.TrimSpace(model.aiRawFilter)); filter != "" && filter != "all" {
		leftTitle += " [" + strings.ToUpper(filter) + "]"
	}
	canvas.put(layout.leftX, layout.innerY, sectionDivider(leftTitle, layout.leftWidth))
	event, has := model.selectedAIRawEvent()
	rightTitle := "Payload"
	if has {
		dir := sanitizeText(event.Direction)
		if dir == "" {
			dir = "REQ"
		}
		rightTitle = "Payload · " + dir
		if modelName := sanitizeText(event.Model); modelName != "" {
			rightTitle += " · " + modelName
		}
		if summary := sanitizeText(event.Summary); summary != "" {
			rightTitle += " · " + summary
		}
		if model.aiRawDetailScroll > 0 {
			rightTitle += fmt.Sprintf(" ↑%d", model.aiRawDetailScroll)
		}
	}
	canvas.put(layout.rightX, layout.innerY, sectionDivider(rightTitle, layout.rightWidth))

	// Left pane: newest entry at the top.
	count := len(filtered)
	if count == 0 {
		if layout.listHeight > 0 {
			message := "no captured AI traffic yet"
			if len(model.aiRawEvents) > 0 {
				message = "no matching AI traffic"
			}
			canvas.put(layout.leftX, layout.listY, fitStyled(dimHint.Render(message), layout.leftWidth))
		}
	} else {
		scroll := clampInt(model.aiRawScroll, 0, max(0, count-layout.listHeight))
		for row := 0; row < layout.listHeight; row++ {
			displayIdx := scroll + row
			if displayIdx >= count {
				break
			}
			storageIdx := count - 1 - displayIdx
			line := model.renderAIRawRow(filtered[storageIdx], storageIdx == model.aiRawFocus, layout.leftWidth)
			canvas.put(layout.leftX, layout.listY+row, fitStyled(line, layout.leftWidth))
		}
	}

	// Right pane: scrollable raw payload for the selected entry.
	if !has {
		if layout.detailHeight > 0 {
			canvas.put(layout.rightX, layout.detailY, fitStyled(dimHint.Render("waiting for AI traffic…"), layout.rightWidth))
		}
		return
	}
	lines := wrapAIRawPayload(event.Payload, layout.rightWidth)
	detailScroll := clampInt(model.aiRawDetailScroll, 0, max(0, len(lines)-layout.detailHeight))
	textStyle := lipgloss.NewStyle().Foreground(cText)
	for row := 0; row < layout.detailHeight; row++ {
		index := detailScroll + row
		if index >= len(lines) {
			break
		}
		canvas.put(layout.rightX, layout.detailY+row, fitStyled(textStyle.Render(lines[index]), layout.rightWidth))
	}
}
