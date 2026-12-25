package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// colorBar returns a sleek thin colored progress bar of `width` cells filled
// to pct percent. Vibrant emerald for normal use (<60%), amber for >=60%,
// and rose for >=80%.
func colorBar(pct float64, width int) string {
	var col color.Color
	switch {
	case pct >= 80:
		col = cRose
	case pct >= 60:
		col = cAmber
	default:
		col = cEmerald
	}
	return barWithColor(pct, width, col)
}

// cacheHitColorBar renders the cache-hit bar, where high is good: vibrant
// emerald for a good hit rate, amber/rose only for low rates.
func cacheHitColorBar(pct float64, width int) string {
	var col color.Color
	switch {
	case pct >= 50:
		col = cEmerald
	case pct >= 20:
		col = cAmber
	default:
		col = cRose
	}
	return barWithColor(pct, width, col)
}

// barWithColor renders a progress bar of `width` cells in col using crisp
// block chars: '█' filled and '░' empty in cBorder.
func barWithColor(pct float64, width int, col color.Color) string {
	if width <= 0 {
		return ""
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int(pct*float64(width)/100 + 0.5)
	barStyle := lipgloss.NewStyle().Foreground(col)
	dimStyle := lipgloss.NewStyle().Foreground(cBorder)
	return barStyle.Render(strings.Repeat("█", filled)) +
		dimStyle.Render(strings.Repeat("░", width-filled))
}

// formatCompactNumber renders n in compact K/M/B notation with one decimal place,
// trimming a trailing ".0" (e.g. 540, 1.2K, 15K, 2.4M, 1.1B).
func formatCompactNumber(n int64) string {
	switch {
	case n < 1_000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return trimTrailingZero(fmt.Sprintf("%.1fK", float64(n)/1_000))
	case n < 1_000_000_000:
		return trimTrailingZero(fmt.Sprintf("%.1fM", float64(n)/1_000_000))
	default:
		return trimTrailingZero(fmt.Sprintf("%.1fB", float64(n)/1_000_000_000))
	}
}

// trimTrailingZero removes a trailing ".0" from a formatted compact number.
func trimTrailingZero(s string) string {
	return strings.TrimSuffix(s, ".0")
}

// keyValueRow renders a dim label + bright value pair padded to width. The value is
// truncated so the row never exceeds width.
func keyValueRow(label, value string, width int) string {
	if width <= 0 {
		return ""
	}
	lbl := kvLabel.Render(label)
	lblW := lipgloss.Width(lbl)
	if lblW >= width {
		return truncateStyled(lbl, width)
	}
	val := kvValue.Render(value)
	if avail := width - lblW - 1; lipgloss.Width(val) > avail {
		val = truncateStyled(val, avail)
	}
	gap := width - lblW - lipgloss.Width(val)
	if gap < 1 {
		gap = 1
	}
	return fitStyled(lbl+strings.Repeat(" ", gap)+val, width)
}

// thresholdColor returns a vibrant threshold color for a percentage:
// emerald below 60%, amber at >=60%, rose at >=80%.
func thresholdColor(pct float64) color.Color {
	switch {
	case pct >= 80:
		return cRose
	case pct >= 60:
		return cAmber
	default:
		return cEmerald
	}
}

// coloredDivider renders a stats-section title in col followed by a thin
// horizontal rule spanning the remaining width, e.g. "HOST ─────────".
// It parallels sectionDivider in theme.go without changing other tabs.
func coloredDivider(title string, width int, col color.Color) string {
	if width <= 0 {
		return ""
	}
	titleStyle := lipgloss.NewStyle().Foreground(col)
	ruleStyle := lipgloss.NewStyle().Foreground(cBorder)
	t := strings.ToUpper(strings.TrimSpace(title))
	if t == "" {
		return ruleStyle.Render(strings.Repeat("─", width))
	}
	if width == 1 {
		return titleStyle.Render(ansi.Truncate(t, 1, ""))
	}
	if lipgloss.Width(t) > width-1 {
		t = ansi.Truncate(t, width-1, "")
	}
	tw := lipgloss.Width(t)
	ruleW := width - tw - 1
	if ruleW <= 0 {
		return titleStyle.Render(t)
	}
	return titleStyle.Render(t) + " " + ruleStyle.Render(strings.Repeat("─", ruleW))
}

// colored renders plain text in col for vibrant stats metric values.
func colored(text string, col color.Color) string {
	return lipgloss.NewStyle().Foreground(col).Render(text)
}

// threadStatus renders a worker thread's busy/idle status as colored text.
func threadStatus(busy bool) string {
	if busy {
		return lipgloss.NewStyle().Foreground(cAmber).Render("● BUSY")
	}
	return lipgloss.NewStyle().Foreground(cEmerald).Render("○ IDLE")
}

// queueStatus renders the FIFO queue depth as colored text.
func queueStatus(queued int) string {
	if queued > 0 {
		return lipgloss.NewStyle().Foreground(cCyan).Render(fmt.Sprintf("queue %d", queued))
	}
	return lipgloss.NewStyle().Foreground(cIndigo).Render("0")
}

// percentText renders a percentage in threshold-colored plain text.
func percentText(pct float64, col color.Color) string {
	return lipgloss.NewStyle().Foreground(col).Render(fmt.Sprintf("%.0f%%", pct))
}

// renderStats draws the right-hand System & Bot panel with host, bot,
// prompt-cache, and pairing sections.
func (m Model) renderStats(g *grid, x, y, w, h int) {
	ix, iy, iw, ih := g.panelPill(x, y, w, h, "System & Bot", cPillBg, cMuted, false)
	if iw <= 0 || ih <= 0 {
		return
	}
	row := 0
	put := func(s string) {
		if row >= ih {
			return
		}
		g.put(ix, iy+row, fitStyled(s, iw))
		row++
	}
	blank := func() {
		if row < ih {
			row++
		}
	}

	st := m.stats

	// --- Host section ---
	put(coloredDivider("HOST", iw, cIndigo))
	if st.hostRAMTotalMB > 0 {
		ramBg := thresholdColor(st.hostRAMPct)
		put(keyValueRow("RAM", percentText(st.hostRAMPct, ramBg)+" "+
			kvLabel.Render(fmt.Sprintf("%d/%d MB", st.hostRAMUsedMB, st.hostRAMTotalMB)), iw))
		put("  " + colorBar(st.hostRAMPct, min(iw-4, 24)))
	} else {
		put(keyValueRow("RAM", "n/a", iw))
	}
	put(keyValueRow("Load", colored(fmt.Sprintf("%.2f %.2f %.2f", st.load1, st.load5, st.load15), cAmber), iw))
	put(keyValueRow("Uptime", colored(formatDuration(st.uptime()), cCyan), iw))
	blank()

	// --- Bot section ---
	put(coloredDivider("BOT", iw, cEmerald))
	botNum := m.botNumber
	botNumCol := cEmerald
	if m.status != StatusConnected || botNum == "" {
		botNum = "-"
		botNumCol = cRose
	}
	put(keyValueRow("Bot Number", colored(botNum, botNumCol), iw))
	procRAMPct := 0.0
	if st.procSysMB > 0 {
		procRAMPct = float64(st.procAllocMB) / float64(st.procSysMB) * 100
	}
	procRAMBg := thresholdColor(procRAMPct)
	put(keyValueRow("Process RAM", percentText(procRAMPct, procRAMBg)+" "+
		kvLabel.Render(fmt.Sprintf("%d/%d MB", st.procAllocMB, st.procSysMB)), iw))
	put("  " + colorBar(procRAMPct, min(iw-4, 24)))
	put(keyValueRow("Goroutines", colored(fmt.Sprintf("%d", st.goroutines), cViolet), iw))
	put(keyValueRow("Sessions", colored(fmt.Sprintf("%d active", len(m.sessions)), cIndigo), iw))
	put(keyValueRow("Thread 1", threadStatus(m.workerBusy >= 1), iw))
	put(keyValueRow("Thread 2", threadStatus(m.workerBusy >= 2), iw))
	put(keyValueRow("FIFO", queueStatus(m.workerQueued), iw))
	blank()

	// --- Cache section ---
	put(coloredDivider("PROMPT CACHE", iw, cAmber))
	hit := m.CacheHitRate()
	hitBg := cRose
	switch {
	case hit >= 50:
		hitBg = cEmerald
	case hit >= 20:
		hitBg = cAmber
	}
	put(keyValueRow("Cache Hit", percentText(hit, hitBg), iw))
	put("  " + cacheHitColorBar(hit, min(iw-4, 24)))
	put(keyValueRow("Requests", colored(fmt.Sprintf("%d", m.requests), cIndigo), iw))
	put(keyValueRow("Input", colored(formatCompactNumber(m.promptTokens), cCyan), iw))
	put(keyValueRow("Output", colored(formatCompactNumber(m.completionTokens), cEmerald), iw))
	put(keyValueRow("Cached", colored(formatCompactNumber(m.cachedTokens), cAmber), iw))
	tpsText := colored("-", cRose)
	if m.avgTPS > 0 {
		tpsText = colored(fmt.Sprintf("%.1f tok/s", m.avgTPS), cEmerald)
	}
	put(keyValueRow("Avg TPS", tpsText, iw))

	// QR pairing card while pairing.
	if m.qrLink != "" && row+4 < ih {
		blank()
		put(coloredDivider("PAIRING", iw, cViolet))
		card := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cAmber).
			Padding(0, 1)
		cardText := dimHint.Render("Scan to link a device") + "\n" +
			hyperlink(m.qrLink, clickHereStyle.Render("[ Click Here ]"))
		lines := strings.Split(card.Render(cardText), "\n")
		for _, ln := range lines {
			if row >= ih {
				break
			}
			// Keep the card strictly inside the panel inner width, then
			// center it horizontally.
			if lipgloss.Width(ln) > iw {
				ln = fitStyled(ln, iw)
			}
			cw := lipgloss.Width(ln)
			cx := ix + max(0, (iw-cw)/2)
			g.put(cx, iy+row, ln)
			row++
		}
	}
}

// formatDuration renders d as HH:MM:SS.
func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Seconds())
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}
