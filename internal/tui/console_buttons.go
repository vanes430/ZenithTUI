package tui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// buttonTexts are the unstyled pill labels shown in the 2x2 Actions grid
// while connected, in row-major order: Restart | Quit, Reconnect | Disconnect.
var buttonTexts = []string{"↻ Restart", "⏻ Quit", "⚡ Reconnect", "⏻ Disconnect"}

// connectButtonTexts are used while disconnected so the third action reads
// Connect instead of Reconnect.
var connectButtonTexts = []string{"↻ Restart", "⏻ Quit", "⚡ Connect", "⏻ Disconnect"}

// compactButtonTexts are used when the Actions panel is too narrow for the
// full labels, keeping the 2x2 grid intact.
var compactButtonTexts = []string{"↻ Rst", "⏻ Quit", "⚡ Rec", "⏻ Disc"}

// connectCompactButtonTexts are the compact labels shown while disconnected.
var connectCompactButtonTexts = []string{"↻ Rst", "⏻ Quit", "⚡ Con", "⏻ Disc"}

// pillColor describes the colors and weight of a capsule pill.
type pillColor struct {
	bg, fg color.Color
	bold   bool
}

// buttonColors returns the capsule palette entries for each action.
// All buttons use the calm muted dark pill surface with semantic colored
// text: Restart amber, Quit rose, Reconnect indigo, and Disconnect rose
// when connected or dim when disconnected.
func buttonColors(connected bool) []pillColor {
	disconnect := pillColor{bg: cPillBg, fg: cDim, bold: false}
	if connected {
		disconnect = pillColor{bg: cPillBg, fg: cRose, bold: false}
	}
	return []pillColor{
		{bg: cPillBg, fg: cAmber, bold: false},
		{bg: cPillBg, fg: cRose, bold: false},
		{bg: cPillBg, fg: cIndigo, bold: false},
		disconnect,
	}
}

// buttonHits recomputes the rendered positions of the action buttons so
// mouse clicks can hit-test the exact same cells renderButtons draws.
// Widths are measured with lipgloss.Width so ANSI escape sequences never
// skew the hit boxes.
func (m Model) buttonHits() []buttonHit {
	_, _, leftW, rightW, bottomH, mainH := m.layoutDims()
	if rightW == 0 || bottomH == 0 {
		return nil
	}
	// Panel border + two button rows.
	iw := rightW - 2
	if iw <= 2 {
		return nil
	}
	y := tabHeight + mainH + 1 // tab bar + mainH + first inner row of Actions panel
	return layoutButtons(leftW+1, y, iw, m.status == StatusConnected).hits
}

// buttonLayout is the rendered 2x2 action grid and the hit box of each label.
type buttonLayout struct {
	lines []string
	hits  []buttonHit
}

// layoutButtons renders the 2x2 action button grid for an inner width iw at
// (x,y): Restart | Quit on the first row, Reconnect (or Connect) | Disconnect
// on the second. Both columns share the same width, colW = (contentW - gap) / 2,
// where contentW is iw minus a 1-cell margin on each side and gap is 2 for
// even contentW and 1 for odd contentW so the grid fills contentW exactly.
// The inner margin keeps the pills strictly inside the panel's vertical
// borders. It prefers the full labels, falls back to compact labels, and
// finally truncates labels when even those do not fit. All widths are
// measured with lipgloss.Width so hit boxes match the rendered cells exactly.
func layoutButtons(x, y, iw int, connected bool) buttonLayout {
	// Leave a 1-cell inner margin on both sides so the grid occupies
	// [x+1, x+iw-2] — strictly inside the panel's vertical borders.
	const margin = 1
	contentX := x + margin
	contentW := iw - 2*margin
	if contentW <= 2 {
		return buttonLayout{}
	}
	colors := buttonColors(connected)
	fullLabels := buttonTexts
	compactLabels := compactButtonTexts
	if !connected {
		fullLabels = connectButtonTexts
		compactLabels = connectCompactButtonTexts
	}
	gap := 2
	if contentW%2 != 0 {
		gap = 1
	}
	colW := (contentW - gap) / 2
	if colW <= 2 {
		return buttonLayout{}
	}
	labels := fullLabels
	if !labelsFit(labels, colW) {
		if labelsFit(compactLabels, colW) {
			labels = compactLabels
		} else {
			// Narrow fallback: truncate the full labels to the capsule body
			// width (colW minus the two cap cells).
			truncW := colW - 2
			labels = make([]string, len(fullLabels))
			for i, label := range fullLabels {
				labels[i] = ansi.Truncate(label, truncW, "")
			}
		}
	}
	var lines []string
	var hits []buttonHit
	for row := range 2 {
		var sb strings.Builder
		colX := contentX
		for col := range 2 {
			if col > 0 {
				sb.WriteString(strings.Repeat(" ", gap))
				colX += gap
			}
			i := row*2 + col
			c := colors[i]
			rendered := renderPillWidth(c.bg, c.fg, c.bold, labels[i], colW)
			// Never allow a rendered pill to exceed its column width.
			if lipgloss.Width(rendered) > colW {
				rendered = truncateStyled(rendered, colW)
			}
			pw := lipgloss.Width(rendered)
			sb.WriteString(rendered)
			hits = append(hits, buttonHit{x: colX, y: y + row, w: pw})
			colX += colW
		}
		lines = append(lines, sb.String())
	}
	return buttonLayout{lines: lines, hits: hits}
}

// labelsFit reports whether every label fits inside the capsule body width
// (colW minus the two cap cells).
func labelsFit(labels []string, colW int) bool {
	bodyW := colW - 2
	if bodyW < 1 {
		return false
	}
	for _, label := range labels {
		if lipgloss.Width(label) > bodyW {
			return false
		}
	}
	return true
}

// activateButton runs an action button (1=restart, 2=quit, 3=reconnect,
// 4=disconnect). Disconnect is a no-op unless WhatsApp is connected.
func (m Model) activateButton(i int) (tea.Model, tea.Cmd) {
	switch i {
	case 1:
		if !m.guardBusyAction("restart") {
			return m, nil
		}
		return m.exitWith(ExitRestart)
	case 2:
		if !m.guardBusyAction("quit") {
			return m, nil
		}
		return m.exitWith(ExitQuit)
	case 3:
		if !m.guardBusyAction("reconnect") {
			return m, nil
		}
		m.doReconnect()
		return m, nil
	case 4:
		if m.status == StatusConnected {
			if !m.guardBusyAction("disconnect") {
				return m, nil
			}
			m.doDisconnect()
		}
		return m, nil
	}
	return m, nil
}

// renderButtons draws the bottom-right 2x2 Actions button grid.
func (m Model) renderButtons(g *grid, x, y, w, h int) {
	if h <= 0 {
		return
	}
	ix, iy, iw, ih := g.panelPill(x, y, w, h, "Actions", cPillBg, cMuted, false)
	if iw <= 2 || ih <= 0 {
		return
	}

	// Render the 2x2 pill grid with the same layout buttonHits() uses for
	// hit-testing. Buttons occupy [x+2, x+w-3] (1-cell inner padding), so
	// the Actions box borders at x and x+w-1 are never overwritten.
	layout := layoutButtons(ix, iy, iw, m.status == StatusConnected)
	startX := ix + 1
	maxW := iw - 2
	for i, line := range layout.lines {
		if i >= ih {
			break
		}
		if line != "" {
			g.put(startX, iy+i, truncateStyled(line, maxW))
		}
	}
}
