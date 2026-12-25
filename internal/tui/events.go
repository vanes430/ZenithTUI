package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// Status is the WhatsApp connection state shown in the dashboard.
type Status int

const (
	StatusPairing Status = iota
	StatusConnected
	StatusDisconnected
)

// String returns the human-readable status label.
func (status Status) String() string {
	switch status {
	case StatusPairing:
		return "Pairing"
	case StatusConnected:
		return "Connected"
	default:
		return "Disconnected"
	}
}

// ExitAction tells main() how to exit after the TUI program returns.
type ExitAction int

const (
	// ExitQuit means the user quit normally; main exits 0.
	ExitQuit ExitAction = iota
	// ExitRestart means the user asked for a restart; main exits 42 and
	// start.sh loops the binary.
	ExitRestart
)

// Event is anything pushed into the TUI event channel by background
// goroutines. Model fields are updated in Update(); rendering happens in
// View().
type Event interface{ isEvent() }

// EventChannel is the buffered channel background goroutines (WhatsApp,
// AI, loggers) push events into. The model drains it via WaitForEvent.
type EventChannel chan Event

// NewEventChannel creates the shared event channel.
func NewEventChannel(buffer int) EventChannel { return make(EventChannel, buffer) }

// Emit is a non-blocking send; drops the event if the buffer is full rather
// than stalling the producer.
func (channel EventChannel) Emit(event Event) {
	select {
	case channel <- event:
	default:
	}
}

// QRCodeEvent carries a WhatsApp pairing QR string.
type QRCodeEvent struct{ Code string }

// StatusEvent reports a WhatsApp connection status change.
type StatusEvent struct {
	Status    Status
	Detail    string
	BotNumber string
}

// ChatEvent records one chat turn (user or assistant) in the recent-sessions
// panel.
type ChatEvent struct {
	User      string
	Role      string // "user" | "assistant"
	Content   string
	Timestamp time.Time
}

// CacheMetricsEvent carries cumulative prompt-cache counters.
type CacheMetricsEvent struct {
	Requests         int64
	CachedTokens     int64
	PromptTokens     int64
	CompletionTokens int64
	AvgTPS           float64
}

// LogEvent appends a line to the bounded log feed.
type LogEvent struct {
	ID      int
	Level   string
	Message string
	At      time.Time
	Link    string // optional URL rendered as an OSC 8 link button
	// Repeat is the consecutive-duplicate count set by the model when
	// identical Level+Message entries are coalesced: 0 or 1 means a single
	// occurrence, >= 2 means the entry occurred that many times in a row.
	Repeat int
}

// WorkerStatusEvent reports active AI workers and total FIFO queue depth.
type WorkerStatusEvent struct {
	Busy   int
	Queued int
}

// AIRawEvent carries one raw AI request ("REQ") or response ("RES") for the
// AI Raw tab watcher. Payload holds pretty-printed JSON or raw
// request/response text.
type AIRawEvent struct {
	At        time.Time
	User      string // displayUser / userID
	Direction string // "REQ" | "RES"
	Model     string
	Summary   string // short 1-line summary, e.g. "4 msgs" or "120ms · 450 in / 82 out"
	Payload   string
}

// tickMsg is the internal 1-second refresh tick.
type tickMsg time.Time

// compactResultMsg carries the outcome of an asynchronous compact command.
type compactResultMsg struct {
	target string
	out    string
	err    error
}

func (QRCodeEvent) isEvent()       {}
func (StatusEvent) isEvent()       {}
func (ChatEvent) isEvent()         {}
func (CacheMetricsEvent) isEvent() {}
func (LogEvent) isEvent()          {}
func (WorkerStatusEvent) isEvent() {}
func (AIRawEvent) isEvent()        {}

// tickEvery returns a tea.Cmd that ticks once after d and emits tickMsg.
func tickEvery(duration time.Duration) tea.Cmd {
	return tea.Tick(duration, func(now time.Time) tea.Msg { return tickMsg(now) })
}

// WaitForEvent blocks until an Event arrives on ch. Used as a tea.Cmd.
func WaitForEvent(eventStream <-chan Event) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-eventStream
		if !ok {
			return nil
		}
		return event
	}
}
