package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const clickHereLabel = "[ Click Here ]"

const bottomPillLabel = "[ ↓ Bottom ]"

// Incoming-message prefixes are added in the rendering layer (after
// sanitizeText) so the emoji survive sanitization. The grid handles their
// wide-rune cell spans when placing them.
const (
	inAcceptedPrefix = "🤖 "
	inBlockedPrefix  = "🚫 "
)

// logTitle returns the Logs panel title, including the scroll offset when
// scrolled away from the bottom.
func logTitle(scroll int) string {
	if scroll > 0 {
		return fmt.Sprintf("Logs (↑%d)", scroll)
	}
	return "Logs"
}

// logFilterDef is one clickable Logs filter label.
type logFilterDef struct {
	key   string
	label string
}

// logFilterDefs are the Logs panel filter labels, in display order.
var logFilterDefs = []logFilterDef{
	{key: "all", label: "All"},
	{key: "ai", label: "AI"},
	{key: "wa", label: "WA"},
	{key: "err", label: "Err"},
}

// logFilterPill is one rendered Logs filter label and its screen hit box.
type logFilterPill struct {
	key      string
	rendered string
	hit      btnHit
}

// layoutLogFilters lays out the Logs filter labels on the panel's top border,
// to the right of the title pill and reserving room for the [ ↓ Bottom ] pill
// on the far right. Both rendering and mouse hit-testing use this layout.
// Filters render as clean inline text (no pill background): the active
// filter is indigo, bold, and underlined; inactive filters are dim.
func layoutLogFilters(x, y, w int, title, active string) []logFilterPill {
	if w < 2 {
		return nil
	}
	offset := 2
	maxW := w - 1 - offset
	if maxW <= 0 {
		return nil
	}
	titleW := lipgloss.Width(renderPill(cPillBg, cMuted, false, title))
	if titleW > maxW {
		titleW = maxW
	}
	startX := x + offset + titleW + 1
	bottomW := lipgloss.Width(renderPill(cCyan, cBg, true, bottomPillLabel))
	// Leave one border cell between the filters and the bottom pill.
	rightLimit := x + w - 1 - bottomW - 1
	if active == "" {
		active = "all"
	}
	var pills []logFilterPill
	for _, f := range logFilterDefs {
		var rendered string
		if f.key == active {
			rendered = lipgloss.NewStyle().Foreground(cIndigo).Bold(true).Underline(true).Render(f.label)
		} else {
			rendered = lipgloss.NewStyle().Foreground(cDim).Render(f.label)
		}
		pw := lipgloss.Width(rendered)
		if pw <= 0 || startX+pw > rightLimit {
			break
		}
		pills = append(pills, logFilterPill{
			key:      f.key,
			rendered: rendered,
			hit:      btnHit{x: startX, y: y, w: pw},
		})
		startX += pw + 1
	}
	return pills
}

// logFilterPills returns the current Logs filter labels and hit boxes.
func (m Model) logFilterPills() []logFilterPill {
	x, y, w, h := m.logPanelBounds()
	if w < 3 || h < 2 {
		return nil
	}
	layout := m.layoutLogs(x+1, y+1, w-3, h-2)
	return layoutLogFilters(x, y, w, logTitle(layout.scroll), m.logFilter)
}

// logBottomPill renders the [ ↓ Bottom ] pill and returns its exact screen
// hit box when the Logs panel is paused or scrolled away from the bottom.
func (m Model) logBottomPill() (rendered string, hit btnHit, ok bool) {
	if !m.logPaused && m.logScroll <= 0 {
		return "", btnHit{}, false
	}
	x, y, w, h := m.logPanelBounds()
	if w < 2 || h < 2 {
		return "", btnHit{}, false
	}
	rendered = renderPill(cCyan, cBg, true, bottomPillLabel)
	pw := lipgloss.Width(rendered)
	if pw > w-2 {
		return "", btnHit{}, false
	}
	offset := 2
	tw := lipgloss.Width(renderPill(cPillBg, cMuted, false, logTitle(max(0, m.logScroll))))
	if maxW := w - 1 - offset; maxW <= 0 {
		tw = 0
	} else if tw > maxW {
		tw = maxW
	}
	if offset+tw > w-1-pw {
		return "", btnHit{}, false
	}
	return rendered, btnHit{x: x + w - 1 - pw, y: y, w: pw}, true
}

