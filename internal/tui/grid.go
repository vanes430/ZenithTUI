package tui

import (
	"image/color"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// clampInt clamps v to the inclusive range [lo, hi].
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// --- grid -------------------------------------------------------------------

// gridCell is one terminal cell of styled content: the visible rune plus
// the lipgloss style that produced it. Wide runes occupy a base cell with
// width > 1 followed by continuation cells that are skipped when emitted.
type gridCell struct {
	style lipgloss.Style
	r     rune
	link  string // active OSC 8 open sequence, if any
	width int    // display width of the base rune (0 means normal width 1)
	cont  bool   // continuation cell of a preceding wide rune
}

// grid is a styled-cell canvas used to compose the dashboard panels.
// Cells store runes plus a lipgloss style so ANSI styling survives
// composition; put() parses SGR sequences emitted by lipgloss.
type grid struct {
	w, h   int
	border color.Color
	cells  [][]gridCell
}

// newGrid allocates an empty w-by-h grid filled with blank cells.
func newGrid(w, h int) *grid {
	cells := make([][]gridCell, h)
	for i := range cells {
		cells[i] = make([]gridCell, w)
		for j := range w {
			cells[i][j] = gridCell{r: ' '}
		}
	}
	return &grid{w: w, h: h, border: cBorder, cells: cells}
}

// put writes s starting at (x,y), clipped to the grid. ANSI SGR sequences
// in s update the style applied to subsequent cells; they never advance
// the column.
func (g *grid) put(x, y int, s string) {
	if y < 0 || y >= g.h {
		return
	}
	col := x
	style := lipgloss.NewStyle()
	link := ""
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			// CSI sequence: consume until a final byte in @-~.
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				if s[j] == 'm' {
					style = styleFromSGR(s[i+2 : j])
				}
				i = j + 1
				continue
			}
			i = j
			continue
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			// OSC sequence: consume through BEL or ST (ESC \).
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			seq := s[i:j]
			if target, ok := hyperlinkTarget(seq); ok {
				if target == "" {
					link = ""
				} else {
					link = seq
				}
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		rw := runeWidth(r)
		if col >= g.w {
			return
		}
		if col >= 0 {
			if col+rw > g.w {
				// A wide rune would spill past the grid's right edge.
				return
			}
			// Clear any wide rune cells that overlap the target span.
			for c := col; c < col+rw; c++ {
				cell := g.cells[y][c]
				if cell.cont {
					b := c - 1
					for b >= 0 && g.cells[y][b].cont {
						b--
					}
					if b >= 0 {
						g.cells[y][b] = gridCell{r: ' '}
					}
				} else if cell.width > 1 {
					for k := 1; k < cell.width && c+k < g.w; k++ {
						g.cells[y][c+k] = gridCell{r: ' '}
					}
				}
			}
			g.cells[y][col] = gridCell{style: style, r: r, link: link, width: rw}
			for k := 1; k < rw; k++ {
				g.cells[y][col+k] = gridCell{style: style, cont: true, link: link}
			}
		}
		col += rw
	}
}

// runeWidth returns the terminal cell width of r (at least 1).
func runeWidth(r rune) int {
	w := ansi.StringWidth(string(r))
	if w < 1 {
		return 1
	}
	return w
}

// borderLine renders one horizontal border row (corners + edges) in the
// muted slate color.
func borderLine(left, fill, right string, w int, c color.Color) string {
	if w < 2 {
		return ""
	}
	return lipgloss.NewStyle().Foreground(c).Render(
		left + strings.Repeat(fill, w-2) + right)
}

// panel draws a rounded, subtly-colored bordered box at (x,y,w,h) with a
// centered muted title, then returns the inner content area
// (x+1, y+1, w-2, h-2).
func (g *grid) panel(x, y, w, h int, title string) (ix, iy, iw, ih int) {
	style := lipgloss.NewStyle().Foreground(cMuted)
	return g.panelBox(x, y, w, h, title, false, func(t string) string {
		return style.Render(t)
	})
}

// panelPill draws a bordered box with a solid-colored capsule title offset
// from the left edge, then returns the inner content area (x+1, y+1, w-2, h-2).
func (g *grid) panelPill(x, y, w, h int, title string, bg, fg color.Color, bold bool) (ix, iy, iw, ih int) {
	return g.panelBox(x, y, w, h, title, true, func(t string) string {
		return renderPill(bg, fg, bold, t)
	})
}

// panelBox draws a bordered panel and places its title either centered or
// as a left-offset pill, returning the inner content rectangle.
func (g *grid) panelBox(x, y, w, h int, title string, leftPill bool, renderTitle func(string) string) (ix, iy, iw, ih int) {
	if w < 2 || h < 2 {
		return 0, 0, 0, 0
	}
	// Top border with title.
	g.put(x, y, borderLine("╭", "─", "╮", w, g.border))
	if leftPill {
		offset := 2
		if maxW := w - 1 - offset; maxW > 0 {
			pill := renderTitle(title)
			if lipgloss.Width(pill) > maxW {
				pill = truncateStyled(pill, maxW)
			}
			g.put(x+offset, y, pill)
		}
	} else {
		t := " " + title + " "
		if utf8.RuneCountInString(t) > w-2 {
			r := []rune(t)
			t = string(r[:w-2])
		}
		tx := x + (w-utf8.RuneCountInString(t))/2
		if tx < x+1 {
			tx = x + 1
		}
		if tx+utf8.RuneCountInString(t) <= x+w-1 {
			g.put(tx, y, renderTitle(t))
		}
	}
	// Bottom border.
	if y+h-1 < g.h {
		g.put(x, y+h-1, borderLine("╰", "─", "╯", w, g.border))
	}
	// Vertical borders.
	for dy := 1; dy < h-1; dy++ {
		if y+dy >= g.h {
			break
		}
		g.put(x, y+dy, lipgloss.NewStyle().Foreground(g.border).Render("│"))
		g.put(x+w-1, y+dy, lipgloss.NewStyle().Foreground(g.border).Render("│"))
	}
	return x + 1, y + 1, w - 2, h - 2
}

// String serializes the grid to ANSI text, grouping adjacent cells with
// identical styles and OSC 8 links. Cells with no explicit background
// (lipgloss.NoColor{}) render with no background (transparent / terminal
// default) so the TUI uses the terminal's native background.
func (g *grid) String() string {
	var b strings.Builder
	for y := 0; y < g.h; y++ {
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
				b.WriteString(cur.Render(run.String()))
			} else {
				b.WriteString(run.String())
			}
			run.Reset()
		}
		closeLink := func() {
			if curLink != "" {
				b.WriteString("\x1b]8;;\x1b\\")
				curLink = ""
			}
		}
		for x := 0; x < g.w; x++ {
			c := g.cells[y][x]
			if c.cont {
				continue
			}
			style := c.style
			styleChanged := !curSet || style.Render("x") != cur.Render("x")
			linkChanged := c.link != curLink
			if styleChanged || linkChanged {
				flush()
				if linkChanged {
					closeLink()
					if c.link != "" {
						b.WriteString(c.link)
						curLink = c.link
					}
				}
				if styleChanged {
					cur = style
					curSet = true
				}
			}
			run.WriteRune(c.r)
		}
		flush()
		closeLink()
		if y < g.h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
