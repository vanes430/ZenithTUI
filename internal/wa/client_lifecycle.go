package wa

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"zenith-tui/internal/tui"
)

// Run connects (pairing via QR if needed) and serves events until requestContext is
// cancelled. It blocks; call it in a goroutine.
func (client *Client) Run(requestContext context.Context) error {
	client.reconnectMu.Lock()
	client.runCtx = requestContext
	client.reconnectMu.Unlock()

	go client.runReminderScheduler(requestContext)
	go client.runSandboxCleanup(requestContext)
	go client.runMetricsSaver(requestContext)

	client.cli.AddEventHandler(client.handleEvent)

	if client.cli.Store.ID == nil {
		// Not paired yet: emit QR codes as they rotate.
		qrChan, err := client.cli.GetQRChannel(requestContext)
		if err != nil {
			return fmt.Errorf("wa: qr channel: %w", err)
		}
		go func() {
			for item := range qrChan {
				if item.Event == whatsmeow.QRChannelEventCode {
					client.sink.Emit(tui.QRCodeEvent{Code: item.Code})
				}
			}
		}()
	}

	if err := client.cli.Connect(); err != nil {
		return fmt.Errorf("wa: connect: %w", err)
	}
	<-requestContext.Done()
	// Mark the disconnect as expected so whatsmeow does not auto-reconnect
	// while we are shutting down.
	client.cli.Disconnect()
	return nil
}

// botNumber returns the logged-in WhatsApp account's phone number (the JID
// user part), or "" when no device is paired.
func (client *Client) botNumber() string {
	if client.cli != nil && client.cli.Store != nil && client.cli.Store.ID != nil {
		return client.cli.Store.ID.User
	}
	return ""
}

// SetMediaClient configures the optional media mini-agent used to analyze
// images and stickers.
func (client *Client) SetMediaClient(m mediaClient) {
	client.media = m
}

// Close disconnects the WhatsApp client and closes the device store. It is
// safe to call more than once.
func (client *Client) Close() error {
	_ = client.saveMetricsIfDirty()
	if client.userNames != nil {
		_ = client.userNames.Flush()
	}
	client.closeOnce.Do(func() {
		if client.cli != nil {
			client.cli.Disconnect()
		}
		if client.container != nil {
			client.closeErr = client.container.Close()
		}
	})
	return client.closeErr
}

// SetCompaction configures automatic history compaction: once a reply reports
// compactThreshold or more prompt tokens, older turns are summarized into the
// user's memory while the most recent compactKeep estimated tokens remain.
func (client *Client) SetCompaction(thresholdTokens, keepTokens int) {
	client.compactThreshold = thresholdTokens
	client.compactKeep = keepTokens
}

// SetMaxReplyTokens configures the outgoing long-reply guard: chat text
// estimated over limit tokens is truncated at the WhatsApp send layer
// (and, for final AI replies, regenerated concisely first — see
// internal/ai reply guard). A limit <= 0 falls back to
// ai.DefaultMaxReplyTokens.
func (client *Client) SetMaxReplyTokens(limit int) {
	client.maxReplyTokens = limit
}

// Disconnect safely disconnects WhatsApp (when connected) and reports the
// disconnected state to the TUI. It does not stop the TUI or the process.
// Calls are serialized with Reconnect; if the client was never started (no
// run context) it is a no-op.
func (client *Client) Disconnect() {
	client.reconnectMu.Lock()
	defer client.reconnectMu.Unlock()

	requestContext := client.runCtx
	if requestContext == nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa disconnect ignored: client not running"})
		return
	}
	if requestContext.Err() != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa disconnect ignored: client shutting down"})
		return
	}

	if client.cli.IsConnected() {
		client.cli.Disconnect()
	}
	client.sink.Emit(tui.LogEvent{Level: "info", Message: "whatsapp disconnect requested"})
	client.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "disconnected", BotNumber: client.botNumber()})
}

// Reconnect safely disconnects (when connected) and connects again, re-entering
// QR pairing flow if the device is not logged in. Calls are serialized; if the
// client was never started (no run context) it is a no-op.
func (client *Client) Reconnect() {
	client.reconnectMu.Lock()
	defer client.reconnectMu.Unlock()

	requestContext := client.runCtx
	if requestContext == nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa reconnect ignored: client not running"})
		return
	}
	if requestContext.Err() != nil {
		client.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa reconnect ignored: client shutting down"})
		return
	}

	client.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "reconnecting", BotNumber: client.botNumber()})
	client.sink.Emit(tui.LogEvent{Level: "info", Message: "whatsapp reconnect requested"})

	// expectDisconnect marks the teardown as manual so whatsmeow's
	// auto-reconnect doesn't race our explicit reconnect.
	client.cli.Disconnect()

	if !client.cli.IsLoggedIn() {
		qrChan, err := client.cli.GetQRChannel(requestContext)
		if err != nil {
			client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa reconnect qr channel: %v", err)})
			return
		}
		go func() {
			for item := range qrChan {
				if item.Event == whatsmeow.QRChannelEventCode {
					client.sink.Emit(tui.QRCodeEvent{Code: item.Code})
				}
			}
		}()
	}

	if err := client.cli.Connect(); err != nil {
		client.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa reconnect connect: %v", err)})
	}
}

// handleEvent dispatches whatsmeow events to the TUI sink and message
// pipeline. Runs on whatsmeow's event goroutine; must not block.
func (client *Client) handleEvent(event any) {
	switch e := event.(type) {
	case *events.Connected:
		client.sink.Emit(tui.StatusEvent{Status: tui.StatusConnected, Detail: "connected", BotNumber: client.botNumber()})
		go func() {
			if client.cli == nil || client.cli.Store == nil || client.cli.Store.PushName == "" {
				return
			}
			client.reconnectMu.Lock()
			requestContext := client.runCtx
			client.reconnectMu.Unlock()
			if requestContext == nil {
				requestContext = context.Background()
			}
			if err := client.cli.SendPresence(requestContext, types.PresenceAvailable); err != nil && requestContext.Err() == nil {
				client.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("send presence: %v", err), At: time.Now()})
			}
		}()
	case *events.Disconnected:
		client.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "disconnected", BotNumber: client.botNumber()})
	case *events.LoggedOut:
		client.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "logged out"})
	case *events.PairError:
		client.sink.Emit(tui.LogEvent{Level: "error", Message: "pair error: " + e.Error.Error()})
	case *events.Message:
		client.handleMessage(e)
	case *events.HistorySync:
		if e.Data == nil {
			break
		}
		updates := make(map[string]map[string]string)
		for _, conv := range e.Data.GetConversations() {
			if conv == nil {
				continue
			}
			group := conv.GetID()
			if group == "" {
				continue
			}
			for _, participant := range conv.GetParticipant() {
				if participant == nil {
					continue
				}
				if label := participant.GetMemberLabel().GetLabel(); label != "" {
					if updates[group] == nil {
						updates[group] = make(map[string]string)
					}
					updates[group][participant.GetUserJID()] = label
				}
			}
		}
		client.setMemberLabelsBatch(updates)
	}
}
