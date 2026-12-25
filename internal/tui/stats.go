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
func colorBar(percent float64, width int) string {
	var col color.Color
	switch {
	case percent >= 80:
		col = cRose
	case percent >= 60:
		col = cAmber
	default:
		col = cEmerald
	}
	return barWithColor(percent, width, col)
}

// cacheHitColorBar renders the cache-hit bar, where high is good: vibrant
// emerald for a good hit rate, amber/rose only for low rates.
func cacheHitColorBar(percent float64, width int) string {
	var col color.Color
	switch {
	case percent >= 50:
		col = cEmerald
	case percent >= 20:
		col = cAmber
	default:
		col = cRose
	}
	return barWithColor(percent, width, col)
}

// barWithColor renders a progress bar of `width` cells in col using crisp
// block chars: '█' filled and '░' empty in cBorder.
func barWithColor(percent float64, width int, col color.Color) string {
	if width <= 0 {
		return ""
	}
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	filled := int(percent*float64(width)/100 + 0.5)
	barStyle := lipgloss.NewStyle().Foreground(col)
	dimStyle := lipgloss.NewStyle().Foreground(cBorder)
	return barStyle.Render(strings.Repeat("█", filled)) +
		dimStyle.Render(strings.Repeat("░", width-filled))
}

// formatCompactNumber renders n in compact K/M/B notation with one decimal place,
// trimming a trailing ".0" (e.g. 540, 1.2K, 15K, 2.4M, 1.1B).
func formatCompactNumber(number int64) string {
	switch {
	case number < 1_000:
		return fmt.Sprintf("%d", number)
	case number < 1_000_000:
		return trimTrailingZero(fmt.Sprintf("%.1fK", float64(number)/1_000))
	case number < 1_000_000_000:
		return trimTrailingZero(fmt.Sprintf("%.1fM", float64(number)/1_000_000))
	default:
		return trimTrailingZero(fmt.Sprintf("%.1fB", float64(number)/1_000_000_000))
	}
}

// trimTrailingZero removes a trailing ".0" from a formatted compact number.
func trimTrailingZero(value string) string {
	return strings.TrimSuffix(value, ".0")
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
	renderedValue := kvValue.Render(value)
	if available := width - lblW - 1; lipgloss.Width(renderedValue) > available {
		renderedValue = truncateStyled(renderedValue, available)
	}
	gap := width - lblW - lipgloss.Width(renderedValue)
	if gap < 1 {
		gap = 1
	}
	return fitStyled(lbl+strings.Repeat(" ", gap)+renderedValue, width)
}

