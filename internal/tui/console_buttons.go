package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// buttonTexts are the unstyled pill labels shown in the 3x2 Actions grid
// while connected, in row-major order: Restart | Quit, Reconnect | Disconnect,
// Start Server | Stop Server.
var buttonTexts = []string{"↻ Restart", "⏻ Quit", "⚡ Reconnect", "⏻ Disconnect", "▶ Start Server", "⏹ Stop Server"}

// connectButtonTexts are used while disconnected so the third action reads
// Connect instead of Reconnect.
var connectButtonTexts = []string{"↻ Restart", "⏻ Quit", "⚡ Connect", "⏻ Disconnect", "▶ Start Server", "⏹ Stop Server"}

// compactButtonTexts are used when the Actions panel is too narrow for the
// full labels, keeping the 3x2 grid intact.
var compactButtonTexts = []string{"↻ Rst", "⏻ Quit", "⚡ Rec", "⏻ Disc", "▶ Start", "⏹ Stop"}

// connectCompactButtonTexts are the compact labels shown while disconnected.
var connectCompactButtonTexts = []string{"↻ Rst", "⏻ Quit", "⚡ Con", "⏻ Disc", "▶ Start", "⏹ Stop"}

// pillColor describes the colors and weight of a capsule pill.
type pillColor struct {
	background, foreground color.Color
	bold                   bool
}

// buttonColors returns the capsule palette entries for each action.
// All buttons use the calm muted dark pill surface with semantic colored
// text: Restart amber, Quit rose, Reconnect indigo, Disconnect rose when
// connected or dim when disconnected, Start Server emerald when stopped,
// and Stop Server rose while the server is running.
func buttonColors(connected, serverRunning bool) []pillColor {
	disconnect := pillColor{background: cPillBg, foreground: cDim, bold: false}
	if connected {
		disconnect = pillColor{background: cPillBg, foreground: cRose, bold: false}
	}
	startServer := pillColor{background: cPillBg, foreground: cDim, bold: false}
	if !serverRunning {
		startServer = pillColor{background: cPillBg, foreground: cEmerald, bold: false}
	}
	stopServer := pillColor{background: cPillBg, foreground: cDim, bold: false}
	if serverRunning {
		stopServer = pillColor{background: cPillBg, foreground: cRose, bold: false}
	}
	return []pillColor{
		{background: cPillBg, foreground: cAmber, bold: false},
		{background: cPillBg, foreground: cRose, bold: false},
		{background: cPillBg, foreground: cIndigo, bold: false},
		disconnect,
		startServer,
		stopServer,
	}
}

// buttonHits recomputes the rendered positions of the action buttons so
// mouse clicks can hit-test the exact same cells renderButtons draws.
// Widths are measured with lipgloss.Width so ANSI escape sequences never
// skew the hit boxes.
func (model Model) buttonHits() []buttonHit {
	_, _, leftWidth, rightWidth, bottomHeight, mainHeight := model.layoutDims()
	if rightWidth == 0 || bottomHeight == 0 {
		return nil
	}
	// Panel border + three button rows.
	innerWidth := rightWidth - 2
	if innerWidth <= 2 {
		return nil
	}
	y := tabHeight + mainHeight + 1 // tab bar + mainH + first inner row of Actions panel
	return layoutButtons(leftWidth+1, y, innerWidth, model.status == StatusConnected, model.serverRunning).hits
}

// buttonLayout is the rendered 3x2 action grid and the hit box of each label.
type buttonLayout struct {
	lines []string
	hits  []buttonHit
}

