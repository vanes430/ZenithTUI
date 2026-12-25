package tui

import (
	"image/color"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// clampInt clamps v to the inclusive range [lo, hi].
func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// --- grid -------------------------------------------------------------------

// gridCell is one terminal cell of styled content: the visible rune plus
// the lipgloss style that produced it. Wide runes occupy a base cell with
// width > 1 followed by continuation cells that are skipped when emitted.
type gridCell struct {
	style        lipgloss.Style
	glyph        rune
	link         string // active OSC 8 open sequence, if any
	width        int    // display width of the base rune (0 means normal width 1)
	continuation bool   // continuation cell of a preceding wide rune
}

// grid is a styled-cell canvas used to compose the dashboard panels.
// Cells store runes plus a lipgloss style so ANSI styling survives
// composition; put() parses SGR sequences emitted by lipgloss.
type grid struct {
	width, height int
	border        color.Color
	cells         [][]gridCell
}

// newGrid allocates an empty w-by-h grid filled with blank cells.
func newGrid(width, height int) *grid {
	cells := make([][]gridCell, height)
	for i := range cells {
		cells[i] = make([]gridCell, width)
		for j := range width {
			cells[i][j] = gridCell{glyph: ' '}
		}
	}
	return &grid{width: width, height: height, border: cBorder, cells: cells}
}

// put writes s starting at (x,y), clipped to the grid. ANSI SGR sequences
// in s update the style applied to subsequent cells; they never advance
// the column.
func (canvas *grid) put(x, y int, text string) {
	if y < 0 || y >= canvas.height {
		return
	}
	col := x
	style := lipgloss.NewStyle()
	link := ""
	for i := 0; i < len(text); {
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == '[' {
			// CSI sequence: consume until a final byte in @-~.
			j := i + 2
			for j < len(text) && !(text[j] >= 0x40 && text[j] <= 0x7e) {
				j++
			}
			if j < len(text) {
				if text[j] == 'm' {
					style = styleFromSGR(text[i+2 : j])
				}
				i = j + 1
				continue
			}
			i = j
			continue
		}
		if text[i] == 0x1b && i+1 < len(text) && text[i+1] == ']' {
			// OSC sequence: consume through BEL or ST (ESC \).
			j := i + 2
			for j < len(text) {
				if text[j] == 0x07 {
					j++
					break
				}
				if text[j] == 0x1b && j+1 < len(text) && text[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			sequence := text[i:j]
			if target, ok := hyperlinkTarget(sequence); ok {
				if target == "" {
					link = ""
				} else {
					link = sequence
				}
			}
			i = j
			continue
		}
		glyph, size := utf8.DecodeRuneInString(text[i:])
		i += size
		cellWidth := runeWidth(glyph)
		if col >= canvas.width {
			return
		}
		if col >= 0 {
			if col+cellWidth > canvas.width {
				// A wide rune would spill past the grid's right edge.
				return
			}
			// Clear any wide rune cells that overlap the target span.
			for column := col; column < col+cellWidth; column++ {
				cell := canvas.cells[y][column]
				if cell.continuation {
					base := column - 1
					for base >= 0 && canvas.cells[y][base].continuation {
						base--
					}
					if base >= 0 {
						canvas.cells[y][base] = gridCell{glyph: ' '}
					}
				} else if cell.width > 1 {
					for k := 1; k < cell.width && column+k < canvas.width; k++ {
						canvas.cells[y][column+k] = gridCell{glyph: ' '}
					}
				}
			}
			canvas.cells[y][col] = gridCell{style: style, glyph: glyph, link: link, width: cellWidth}
			for k := 1; k < cellWidth; k++ {
				canvas.cells[y][col+k] = gridCell{style: style, continuation: true, link: link}
			}
		}
		col += cellWidth
	}
}

// runeWidth returns the terminal cell width of r (at least 1).
func runeWidth(glyph rune) int {
	width := ansi.StringWidth(string(glyph))
	if width < 1 {
		return 1
	}
	return width
}

// borderLine renders one horizontal border row (corners + edges) in the
// muted slate color.
func borderLine(left, fill, right string, width int, borderColor color.Color) string {
	if width < 2 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(borderColor).Render(
		left + strings.Repeat(fill, width-2) + right)
}

// panel draws a rounded, subtly-colored bordered box at (x,y,w,h) with a
// centered muted title, then returns the inner content area
// (x+1, y+1, w-2, h-2).
func (canvas *grid) panel(x, y, width, height int, title string) (innerX, innerY, innerWidth, innerHeight int) {
	style := lipgloss.NewStyle().Foreground(cMuted)
	return canvas.panelBox(x, y, width, height, title, false, func(title string) string {
		return style.Render(title)
	})
}

// panelPill draws a bordered box with a solid-colored capsule title offset
// from the left edge, then returns the inner content area (x+1, y+1, w-2, h-2).
func (canvas *grid) panelPill(x, y, width, height int, title string, background, foreground color.Color, bold bool) (innerX, innerY, innerWidth, innerHeight int) {
	return canvas.panelBox(x, y, width, height, title, true, func(title string) string {
		return renderPill(background, foreground, bold, title)
	})
}

// panelBox draws a bordered panel and places its title either centered or
// as a left-offset pill, returning the inner content rectangle.
func (canvas *grid) panelBox(x, y, width, height int, title string, leftPill bool, renderTitle func(string) string) (innerX, innerY, innerWidth, innerHeight int) {
	if width < 2 || height < 2 {
		return 0, 0, 0, 0
	}
	// Top border with title.
	canvas.put(x, y, borderLine("╭", "─", "╮", width, canvas.border))
	if leftPill {
		offset := 2
		if maxWidth := width - 1 - offset; maxWidth > 0 {
			pill := renderTitle(title)
			if lipgloss.Width(pill) > maxWidth {
				pill = truncateStyled(pill, maxWidth)
			}
			canvas.put(x+offset, y, pill)
		}
	} else {
		paddedTitle := " " + title + " "
		if utf8.RuneCountInString(paddedTitle) > width-2 {
			runes := []rune(paddedTitle)
			paddedTitle = string(runes[:width-2])
		}
		titleX := x + (width-utf8.RuneCountInString(paddedTitle))/2
		if titleX < x+1 {
			titleX = x + 1
		}
		if titleX+utf8.RuneCountInString(paddedTitle) <= x+width-1 {
			canvas.put(titleX, y, renderTitle(paddedTitle))
		}
	}
	// Bottom border.
	if y+height-1 < canvas.height {
		canvas.put(x, y+height-1, borderLine("╰", "─", "╯", width, canvas.border))
	}
	// Vertical borders.
	for offsetY := 1; offsetY < height-1; offsetY++ {
		if y+offsetY >= canvas.height {
			break
		}
		canvas.put(x, y+offsetY, lipgloss.NewStyle().Foreground(canvas.border).Render("│"))
		canvas.put(x+width-1, y+offsetY, lipgloss.NewStyle().Foreground(canvas.border).Render("│"))
	}
	return x + 1, y + 1, width - 2, height - 2
}

// String serializes the grid to ANSI text, grouping adjacent cells with
// identical styles and OSC 8 links. Cells with no explicit background
// (lipgloss.NoColor{}) render with no background (transparent / terminal
// default) so the TUI uses the terminal's native background.
func (canvas *grid) String() string {
	var builder strings.Builder
	for y := 0; y < canvas.height; y++ {
		// Group contiguous cells with equal style/link and render each run.
		var run strings.Builder
		var cur lipgloss.Style
		curSet := false
		curLink := ""
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if curSet {
				builder.WriteString(cur.Render(run.String()))
			} else {
				builder.WriteString(run.String())
			}
			run.Reset()
		}
		closeLink := func() {
			if curLink != "" {
				builder.WriteString("\x1b]8;;\x1b\\")
				curLink = ""
			}
		}
		for x := 0; x < canvas.width; x++ {
			cell := canvas.cells[y][x]
			if cell.continuation {
				continue
			}
			style := cell.style
			styleChanged := !curSet || style.Render("x") != cur.Render("x")
			linkChanged := cell.link != curLink
			if styleChanged || linkChanged {
				flush()
				if linkChanged {
					closeLink()
					if cell.link != "" {
						builder.WriteString(cell.link)
						curLink = cell.link
					}
				}
				if styleChanged {
					cur = style
					curSet = true
				}
			}
			run.WriteRune(cell.glyph)
		}
		flush()
		closeLink()
		if y < canvas.height-1 {
			builder.WriteByte('\n')
		}
	}
	return builder.String()
}
