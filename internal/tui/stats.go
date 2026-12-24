package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// colorBar returns a smooth colored progress bar of `width` cells filled to
// pct percent, colored emerald/amber/rose by threshold.
func colorBar(pct float64, width int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int(pct*float64(width)/100 + 0.5)
	var col color.Color
	switch {
	case pct >= 80:
		col = cRose
	case pct >= 60:
		col = cAmber
	default:
		col = cEmerald
	}
	barStyle := lipgloss.NewStyle().Foreground(col)
	dimStyle := lipgloss.NewStyle().Foreground(cDim)
	return barStyle.Render(strings.Repeat("█", filled)) +
		dimStyle.Render(strings.Repeat("░", width-filled))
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

// threadPill returns the colors and label for a worker thread pill.
func threadPill(busy bool) (color.Color, color.Color, bool, string) {
	if busy {
		return cAmber, cBg, true, "BUSY"
	}
	return cPillBg, cMuted, false, "IDLE"
}

// fifoPill returns the colors, bold flag, and depth label for the FIFO pill.
func fifoPill(queued int) (color.Color, color.Color, bool, string) {
	if queued > 0 {
		return cCyan, cBg, true, fmt.Sprintf("%d", queued)
	}
	return cPillBg, cMuted, false, "0"
}

// renderStats draws the right-hand System & Bot panel with host, bot,
// prompt-cache, pairing, and connection-status sections.
func (m Model) renderStats(g *grid, x, y, w, h int) {
	ix, iy, iw, ih := g.panelPill(x, y, w, h, "System & Bot", cIndigo, cBg, true)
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
	put(renderPill(cIndigo, cBg, true, "▸ Host"))
	if st.hostRAMTotalMB > 0 {
		ramBg := cEmerald
		switch {
		case st.hostRAMPct >= 80:
			ramBg = cRose
		case st.hostRAMPct >= 60:
			ramBg = cAmber
		}
		put(kvRow("RAM", renderPill(ramBg, cBg, true, fmt.Sprintf("%.0f%%", st.hostRAMPct))+" "+
			kvLabel.Render(fmt.Sprintf("%d/%d MB", st.hostRAMUsedMB, st.hostRAMTotalMB)), iw))
		put("  " + colorBar(st.hostRAMPct, min(iw-4, 24)))
	} else {
		put(kvRow("RAM", "n/a", iw))
	}
	put(kvRow("Load", renderPill(cViolet, cBg, true, fmt.Sprintf("%.2f %.2f %.2f", st.load1, st.load5, st.load15)), iw))
	put(kvRow("Uptime", renderPill(cCyan, cBg, true, formatDuration(st.uptime())), iw))
	blank()

	// --- Bot section ---
	put(renderPill(cViolet, cBg, true, "▸ Bot"))
	botNum := m.botNumber
	botNumBg := cEmerald
	if m.status != StatusConnected || botNum == "" {
		botNum = "-"
		botNumBg = cRose
	}
	put(kvRow("Bot Number", renderPill(botNumBg, cBg, true, botNum), iw))
	procRAMPct := 0.0
	if st.procSysMB > 0 {
		procRAMPct = float64(st.procAllocMB) / float64(st.procSysMB) * 100
	}
	procRAMBg := cEmerald
	switch {
	case procRAMPct >= 80:
		procRAMBg = cRose
	case procRAMPct >= 60:
		procRAMBg = cAmber
	}
	put(kvRow("Process RAM", renderPill(procRAMBg, cBg, true, fmt.Sprintf("%.0f%%", procRAMPct))+" "+
		kvLabel.Render(fmt.Sprintf("%d/%d MB", st.procAllocMB, st.procSysMB)), iw))
	put("  " + colorBar(procRAMPct, min(iw-4, 24)))
	put(kvRow("Goroutines", renderPill(cViolet, cBg, true, fmt.Sprintf("%d", st.goroutines)), iw))
	put(kvRow("Sessions", renderPill(cIndigo, cBg, true, fmt.Sprintf("%d active", len(m.sessions))), iw))
	put(kvRow("Thread 1", renderPill(threadPill(m.workerBusy >= 1)), iw))
	put(kvRow("Thread 2", renderPill(threadPill(m.workerBusy >= 2)), iw))
	put(kvRow("FIFO", renderPill(fifoPill(m.workerQueued)), iw))
	blank()

	// --- Cache section ---
	put(renderPill(cViolet, cBg, true, "▸ Prompt Cache"))
	hit := m.CacheHitRate()
	hitBg := cRose
	switch {
	case hit >= 50:
		hitBg = cEmerald
	case hit >= 20:
		hitBg = cAmber
	}
	put(kvRow("Cache Hit", renderPill(hitBg, cBg, true, fmt.Sprintf("%.0f%%", hit)), iw))
	put("  " + colorBar(hit, min(iw-4, 24)))
	put(kvRow("Requests", renderPill(cIndigo, cBg, true, fmt.Sprintf("%d", m.requests)), iw))
	put(kvRow("Input", renderPill(cCyan, cBg, true, formatCompact(m.promptTokens)), iw))
	put(kvRow("Output", renderPill(cEmerald, cBg, true, formatCompact(m.completionTokens)), iw))
	put(kvRow("Cached", renderPill(cViolet, cBg, true, formatCompact(m.cachedTokens)), iw))
	tpsText := "-"
	tpsBg := cRose
	if m.avgTPS > 0 {
		tpsText = fmt.Sprintf("%.1f tok/s", m.avgTPS)
		tpsBg = cEmerald
	}
	put(kvRow("Avg TPS", renderPill(tpsBg, cBg, true, tpsText), iw))

	// QR pairing card while pairing.
	if m.qrLink != "" && row+4 < ih {
		blank()
		put(renderPill(cAmber, cBg, true, "▸ Pairing"))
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
	var statusBg color.Color
	var statusLabel string
	switch m.status {
	case StatusConnected:
		statusBg, statusLabel = cEmerald, "● CONNECTED"
	case StatusPairing:
		statusBg, statusLabel = cAmber, "◌ PAIRING"
	default:
		statusBg, statusLabel = cRose, "○ DISCONNECTED"
	}
	blank()
	put(renderPill(cViolet, cBg, true, "ZENITH") + " " + renderPill(statusBg, cBg, true, statusLabel))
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
