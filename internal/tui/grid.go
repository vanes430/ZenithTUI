package tui

import (
	"fmt"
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
			if target, ok := osc8Target(seq); ok {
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

// styleFromSGR converts an SGR parameter list (the text between "ESC[" and
// "m") into a lipgloss style. Only the attributes lipgloss emits are
// handled; unknown parameters are ignored.
func styleFromSGR(params string) lipgloss.Style {
	st := lipgloss.NewStyle()
	if params == "" {
		return st
	}
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); {
		p := fields[i]
		if p == "" {
			p = "0"
		}
		n := 0
		for _, c := range p {
			if c < '0' || c > '9' {
				n = -1
				break
			}
			n = n*10 + int(c-'0')
		}
		i++
		if n < 0 {
			continue
		}
		switch {
		case n == 0:
			st = lipgloss.NewStyle()
		case n == 1:
			st = st.Bold(true)
		case n == 2:
			st = st.Faint(true)
		case n == 3:
			st = st.Italic(true)
		case n == 4:
			st = st.Underline(true)
		case n == 7:
			st = st.Reverse(true)
		case n == 22:
			st = st.Bold(false).Faint(false)
		case n == 23:
			st = st.Italic(false)
		case n == 24:
			st = st.Underline(false)
		case n == 27:
			st = st.Reverse(false)
		case n == 39:
			st = st.Foreground(lipgloss.NoColor{})
		case n == 49:
			st = st.Background(lipgloss.NoColor{})
		case n >= 30 && n <= 37:
			st = st.Foreground(ansiColor(n - 30))
		case n == 38 || n == 48:
			// Extended color: 38;5;N or 38;2;R;G;B.
			if i < len(fields) && fields[i] == "5" && i+1 < len(fields) {
				idx := atoi(fields[i+1])
				i += 2
				c := ansi.IndexedColor(idx)
				if n == 38 {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
			} else if i < len(fields) && fields[i] == "2" && i+3 < len(fields) {
				r, g, b := atoi(fields[i+1]), atoi(fields[i+2]), atoi(fields[i+3])
				i += 4
				c := lipgloss.Color(rgbHex(r, g, b))
				if n == 38 {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
			}
		case n >= 90 && n <= 97:
			st = st.Foreground(ansiBrightColor(n - 90))
		case n >= 100 && n <= 107:
			st = st.Background(ansiBrightColor(n - 100))
		}
	}
	return st
}

// atoi parses a non-negative decimal integer, returning 0 on invalid input.
func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// ansiColor maps the 8 basic ANSI colors to GitHub Dark Default values.
func ansiColor(n int) color.Color {
	switch n {
	case 0:
		return cBg
	case 1:
		return cRose
	case 2:
		return cEmerald
	case 3:
		return cGold
	case 4:
		return cCyan
	case 5:
		return cViolet
	case 6:
		return cCyan
	default:
		return cText
	}
}

// ansiBrightColor maps bright ANSI colors (90-97 / 100-107).
func ansiBrightColor(n int) color.Color {
	switch n {
	case 0:
		return cDim
	case 1:
		return cRose
	case 2:
		return cEmerald
	case 3:
		return cGold
	case 4:
		return cCyan
	case 5:
		return cViolet
	case 6:
		return cCyan
	default:
		return cBright
	}
}

// rgbHex clamps the channels and formats them as a lowercase #rrggbb color.
func rgbHex(r, g, b int) string {
	if r < 0 {
		r = 0
	}
	if r > 255 {
		r = 255
	}
	if g < 0 {
		g = 0
	}
	if g > 255 {
		g = 255
	}
	if b < 0 {
		b = 0
	}
	if b > 255 {
		b = 255
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

// fitStyled pads/truncates an ANSI-styled string to exactly n visible
// columns. Truncation walks runes while skipping escape sequences so ANSI
// codes are never cut mid-sequence; the style is closed before the cut.
func fitStyled(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(s) && col < n {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			// Copy the whole CSI sequence verbatim.
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				b.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			// Copy the whole OSC sequence verbatim and track OSC 8 links.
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
			b.WriteString(seq)
			if target, ok := osc8Target(seq); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		// Wide runes occupy multiple columns; stop if they would overflow.
		w := runeWidth(r)
		if col+w > n {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if linkOpen {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	// Close any open style before padding.
	b.WriteString(ansi.ResetStyle)
	// Pad with spaces to reach n columns.
	if col < n {
		b.WriteString(strings.Repeat(" ", n-col))
	}
	return b.String()
}

// truncateStyled truncates an ANSI-styled string to at most n visible
// columns, skipping escape sequences and closing any open style/link.
func truncateStyled(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	col := 0
	linkOpen := false
	i := 0
	for i < len(s) && col < n {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			if j < len(s) {
				b.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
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
			b.WriteString(seq)
			if target, ok := osc8Target(seq); ok {
				linkOpen = target != ""
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		w := runeWidth(r)
		if col+w > n {
			break
		}
		b.WriteRune(r)
		col += w
	}
	if linkOpen {
		b.WriteString("\x1b]8;;\x1b\\")
	}
	b.WriteString(ansi.ResetStyle)
	return b.String()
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