// renderLogs draws the left log panel with color-coded lines.
func (m Model) renderLogs(g *grid, x, y, w, h int) {
	layout := m.layoutLogs(x+1, y+1, w-3, h-2)
	ix, iy, iw, ih := g.panelPill(x, y, w, h, logTitle(layout.scroll), cPillBg, cMuted, false)
	for _, pill := range layoutLogFilters(x, y, w, logTitle(layout.scroll), m.logFilter) {
		g.put(pill.hit.x, pill.hit.y, pill.rendered)
	}
	bottomRendered, bottomHit, bottomOK := m.logBottomPill()
	if bottomOK {
		g.put(bottomHit.x, bottomHit.y, bottomRendered)
	}
	// Live-search pill on the top border while searching or while a filter
	// stays active; it sits left of the [ ↓ Bottom ] pill, and the copy
	// notice stacks left of it.
	rightLimit := x + w - 1
	if bottomOK {
		rightLimit = bottomHit.x - 1
	}
	if m.logSearching || m.logSearch != "" {
		searchPill := renderPill(cCyan, cBg, true, "/ "+m.logSearch+"█")
		searchW := lipgloss.Width(searchPill)
		searchX := rightLimit - searchW
		if searchX >= x+2 && searchW <= w-4 {
			g.put(searchX, y, searchPill)
			rightLimit = searchX - 1
		}
	}
	if time.Now().Before(m.copyNoticeUntil) {
		notice := renderPill(cEmerald, cBg, true, "✓ Copied!")
		nw := lipgloss.Width(notice)
		nx := rightLimit - nw
		if nx >= x+2 && nw <= w-4 {
			g.put(nx, y, notice)
		}
	}
	if iw <= 0 || ih <= 0 {
		return
	}
	textW := iw - 1
	if textW < 0 {
		textW = 0
	}
	for i, ln := range layout.lines {
		g.put(ix, iy+i, fitStyled(ln, textW))
	}
	if m.selActive && m.selDragging && textW > 0 {
		selStyle := lipgloss.NewStyle().
			Foreground(cText).
			Background(cActivePillBg)
		startX, startY, endX, endY := m.selBounds()
		for row := clampInt(startY, 0, ih-1); row <= clampInt(endY, 0, ih-1); row++ {
			c0, c1 := 0, textW-1
			if row == startY {
				c0 = startX
			}
			if row == endY {
				c1 = endX
			}
			c0 = clampInt(c0, 0, textW-1)
			c1 = clampInt(c1, 0, textW-1)
			gy := iy + row
			if gy < 0 || gy >= g.h {
				continue
			}
			for col := c0; col <= c1; col++ {
				gx := ix + col
				if gx < 0 || gx >= g.w {
					continue
				}
				// Style the base cell of a wide rune so selecting across an
				// emoji prefix highlights it cleanly.
				if g.cells[gy][gx].cont {
					b := gx - 1
					for b >= ix && g.cells[gy][b].cont {
						b--
					}
					if b >= ix {
						g.cells[gy][b].style = selStyle
					}
				}
				g.cells[gy][gx].style = selStyle
			}
		}
	}
	if len(m.logs) == 0 && ih > 0 {
		g.put(ix, iy, fitStyled(dimHint.Render("waiting for events…"), textW))
	}
	// Vertical scrollbar on the right inner edge.
	sx := x + w - 2
	trackStyle := lipgloss.NewStyle().Foreground(cBorder)
	thumbStyle := lipgloss.NewStyle().Foreground(cBorder)
	thumbH := ih
	thumbTop := iy
	if layout.totalLines > ih {
		thumbH = ih * ih / layout.totalLines
		if thumbH < 1 {
			thumbH = 1
		}
		maxScroll := layout.totalLines - ih
		travel := ih - thumbH
		if maxScroll > 0 && travel > 0 {
			thumbTop = iy + travel - layout.scroll*travel/maxScroll
		}
	} else {
		thumbStyle = lipgloss.NewStyle().Foreground(cBorder)
	}
	for row := range ih {
		sy := iy + row
		g.put(sx, sy, trackStyle.Render("│"))
		if sy >= thumbTop && sy < thumbTop+thumbH {
			g.put(sx, sy, thumbStyle.Render("█"))
		}
	}
}