// thresholdColor returns a vibrant threshold color for a percentage:
// emerald below 60%, amber at >=60%, rose at >=80%.
func thresholdColor(percent float64) color.Color {
	switch {
	case percent >= 80:
		return cRose
	case percent >= 60:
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
	upperTitle := strings.ToUpper(strings.TrimSpace(title))
	if upperTitle == "" {
		return ruleStyle.Render(strings.Repeat("─", width))
	}
	if width == 1 {
		return titleStyle.Render(ansi.Truncate(upperTitle, 1, ""))
	}
	if lipgloss.Width(upperTitle) > width-1 {
		upperTitle = ansi.Truncate(upperTitle, width-1, "")
	}
	textWidth := lipgloss.Width(upperTitle)
	ruleW := width - textWidth - 1
	if ruleW <= 0 {
		return titleStyle.Render(upperTitle)
	}
	return titleStyle.Render(upperTitle) + " " + ruleStyle.Render(strings.Repeat("─", ruleW))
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
func percentText(percent float64, col color.Color) string {
	return lipgloss.NewStyle().Foreground(col).Render(fmt.Sprintf("%.0f%%", percent))
}

// renderStats draws the right-hand System & Bot panel with host, bot,
// prompt-cache, and pairing sections.
func (model Model) renderStats(canvas *grid, x, y, width, height int) {
	innerX, innerY, innerWidth, innerHeight := canvas.panelPill(x, y, width, height, "System & Bot", cPillBg, cMuted, false)
	if innerWidth <= 0 || innerHeight <= 0 {
		return
	}
	row := 0
	put := func(line string) {
		if row >= innerHeight {
			return
		}
		canvas.put(innerX, innerY+row, fitStyled(line, innerWidth))
		row++
	}
	blank := func() {
		if row < innerHeight {
			row++
		}
	}

	statsCopy := model.stats

	// --- Host section ---
	put(coloredDivider("HOST", innerWidth, cIndigo))
	if statsCopy.hostRAMTotalMB > 0 {
		ramBg := thresholdColor(statsCopy.hostRAMPct)
		put(keyValueRow("RAM", percentText(statsCopy.hostRAMPct, ramBg)+" "+
			kvLabel.Render(fmt.Sprintf("%d/%d MB", statsCopy.hostRAMUsedMB, statsCopy.hostRAMTotalMB)), innerWidth))
		put("  " + colorBar(statsCopy.hostRAMPct, min(innerWidth-4, 24)))
	} else {
		put(keyValueRow("RAM", "n/a", innerWidth))
	}
	put(keyValueRow("Load", colored(fmt.Sprintf("%.2f %.2f %.2f", statsCopy.load1, statsCopy.load5, statsCopy.load15), cAmber), innerWidth))
	put(keyValueRow("Uptime", colored(formatDuration(statsCopy.uptime()), cCyan), innerWidth))
	blank()

	// --- Bot section ---
	put(coloredDivider("BOT", innerWidth, cEmerald))
	botNum := model.botNumber
	botNumCol := cEmerald
	if model.status != StatusConnected || botNum == "" {
		botNum = "-"
		botNumCol = cRose
	}
	put(keyValueRow("Bot Number", colored(botNum, botNumCol), innerWidth))
	procRAMPct := 0.0
	if statsCopy.procSysMB > 0 {
		procRAMPct = float64(statsCopy.procAllocMB) / float64(statsCopy.procSysMB) * 100
	}
	procRAMBg := thresholdColor(procRAMPct)
	put(keyValueRow("Process RAM", percentText(procRAMPct, procRAMBg)+" "+
		kvLabel.Render(fmt.Sprintf("%d/%d MB", statsCopy.procAllocMB, statsCopy.procSysMB)), innerWidth))
	put("  " + colorBar(procRAMPct, min(innerWidth-4, 24)))
	put(keyValueRow("Goroutines", colored(fmt.Sprintf("%d", statsCopy.goroutines), cViolet), innerWidth))
	put(keyValueRow("Sessions", colored(fmt.Sprintf("%d active", len(model.sessions)), cIndigo), innerWidth))
	put(keyValueRow("Thread 1", threadStatus(model.workerBusy >= 1), innerWidth))
	put(keyValueRow("Thread 2", threadStatus(model.workerBusy >= 2), innerWidth))
	put(keyValueRow("FIFO", queueStatus(model.workerQueued), innerWidth))
	blank()

	// --- Cache section ---
	put(coloredDivider("PROMPT CACHE", innerWidth, cAmber))
	hit := model.CacheHitRate()
	hitBg := cRose
	switch {
	case hit >= 50:
		hitBg = cEmerald
	case hit >= 20:
		hitBg = cAmber
	}
	put(keyValueRow("Cache Hit", percentText(hit, hitBg), innerWidth))
	put("  " + cacheHitColorBar(hit, min(innerWidth-4, 24)))
	put(keyValueRow("Requests", colored(fmt.Sprintf("%d", model.requests), cIndigo), innerWidth))
	put(keyValueRow("Input", colored(formatCompactNumber(model.promptTokens), cCyan), innerWidth))
	put(keyValueRow("Output", colored(formatCompactNumber(model.completionTokens), cEmerald), innerWidth))
	put(keyValueRow("Cached", colored(formatCompactNumber(model.cachedTokens), cAmber), innerWidth))
	tpsText := colored("-", cRose)
	if model.avgTPS > 0 {
		tpsText = colored(fmt.Sprintf("%.1f tok/s", model.avgTPS), cEmerald)
	}
	put(keyValueRow("Avg TPS", tpsText, innerWidth))

	// QR pairing card while pairing.
	if model.qrLink != "" && row+4 < innerHeight {
		blank()
		put(coloredDivider("PAIRING", innerWidth, cViolet))
		card := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cAmber).
			Padding(0, 1)
		cardText := dimHint.Render("Scan to link a device") + "\n" +
			hyperlink(model.qrLink, clickHereStyle.Render("[ Click Here ]"))
		lines := strings.Split(card.Render(cardText), "\n")
		for _, lineText := range lines {
			if row >= innerHeight {
				break
			}
			// Keep the card strictly inside the panel inner width, then
			// center it horizontally.
			if lipgloss.Width(lineText) > innerWidth {
				lineText = fitStyled(lineText, innerWidth)
			}
			contentWidth := lipgloss.Width(lineText)
			contentX := innerX + max(0, (innerWidth-contentWidth)/2)
			canvas.put(contentX, innerY+row, lineText)
			row++
		}
	}
}

// formatDuration renders d as HH:MM:SS.
func formatDuration(duration time.Duration) string {
	if duration < 0 {
		duration = 0
	}
	total := int(duration.Seconds())
	height := total / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60
	return fmt.Sprintf("%02d:%02d:%02d", height, minutes, seconds)
}
