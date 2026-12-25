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

// Run connects (pairing via QR if needed) and serves events until ctx is
// cancelled. It blocks; call it in a goroutine.
func (c *Client) Run(ctx context.Context) error {
	c.reconnectMu.Lock()
	c.runCtx = ctx
	c.reconnectMu.Unlock()

	go c.runReminderScheduler(ctx)
	go c.runSandboxCleanup(ctx)
	go c.runMetricsSaver(ctx)

	c.cli.AddEventHandler(c.handleEvent)

	if c.cli.Store.ID == nil {
		// Not paired yet: emit QR codes as they rotate.
		qrChan, err := c.cli.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("wa: qr channel: %w", err)
		}
		go func() {
			for item := range qrChan {
				if item.Event == whatsmeow.QRChannelEventCode {
					c.sink.Emit(tui.QRCodeEvent{Code: item.Code})
				}
			}
		}()
	}

	if err := c.cli.Connect(); err != nil {
		return fmt.Errorf("wa: connect: %w", err)
	}
	<-ctx.Done()
	// Mark the disconnect as expected so whatsmeow does not auto-reconnect
	// while we are shutting down.
	c.cli.Disconnect()
	return nil
}

// botNumber returns the logged-in WhatsApp account's phone number (the JID
// user part), or "" when no device is paired.
func (c *Client) botNumber() string {
	if c.cli != nil && c.cli.Store != nil && c.cli.Store.ID != nil {
		return c.cli.Store.ID.User
	}
	return ""
}

// SetMediaClient configures the optional media mini-agent used to analyze
// images and stickers.
func (c *Client) SetMediaClient(m mediaClient) {
	c.media = m
}

// Close disconnects the WhatsApp client and closes the device store. It is
// safe to call more than once.
func (c *Client) Close() error {
	_ = c.saveMetricsIfDirty()
	if c.userNames != nil {
		_ = c.userNames.Flush()
	}
	c.closeOnce.Do(func() {
		if c.cli != nil {
			c.cli.Disconnect()
		}
		if c.container != nil {
			c.closeErr = c.container.Close()
		}
	})
	return c.closeErr
}

// SetCompaction configures automatic history compaction: once a reply reports
// compactThreshold or more prompt tokens, older turns are summarized into the
// user's memory while the most recent compactKeep estimated tokens remain.
func (c *Client) SetCompaction(thresholdTokens, keepTokens int) {
	c.compactThreshold = thresholdTokens
	c.compactKeep = keepTokens
}

// Disconnect safely disconnects WhatsApp (when connected) and reports the
// disconnected state to the TUI. It does not stop the TUI or the process.
// Calls are serialized with Reconnect; if the client was never started (no
// run context) it is a no-op.
func (c *Client) Disconnect() {
	c.reconnectMu.Lock()
	defer c.reconnectMu.Unlock()

	ctx := c.runCtx
	if ctx == nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa disconnect ignored: client not running"})
		return
	}
	if ctx.Err() != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa disconnect ignored: client shutting down"})
		return
	}

	if c.cli.IsConnected() {
		c.cli.Disconnect()
	}
	c.sink.Emit(tui.LogEvent{Level: "info", Message: "whatsapp disconnect requested"})
	c.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "disconnected", BotNumber: c.botNumber()})
}

// Reconnect safely disconnects (when connected) and connects again, re-entering
// QR pairing flow if the device is not logged in. Calls are serialized; if the
// client was never started (no run context) it is a no-op.
func (c *Client) Reconnect() {
	c.reconnectMu.Lock()
	defer c.reconnectMu.Unlock()

	ctx := c.runCtx
	if ctx == nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa reconnect ignored: client not running"})
		return
	}
	if ctx.Err() != nil {
		c.sink.Emit(tui.LogEvent{Level: "warn", Message: "wa reconnect ignored: client shutting down"})
		return
	}

	c.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "reconnecting", BotNumber: c.botNumber()})
	c.sink.Emit(tui.LogEvent{Level: "info", Message: "whatsapp reconnect requested"})

	// expectDisconnect marks the teardown as manual so whatsmeow's
	// auto-reconnect doesn't race our explicit reconnect.
	c.cli.Disconnect()

	if !c.cli.IsLoggedIn() {
		qrChan, err := c.cli.GetQRChannel(ctx)
		if err != nil {
			c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa reconnect qr channel: %v", err)})
			return
		}
		go func() {
			for item := range qrChan {
				if item.Event == whatsmeow.QRChannelEventCode {
					c.sink.Emit(tui.QRCodeEvent{Code: item.Code})
				}
			}
		}()
	}

	if err := c.cli.Connect(); err != nil {
		c.sink.Emit(tui.LogEvent{Level: "error", Message: fmt.Sprintf("wa reconnect connect: %v", err)})
	}
}

// handleEvent dispatches whatsmeow events to the TUI sink and message
// pipeline. Runs on whatsmeow's event goroutine; must not block.
func (c *Client) handleEvent(evt any) {
	switch e := evt.(type) {
	case *events.Connected:
		c.sink.Emit(tui.StatusEvent{Status: tui.StatusConnected, Detail: "connected", BotNumber: c.botNumber()})
		go func() {
			if c.cli == nil || c.cli.Store == nil || c.cli.Store.PushName == "" {
				return
			}
			c.reconnectMu.Lock()
			ctx := c.runCtx
			c.reconnectMu.Unlock()
			if ctx == nil {
				ctx = context.Background()
			}
			if err := c.cli.SendPresence(ctx, types.PresenceAvailable); err != nil && ctx.Err() == nil {
				c.sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("send presence: %v", err), At: time.Now()})
			}
		}()
	case *events.Disconnected:
		c.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "disconnected", BotNumber: c.botNumber()})
	case *events.LoggedOut:
		c.sink.Emit(tui.StatusEvent{Status: tui.StatusDisconnected, Detail: "logged out"})
	case *events.PairError:
		c.sink.Emit(tui.LogEvent{Level: "error", Message: "pair error: " + e.Error.Error()})
	case *events.Message:
		c.handleMessage(e)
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
			for _, p := range conv.GetParticipant() {
				if p == nil {
					continue
				}
				if label := p.GetMemberLabel().GetLabel(); label != "" {
					if updates[group] == nil {
						updates[group] = make(map[string]string)
					}
					updates[group][p.GetUserJID()] = label
				}
			}
		}
		c.setMemberLabelsBatch(updates)
	}
}