// logEntryStyle computes the timestamp, level badge, and message style for a
// log entry.
func logEntryStyle(l LogEvent) (ts, badgeStr string, msgStyle lipgloss.Style) {
	ts = dimHint.Render(l.At.Format("15:04:05")) + " "

	level := strings.ToLower(l.Level)
	msg := l.Message
	badge := ""
	badgeStyle := levelInfo
	msgStyle = lipgloss.NewStyle().Foreground(cText)

	switch {
	case level == "in":
		return ts, lipgloss.NewStyle().Foreground(cEmerald).Render("→ IN"), inMsgStyle
	case level == "in_blocked":
		return ts, lipgloss.NewStyle().Foreground(cRose).Render("→ IN"), inBlockedMsgStyle
	case level == "out":
		return ts, lipgloss.NewStyle().Foreground(cViolet).Render("← OUT"), inMsgStyle
	case l.Link != "" || strings.Contains(msg, "http://") || strings.Contains(msg, "https://"):
		// QR / link lines: cyan underlined link.
		badge, badgeStyle = "LINK", levelConsole
		if l.Link == "" {
			msgStyle = msgConsole
		}
	case strings.HasPrefix(level, "console") || strings.HasPrefix(strings.ToLower(msg), "[console]"):
		badge, badgeStyle = "CNLS", levelConsole
		msgStyle = msgConsole
	case strings.HasPrefix(level, "ai") || strings.HasPrefix(strings.ToLower(msg), "[ai]"):
		badge, badgeStyle = "AI  ", levelAI
	case strings.HasPrefix(level, "wa") || strings.HasPrefix(strings.ToLower(msg), "[wa]"):
		badge, badgeStyle = "WA  ", levelWA
	case level == "warn" || level == "warning":
		badge, badgeStyle = "WARN", levelWarn
	case level == "error" || level == "err":
		badge, badgeStyle = "ERR ", levelError
	case level == "debug":
		badge, badgeStyle = "DBG ", dimHint
		msgStyle = msgDim
	default:
		badge, badgeStyle = "INFO", levelInfo
	}

	badgeStr = badgeStyle.Render("[" + badge + "]")
	return ts, badgeStr, msgStyle
}
func repeatSuffix(l LogEvent) string {
	if s := repeatSuffixPlain(l); s != "" {
		return repeatStyle.Render(s)
	}
	return ""
}

// collapsedLogLine renders one log entry on a single line. If it does not fit
// within width it is truncated to leave room for an [expand] badge; badgeCol
// is the badge's zero-based column in the line (-1 when absent) and badgeW is
// its visible width.
func collapsedLogLine(l LogEvent, width int) (line string, badgeCol, badgeW int) {
	ts, badgeStr, msgStyle := logEntryStyle(l)
	visMsg := sanitizeText(l.Message)
	isIn := strings.EqualFold(l.Level, "in")
	isBlocked := strings.EqualFold(l.Level, "in_blocked")
	isOut := strings.EqualFold(l.Level, "out")

	var msg string
	switch {
	case isIn && l.Link == "":
		msg = renderInLogMessage(visMsg, inAcceptedPrefix, inSenderStyle, msgStyle)
	case isBlocked && l.Link == "":
		msg = renderInLogMessage(visMsg, inBlockedPrefix, inBlockedSenderStyle, msgStyle)
	case isOut && l.Link == "":
		msg = renderInLogMessage(visMsg, "", inSenderStyle, msgStyle)
	case l.Link != "":
		before, after, ok := strings.Cut(visMsg, clickHereLabel)
		if ok {
			msg = msgStyle.Render(before) +
				osc8Link(l.Link, clickHereStyle.Render(clickHereLabel)) +
				msgStyle.Render(after)
		} else {
			sep := ""
			if visMsg != "" {
				sep = " "
			}
			msg = msgStyle.Render(visMsg) + msgStyle.Render(sep) +
				osc8Link(l.Link, clickHereStyle.Render(clickHereLabel))
		}
	default:
		msg = msgStyle.Render(visMsg)
	}
	sep := " "
	suffix := repeatSuffix(l)
	full := ts + badgeStr + sep + msg + suffix
	if lipgloss.Width(full) <= width {
		return full, -1, 0
	}
	const label = "[expand]"
	badge := renderPill(cPillBg, cMuted, false, label)
	bw := lipgloss.Width(badge)
	sw := lipgloss.Width(suffix)
	ellipsis := dimHint.Render("…")
	ew := lipgloss.Width(ellipsis)
	if width <= bw+1+ew+sw {
		return truncateStyled(full, width), -1, 0
	}
	// Reserve room for the repeat suffix and the subtle ellipsis so
	// truncating the message for the [expand] badge cannot cut the counter
	// off; the badge hit box starts right after trunc+suffix+ellipsis+space.
	trunc := truncateStyled(full, width-1-ew-bw-sw)
	tw := lipgloss.Width(trunc)
	return trunc + suffix + ellipsis + " " + badge, tw + sw + ew + 1, bw
}

