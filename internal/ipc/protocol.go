// Package ipc carries events and RPC calls between the background server
// process and the TUI frontend process over a local Unix domain socket.
package ipc

import (
	"encoding/json"
	"time"

	"zenith-tui/internal/tui"
)

// Event is the JSON wire representation of a TUI event.
type Event struct {
	Type string `json:"type"`

	// Log / chat / status fields.
	Level     string    `json:"level,omitempty"`
	Message   string    `json:"message,omitempty"`
	At        time.Time `json:"at,omitempty"`
	Link      string    `json:"link,omitempty"`
	Status    int       `json:"status,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	BotNumber string    `json:"bot_number,omitempty"`
	Code      string    `json:"code,omitempty"`
	User      string    `json:"user,omitempty"`
	Role      string    `json:"role,omitempty"`
	Content   string    `json:"content,omitempty"`
	Timestamp time.Time `json:"timestamp,omitempty"`

	// Metrics fields.
	Requests         int64   `json:"requests,omitempty"`
	CachedTokens     int64   `json:"cached_tokens,omitempty"`
	PromptTokens     int64   `json:"prompt_tokens,omitempty"`
	CompletionTokens int64   `json:"completion_tokens,omitempty"`
	AvgTPS           float64 `json:"avg_tps,omitempty"`

	// Worker status fields.
	Busy   int `json:"busy,omitempty"`
	Queued int `json:"queued,omitempty"`

	// AI Raw fields.
	Direction string `json:"direction,omitempty"`
	Model     string `json:"model,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Payload   string `json:"payload,omitempty"`
}

// wireMessage is one JSON-lines frame exchanged on the IPC socket. Requests
// and responses share ID; server-pushed events carry Event.
type wireMessage struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	Event  *Event          `json:"event,omitempty"`
}

// FromTUI converts a local TUI event into its wire form.
func FromTUI(event tui.Event) (Event, bool) {
	switch typedEvent := event.(type) {
	case tui.QRCodeEvent:
		return Event{Type: "qr", Code: typedEvent.Code}, true
	case tui.StatusEvent:
		return Event{
			Type:      "status",
			Status:    int(typedEvent.Status),
			Detail:    typedEvent.Detail,
			BotNumber: typedEvent.BotNumber,
		}, true
	case tui.ChatEvent:
		return Event{
			Type:      "chat",
			User:      typedEvent.User,
			Role:      typedEvent.Role,
			Content:   typedEvent.Content,
			Timestamp: typedEvent.Timestamp,
		}, true
	case tui.LogEvent:
		return Event{
			Type:    "log",
			Level:   typedEvent.Level,
			Message: typedEvent.Message,
			At:      typedEvent.At,
			Link:    typedEvent.Link,
		}, true
	case tui.CacheMetricsEvent:
		return Event{
			Type:             "metrics",
			Requests:         typedEvent.Requests,
			CachedTokens:     typedEvent.CachedTokens,
			PromptTokens:     typedEvent.PromptTokens,
			CompletionTokens: typedEvent.CompletionTokens,
			AvgTPS:           typedEvent.AvgTPS,
		}, true
	case tui.WorkerStatusEvent:
		return Event{Type: "worker", Busy: typedEvent.Busy, Queued: typedEvent.Queued}, true
	case tui.AIRawEvent:
		return Event{
			Type:      "airaw",
			At:        typedEvent.At,
			User:      typedEvent.User,
			Direction: typedEvent.Direction,
			Model:     typedEvent.Model,
			Summary:   typedEvent.Summary,
			Payload:   typedEvent.Payload,
		}, true
	default:
		return Event{}, false
	}
}

// ToTUI converts a wire event back into a local TUI event.
func (event Event) ToTUI() (tui.Event, bool) {
	switch event.Type {
	case "qr":
		return tui.QRCodeEvent{Code: event.Code}, true
	case "status":
		return tui.StatusEvent{
			Status:    tui.Status(event.Status),
			Detail:    event.Detail,
			BotNumber: event.BotNumber,
		}, true
	case "chat":
		return tui.ChatEvent{
			User:      event.User,
			Role:      event.Role,
			Content:   event.Content,
			Timestamp: event.Timestamp,
		}, true
	case "log":
		return tui.LogEvent{
			Level:   event.Level,
			Message: event.Message,
			At:      event.At,
			Link:    event.Link,
		}, true
	case "metrics":
		return tui.CacheMetricsEvent{
			Requests:         event.Requests,
			CachedTokens:     event.CachedTokens,
			PromptTokens:     event.PromptTokens,
			CompletionTokens: event.CompletionTokens,
			AvgTPS:           event.AvgTPS,
		}, true
	case "worker":
		return tui.WorkerStatusEvent{Busy: event.Busy, Queued: event.Queued}, true
	case "airaw":
		return tui.AIRawEvent{
			At:        event.At,
			User:      event.User,
			Direction: event.Direction,
			Model:     event.Model,
			Summary:   event.Summary,
			Payload:   event.Payload,
		}, true
	default:
		return nil, false
	}
}
