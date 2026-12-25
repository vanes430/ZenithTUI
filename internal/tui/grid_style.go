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
	style := lipgloss.NewStyle()
	if params == "" {
		return style
	}
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); {
		part := fields[i]
		if part == "" {
			part = "0"
		}
		code := 0
		for _, char := range part {
			if char < '0' || char > '9' {
				code = -1
				break
			}
			code = code*10 + int(char-'0')
		}
		i++
		if code < 0 {
			continue
		}
		switch {
		case code == 0:
			style = lipgloss.NewStyle()
		case code == 1:
			style = style.Bold(true)
		case code == 2:
			style = style.Faint(true)
		case code == 3:
			style = style.Italic(true)
		case code == 4:
			style = style.Underline(true)
		case code == 7:
			style = style.Reverse(true)
		case code == 22:
			style = style.Bold(false).Faint(false)
		case code == 23:
			style = style.Italic(false)
		case code == 24:
			style = style.Underline(false)
		case code == 27:
			style = style.Reverse(false)
		case code == 39:
			style = style.Foreground(lipgloss.NoColor{})
		case code == 49:
			style = style.Background(lipgloss.NoColor{})
		case code >= 30 && code <= 37:
			style = style.Foreground(ansiColor(code - 30))
		case code == 38 || code == 48:
			// Extended color: 38;5;N or 38;2;R;G;B.
			if i < len(fields) && fields[i] == "5" && i+1 < len(fields) {
				index := parseDecimalInt(fields[i+1])
				i += 2
				color := ansi.IndexedColor(index)
				if code == 38 {
					style = style.Foreground(color)
				} else {
					style = style.Background(color)
				}
			} else if i < len(fields) && fields[i] == "2" && i+3 < len(fields) {
				red, green, blue := parseDecimalInt(fields[i+1]), parseDecimalInt(fields[i+2]), parseDecimalInt(fields[i+3])
				i += 4
				color := lipgloss.Color(formatHexColor(red, green, blue))
				if code == 38 {
					style = style.Foreground(color)
				} else {
					style = style.Background(color)
				}
			}
		case code >= 90 && code <= 97:
			style = style.Foreground(ansiBrightColor(code - 90))
		case code >= 100 && code <= 107:
			style = style.Background(ansiBrightColor(code - 100))
		}
	}
	return style
}

// parseDecimalInt parses a non-negative decimal integer, returning 0 on invalid input.
func parseDecimalInt(text string) int {
	value := 0
	for _, char := range text {
		if char < '0' || char > '9' {
			return 0
		}
		value = value*10 + int(char-'0')
	}
	return value
}

// ansiColor maps the 8 basic ANSI colors to GitHub Dark Default values.
func ansiColor(code int) color.Color {
	switch code {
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
func ansiBrightColor(code int) color.Color {
	switch code {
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
func formatHexColor(red, green, blue int) string {
	if red < 0 {
		red = 0
	}
	if red > 255 {
		red = 255
	}
	if green < 0 {
		green = 0
	}
	if green > 255 {
		green = 255
	}
	if blue < 0 {
		blue = 0
	}
	if blue > 255 {
		blue = 255
	}
	return fmt.Sprintf("#%02x%02x%02x", red, green, blue)
}
