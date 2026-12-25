package tui

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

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
				idx := parseDecimalInt(fields[i+1])
				i += 2
				c := ansi.IndexedColor(idx)
				if n == 38 {
					st = st.Foreground(c)
				} else {
					st = st.Background(c)
				}
			} else if i < len(fields) && fields[i] == "2" && i+3 < len(fields) {
				r, g, b := parseDecimalInt(fields[i+1]), parseDecimalInt(fields[i+2]), parseDecimalInt(fields[i+3])
				i += 4
				c := lipgloss.Color(formatHexColor(r, g, b))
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

// parseDecimalInt parses a non-negative decimal integer, returning 0 on invalid input.
func parseDecimalInt(s string) int {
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

// formatHexColor clamps the channels and formats them as a lowercase #rrggbb color.
func formatHexColor(r, g, b int) string {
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