// expandedLogLayout renders an expanded log entry wrapped across multiple
// lines with a right-aligned [collapse] badge on the first line, returning its
// hit box.
func (m Model) expandedLogLayout(l LogEvent, width int) (lines []string, badgeCol, badgeW int) {
	lines = strings.Split(m.formatLogLine(l, width), "\n")
	collapseBadge := renderPill(cPillBg, cMuted, false, "[collapse]")
	cbw := lipgloss.Width(collapseBadge)
	if width < cbw {
		return lines, -1, 0
	}
	padW := width - cbw
	switch {
	case padW > 1:
		lines[0] = fitStyled(lines[0], padW-1) + " " + collapseBadge
	case padW == 1:
		lines[0] = fitStyled(lines[0], 1) + collapseBadge
	default:
		lines[0] = collapseBadge
	}
	return lines, padW, cbw
}

// appendRepeatSuffix appends suffixPlain intact to the last wrapped line
// when it fits within room, otherwise as its own trailing line. This keeps
// the counter (" x2") from being split across a wrap boundary.
func appendRepeatSuffix(wrapped []string, suffixPlain string, room int) []string {
	if suffixPlain == "" || len(wrapped) == 0 {
		return wrapped
	}
	last := wrapped[len(wrapped)-1]
	if lipgloss.Width(last)+lipgloss.Width(suffixPlain) <= room {
		wrapped[len(wrapped)-1] = last + suffixPlain
	} else {
		wrapped = append(wrapped, suffixPlain)
	}
	return wrapped
}

