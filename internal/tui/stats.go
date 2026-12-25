package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// colorBar returns a sleek thin colored progress bar of `width` cells filled
// to pct percent. Normal usage (<60%) stays calm muted; amber/rose are
// reserved for >=60% / >=80%.
func colorBar(pct float64, width int) string {
	var col color.Color
	switch {
	case pct >= 80:
		col = cRose
	case pct >= 60:
		col = cAmber
	default:
		col = cMuted
	}
	return barWithColor(pct, width, col)
}

// cacheHitColorBar renders the cache-hit bar, where high is good: soft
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

// barWithColor renders a progress bar of `width` cells in col.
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
	dimStyle := lipgloss.NewStyle().Foreground(cDim)
	return barStyle.Render(strings.Repeat("━", filled)) +
		dimStyle.Render(strings.Repeat("─", width-filled))
}

// formatCompact renders n in compact K/M/B notation with one decimal place,
// trimming a trailing ".0" (e.g. 540, 1.2K, 15K, 2.4M, 1.1B).
func formatCompact(n int64) string {
	switch {
	case n < 1_000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return trimZero(fmt.Sprintf("%.1fK", float64(n)/1_000))
	case n < 1_000_000_000:
		return trimZero(fmt.Sprintf("%.1fM", float64(n)/1_000_000))
	default:
		return trimZero(fmt.Sprintf("%.1fB", float64(n)/1_000_000_000))
	}
}

// trimZero removes a trailing ".0" from a formatted compact number.
func trimZero(s string) string {
	return strings.TrimSuffix(s, ".0")
}

// kvRow renders a dim label + bright value pair padded to width. The value is
// truncated so the row never exceeds width.
func kvRow(label, value string, width int) string {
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

// threadStatus renders a worker thread's busy/idle status as colored text.
func threadStatus(busy bool) string {
	if busy {
		return lipgloss.NewStyle().Foreground(cAmber).Render("● BUSY")
	}
	return lipgloss.NewStyle().Foreground(cMuted).Render("○ IDLE")
}

// fifoStatus renders the FIFO queue depth as colored text.
func fifoStatus(queued int) string {
	if queued > 0 {
		return lipgloss.NewStyle().Foreground(cCyan).Render(fmt.Sprintf("queue %d", queued))
	}
	return lipgloss.NewStyle().Foreground(cMuted).Render("0")
}

// pctText renders a percentage in threshold-colored plain text.
func pctText(pct float64, col color.Color) string {
	return lipgloss.NewStyle().Foreground(col).Render(fmt.Sprintf("%.0f%%", pct))
}

// renderStats draws the right-hand System & Bot panel with host, bot,
// prompt-cache, pairing, and connection-status sections.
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
	put(sectionDivider("HOST", iw))
	if st.hostRAMTotalMB > 0 {
		ramBg := cMuted
		switch {
		case st.hostRAMPct >= 80:
			ramBg = cRose
		case st.hostRAMPct >= 60:
			ramBg = cAmber
		}
		put(kvRow("RAM", pctText(st.hostRAMPct, ramBg)+" "+
			kvLabel.Render(fmt.Sprintf("%d/%d MB", st.hostRAMUsedMB, st.hostRAMTotalMB)), iw))
		put("  " + colorBar(st.hostRAMPct, min(iw-4, 24)))
	} else {
		put(kvRow("RAM", "n/a", iw))
	}
	put(kvRow("Load", fmt.Sprintf("%.2f %.2f %.2f", st.load1, st.load5, st.load15), iw))
	put(kvRow("Uptime", formatDuration(st.uptime()), iw))
	blank()

	// --- Bot section ---
	put(sectionDivider("BOT", iw))
	botNum := m.botNumber
	if m.status != StatusConnected || botNum == "" {
		botNum = "-"
	}
	put(kvRow("Bot Number", botNum, iw))
	procRAMPct := 0.0
	if st.procSysMB > 0 {
		procRAMPct = float64(st.procAllocMB) / float64(st.procSysMB) * 100
	}
	procRAMBg := cMuted
	switch {
	case procRAMPct >= 80:
		procRAMBg = cRose
	case procRAMPct >= 60:
		procRAMBg = cAmber
	}
	put(kvRow("Process RAM", pctText(procRAMPct, procRAMBg)+" "+
		kvLabel.Render(fmt.Sprintf("%d/%d MB", st.procAllocMB, st.procSysMB)), iw))
	put("  " + colorBar(procRAMPct, min(iw-4, 24)))
	put(kvRow("Goroutines", fmt.Sprintf("%d", st.goroutines), iw))
	put(kvRow("Sessions", fmt.Sprintf("%d active", len(m.sessions)), iw))
	put(kvRow("Thread 1", threadStatus(m.workerBusy >= 1), iw))
	put(kvRow("Thread 2", threadStatus(m.workerBusy >= 2), iw))
	put(kvRow("FIFO", fifoStatus(m.workerQueued), iw))
	blank()

	// --- Cache section ---
	put(sectionDivider("PROMPT CACHE", iw))
	hit := m.CacheHitRate()
	hitBg := cRose
	switch {
	case hit >= 50:
		hitBg = cEmerald
	case hit >= 20:
		hitBg = cAmber
	}
	put(kvRow("Cache Hit", pctText(hit, hitBg), iw))
	put("  " + cacheHitColorBar(hit, min(iw-4, 24)))
	put(kvRow("Requests", fmt.Sprintf("%d", m.requests), iw))
	put(kvRow("Input", formatCompact(m.promptTokens), iw))
	put(kvRow("Output", formatCompact(m.completionTokens), iw))
	put(kvRow("Cached", formatCompact(m.cachedTokens), iw))
	tpsText := "-"
	if m.avgTPS > 0 {
		tpsText = fmt.Sprintf("%.1f tok/s", m.avgTPS)
	}
	put(kvRow("Avg TPS", tpsText, iw))

	// QR pairing card while pairing.
	if m.qrLink != "" && row+4 < ih {
		blank()
		put(sectionDivider("PAIRING", iw))
		card := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cAmber).
			Padding(0, 1)
		cardText := dimHint.Render("Scan to link a device") + "\n" +
			osc8Link(m.qrLink, clickHereStyle.Render("[ Click Here ]"))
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

	// Brand + WhatsApp status pills at the bottom of the right panel.
	var statusFg color.Color
	var statusLabel string
	switch m.status {
	case StatusConnected:
		statusFg, statusLabel = cEmerald, "● CONNECTED"
	case StatusPairing:
		statusFg, statusLabel = cAmber, "◌ PAIRING"
	default:
		statusFg, statusLabel = cRose, "○ DISCONNECTED"
	}
	blank()
	brand := lipgloss.NewStyle().Foreground(cMuted).Render("ZENITH")
	put(brand + " " + renderPill(cPillBg, statusFg, false, statusLabel))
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