// layoutButtons renders the 3x2 action button grid for an inner width iw at
// (x,y): Restart | Quit, Reconnect (or Connect) | Disconnect, and
// Start Server | Stop Server. Both columns share the same width,
// colW = (contentW - gap) / 2, where contentW is iw minus a 1-cell margin on
// each side and gap is 2 for even contentW and 1 for odd contentW so the grid
// fills contentW exactly. The inner margin keeps the pills strictly inside
// the panel's vertical borders. It prefers the full labels, falls back to
// compact labels, and finally truncates labels when even those do not fit.
// All widths are measured with lipgloss.Width so hit boxes match the rendered
// cells exactly.
func layoutButtons(x, y, innerWidth int, connected, serverRunning bool) buttonLayout {
	// Leave a 1-cell inner margin on both sides so the grid occupies
	// [x+1, x+iw-2] — strictly inside the panel's vertical borders.
	const margin = 1
	contentX := x + margin
	contentWidth := innerWidth - 2*margin
	if contentWidth <= 2 {
		return buttonLayout{}
	}
	colors := buttonColors(connected, serverRunning)
	fullLabels := buttonTexts
	compactLabels := compactButtonTexts
	if !connected {
		fullLabels = connectButtonTexts
		compactLabels = connectCompactButtonTexts
	}
	gap := 2
	if contentWidth%2 != 0 {
		gap = 1
	}
	colWidth := (contentWidth - gap) / 2
	if colWidth <= 2 {
		return buttonLayout{}
	}
	labels := fullLabels
	if !labelsFit(labels, colWidth) {
		if labelsFit(compactLabels, colWidth) {
			labels = compactLabels
		} else {
			// Narrow fallback: truncate the full labels to the capsule body
			// width (colW minus the two cap cells).
			truncWidth := colWidth - 2
			labels = make([]string, len(fullLabels))
			for i, label := range fullLabels {
				labels[i] = ansi.Truncate(label, truncWidth, "")
			}
		}
	}
	const columns = 2
	rows := (len(labels) + columns - 1) / columns
	var lines []string
	var hits []buttonHit
	for row := range rows {
		var sb strings.Builder
		colX := contentX
		for col := range columns {
			if col > 0 {
				sb.WriteString(strings.Repeat(" ", gap))
				colX += gap
			}
			i := row*columns + col
			if i >= len(labels) {
				break
			}
			color := colors[i]
			rendered := renderPillWidth(color.background, color.foreground, color.bold, labels[i], colWidth)
			// Never allow a rendered pill to exceed its column width.
			if lipgloss.Width(rendered) > colWidth {
				rendered = truncateStyled(rendered, colWidth)
			}
			pillWidth := lipgloss.Width(rendered)
			sb.WriteString(rendered)
			hits = append(hits, buttonHit{x: colX, y: y + row, width: pillWidth})
			colX += colWidth
		}
		lines = append(lines, sb.String())
	}
	return buttonLayout{lines: lines, hits: hits}
}

// labelsFit reports whether every label fits inside the capsule body width
// (colW minus the two cap cells).
func labelsFit(labels []string, colWidth int) bool {
	bodyWidth := colWidth - 2
	if bodyWidth < 1 {
		return false
	}
	for _, label := range labels {
		if lipgloss.Width(label) > bodyWidth {
			return false
		}
	}
	return true
}

// activateButton runs an action button (1=restart, 2=quit, 3=reconnect,
// 4=disconnect, 5=start server, 6=stop server). Disconnect is a no-op unless
// WhatsApp is connected.
func (model Model) activateButton(i int) (tea.Model, tea.Cmd) {
	switch i {
	case 1:
		if !model.guardBusyAction("restart") {
			return model, nil
		}
		return model.exitWith(ExitRestart)
	case 2:
		if !model.guardBusyAction("quit") {
			return model, nil
		}
		return model.exitWith(ExitQuit)
	case 3:
		if !model.guardBusyAction("reconnect") {
			return model, nil
		}
		model.doReconnect()
		return model, nil
	case 4:
		if model.status == StatusConnected {
			if !model.guardBusyAction("disconnect") {
				return model, nil
			}
			model.doDisconnect()
		}
		return model, nil
	case 5:
		return model.startServerAction()
	case 6:
		return model.stopServerAction()
	}
	return model, nil
}

// renderButtons draws the bottom-right 3x2 Actions button grid.
func (model Model) renderButtons(canvas *grid, x, y, width, height int) {
	if height <= 0 {
		return
	}
	innerX, innerY, innerWidth, innerHeight := canvas.panelPill(x, y, width, height, "Actions", cPillBg, cMuted, false)
	if innerWidth <= 2 || innerHeight <= 0 {
		return
	}

	// Render the 3x2 pill grid with the same layout buttonHits() uses for
	// hit-testing. Buttons occupy [x+2, x+w-3] (1-cell inner padding), so
	// the Actions box borders at x and x+w-1 are never overwritten.
	layout := layoutButtons(innerX, innerY, innerWidth, model.status == StatusConnected, model.serverRunning)
	startX := innerX + 1
	maxWidth := innerWidth - 2
	for i, line := range layout.lines {
		if i >= innerHeight {
			break
		}
		if line != "" {
			canvas.put(startX, innerY+i, truncateStyled(line, maxWidth))
		}
	}
}