// formatLogLine renders one log entry with a muted timestamp, colored level
// badge, and a message whose links/highlights get extra styling.
func (m Model) formatLogLine(l LogEvent, width int) string {
	ts, badgeStr, msgStyle := logEntryStyle(l)
	isIn := strings.EqualFold(l.Level, "in")
	isBlocked := strings.EqualFold(l.Level, "in_blocked")
	isOut := strings.EqualFold(l.Level, "out")
	sep := " "

	// Wrap the visible message to fit: width - timestamp - badge - spaces.
	prefixW := lipgloss.Width(ts) + lipgloss.Width(badgeStr) + len(sep)
	room := width - prefixW - 1
	if room < 4 {
		room = 4
	}
	const clickLabel = clickHereLabel
	visMsg := sanitizeText(l.Message)
	suffixPlain := repeatSuffixPlain(l)
	if (isIn || isBlocked || isOut) && l.Link == "" {
		iconPrefix := ""
		senderStyle := inSenderStyle
		if isIn {
			iconPrefix = inAcceptedPrefix
		} else if isBlocked {
			iconPrefix = inBlockedPrefix
			senderStyle = inBlockedSenderStyle
		}
		sender, body, ok := strings.Cut(visMsg, ": ")
		if !ok || sender == "" {
			sender, body = "", visMsg
		}
		senderRendered := ""
		senderW := 0
		if sender != "" {
			senderRendered = senderStyle.Render(sender) + " "
			senderW = lipgloss.Width(senderRendered)
		}
		iconW := lipgloss.Width(iconPrefix)
		bodyRoom := room - iconW - senderW
		if bodyRoom < 4 {
			bodyRoom = 4
		}
		wrapped := strings.Split(ansi.Wrap(body, bodyRoom, ""), "\n")
		wrapped = appendRepeatSuffix(wrapped, suffixPlain, bodyRoom)
		indent := strings.Repeat(" ", prefixW)
		lines := make([]string, 0, len(wrapped))
		for i, part := range wrapped {
			rendered := msgStyle.Render(part)
			if i == len(wrapped)-1 && suffixPlain != "" && strings.HasSuffix(part, suffixPlain) {
				rendered = msgStyle.Render(strings.TrimSuffix(part, suffixPlain)) + repeatStyle.Render(suffixPlain)
			}
			if i == 0 {
				lines = append(lines, ts+badgeStr+sep+iconPrefix+senderRendered+rendered)
			} else {
				lines = append(lines, indent+rendered)
			}
		}
		return strings.Join(lines, "\n")
	}
	var wrapped []string
	if l.Link != "" {
		prefix, _, _ := strings.Cut(visMsg, clickLabel)
		prefix = strings.TrimRight(prefix, " ")
		wrapped = strings.Split(ansi.Wrap(prefix, room, ""), "\n")
		last := wrapped[len(wrapped)-1]
		sep := ""
		if last != "" {
			sep = " "
		}
		if lipgloss.Width(last)+lipgloss.Width(sep)+lipgloss.Width(clickLabel) <= room {
			wrapped[len(wrapped)-1] = last + sep + clickLabel
		} else {
			wrapped = append(wrapped, clickLabel)
		}
	} else {
		wrapped = strings.Split(ansi.Wrap(visMsg, room, ""), "\n")
	}
	wrapped = appendRepeatSuffix(wrapped, suffixPlain, room)
	indent := strings.Repeat(" ", prefixW)
	lines := make([]string, 0, len(wrapped))
	for i, part := range wrapped {
		core := part
		suf := ""
		if i == len(wrapped)-1 && suffixPlain != "" && strings.HasSuffix(part, suffixPlain) {
			core = strings.TrimSuffix(part, suffixPlain)
			suf = repeatStyle.Render(suffixPlain)
		}
		var rendered string
		if l.Link != "" {
			before, after, ok := strings.Cut(core, clickLabel)
			if ok {
				rendered = msgStyle.Render(before) +
					osc8Link(l.Link, clickHereStyle.Render(clickLabel)) +
					msgStyle.Render(after) + suf
			} else {
				rendered = msgStyle.Render(core) + suf
			}
		} else {
			rendered = msgStyle.Render(core) + suf
		}
		if i == 0 {
			lines = append(lines, ts+badgeStr+" "+rendered)
		} else {
			lines = append(lines, indent+rendered)
		}
	}
	return strings.Join(lines, "\n")
}

// renderInLogMessage renders an incoming user message as an optional wide
// emoji prefix, a sender, and a styled body. The message is expected as
// "sender: body" and visMsg must already be sanitized; prefix is added here so
// sanitizeText never strips the emoji.
func renderInLogMessage(visMsg, prefix string, senderStyle, msgStyle lipgloss.Style) string {
	sender, body, ok := strings.Cut(visMsg, ": ")
	if !ok || sender == "" {
		return prefix + msgStyle.Render(visMsg)
	}
	return prefix + senderStyle.Render(sender) + " " + msgStyle.Render(body)
}

// sanitizeText strips terminal-unsafe content from untrusted text so it can
// be rendered without breaking the TUI layout: ANSI escapes, control chars,
// bidi/format/zero-width runes, combining marks, and wide/symbol runes.
func sanitizeText(s string) string {
	s = ansi.Strip(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\r', '\n', '\t':
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
			unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) ||
			unicode.Is(unicode.Me, r) || unicode.Is(unicode.Co, r) ||
			unicode.Is(unicode.Cs, r) {
			continue
		}
		if r == '\u2713' {
			b.WriteRune(r)
			continue
		}
		if r > 0xFFFF || unicode.Is(unicode.So, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// sanitizeUser sanitizes a user/sender name and falls back to "user" when
// nothing visible remains.
func sanitizeUser(s string) string {
	s = sanitizeText(s)
	if s == "" {
		return "user"
	}
	return s
}
