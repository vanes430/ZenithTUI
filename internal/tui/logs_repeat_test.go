package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestLogCoalescingConsecutiveDuplicates(t *testing.T) {
	m := NewModel(nil, 10)
	t0 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	m.apply(LogEvent{Level: "info", Message: "aaaa", At: t0})
	if len(m.logs) != 1 || m.logs[0].Repeat != 0 {
		t.Fatalf("first log: len=%d repeat=%d, want 1/0", len(m.logs), m.logs[0].Repeat)
	}

	m.apply(LogEvent{Level: "info", Message: "aaaa", At: t0.Add(time.Second)})
	if len(m.logs) != 1 || m.logs[0].Repeat != 2 {
		t.Fatalf("second duplicate: len=%d repeat=%d, want 1/2 (x2)", len(m.logs), m.logs[0].Repeat)
	}
	if !m.logs[0].At.Equal(t0.Add(time.Second)) {
		t.Fatalf("At not updated on coalesce: %v", m.logs[0].At)
	}

	m.apply(LogEvent{Level: "info", Message: "aaaa", At: t0.Add(2 * time.Second)})
	if len(m.logs) != 1 || m.logs[0].Repeat != 3 {
		t.Fatalf("third duplicate: len=%d repeat=%d, want 1/3 (x3)", len(m.logs), m.logs[0].Repeat)
	}
	if !m.logs[0].At.Equal(t0.Add(2 * time.Second)) {
		t.Fatalf("At not updated on second coalesce: %v", m.logs[0].At)
	}

	// Repeat counter visible in collapsed and expanded rendering.
	line, _, _ := collapsedLogLine(m.logs[0], 80)
	if got := ansi.Strip(line); !strings.Contains(got, "aaaa x3") {
		t.Fatalf("collapsed line %q missing x3 suffix", got)
	}
	expanded, _, _ := m.expandedLogLayout(m.logs[0], 80)
	if got := ansi.Strip(strings.Join(expanded, "\n")); !strings.Contains(got, "aaaa x3") || !strings.Contains(got, "[collapse]") {
		t.Fatalf("expanded lines %q missing x3/[collapse]", got)
	}

	// A different message resets the count; the old entry keeps x3.
	m.apply(LogEvent{Level: "info", Message: "bbbb", At: t0.Add(3 * time.Second)})
	if len(m.logs) != 2 || m.logs[0].Repeat != 3 || m.logs[1].Repeat != 0 {
		t.Fatalf("after different message: len=%d repeats=%d/%d, want 2/3/0",
			len(m.logs), m.logs[0].Repeat, m.logs[1].Repeat)
	}
	m.apply(LogEvent{Level: "info", Message: "bbbb", At: t0.Add(4 * time.Second)})
	if len(m.logs) != 2 || m.logs[1].Repeat != 2 {
		t.Fatalf("bbbb duplicate: len=%d repeat=%d, want 2/2 (x2)", len(m.logs), m.logs[1].Repeat)
	}

	// Non-consecutive "aaaa" starts fresh instead of reviving the x3 entry.
	m.apply(LogEvent{Level: "info", Message: "aaaa", At: t0.Add(5 * time.Second)})
	if len(m.logs) != 3 || m.logs[2].Repeat != 0 {
		t.Fatalf("non-consecutive aaaa: len=%d repeat=%d, want 3/0", len(m.logs), m.logs[2].Repeat)
	}

	// Chat levels are exempt: repeated "ok" still shows separately.
	m.apply(LogEvent{Level: "in", Message: "user: ok", At: t0.Add(6 * time.Second)})
	m.apply(LogEvent{Level: "in", Message: "user: ok", At: t0.Add(7 * time.Second)})
	if len(m.logs) != 5 || m.logs[3].Repeat != 0 || m.logs[4].Repeat != 0 {
		t.Fatalf("in logs must not coalesce: len=%d repeats=%d/%d, want 5/0/0",
			len(m.logs), m.logs[3].Repeat, m.logs[4].Repeat)
	}

	// Long collapsed lines keep the suffix alongside [expand].
	long := LogEvent{Level: "info", Message: strings.Repeat("a", 100), At: t0, Repeat: 3}
	line, badgeCol, badgeW := collapsedLogLine(long, 40)
	got := ansi.Strip(line)
	if !strings.Contains(got, "x3") || !strings.Contains(got, "[expand]") {
		t.Fatalf("long collapsed line %q missing x3/[expand]", got)
	}
	if badgeCol < 0 || badgeW <= 0 || lipgloss.Width(line) > 40 {
		t.Fatalf("long collapsed hitbox/width: col=%d w=%d visible=%d, want col>=0 w>0 visible<=40",
			badgeCol, badgeW, lipgloss.Width(line))
	}
}
