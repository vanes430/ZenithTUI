// Package wa wires the whatsmeow WhatsApp client to the AI client and the TUI
// event sink. All logging and pairing state goes to the TUI channel — nothing
// is written to stdout/stderr.
package wa

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	_ "modernc.org/sqlite"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/history"
	"zenith-tui/internal/tui"
)

// aiClient is the subset of *ai.Client used by the WhatsApp handler.
type aiClient interface {
	Reply(ctx context.Context, userID, memory string, hist []history.Message) (*ai.Result, error)
	Compact(ctx context.Context, existingMemory string, older []history.Message) (string, error)
	EstimateContextTokens(memory string, hist []history.Message) int
}

// mediaClient is the subset of *ai.MediaClient used for image analysis.
type mediaClient interface {
	AnalyzeImage(ctx context.Context, data []byte, mimeType, caption string) (string, error)
}

// Client owns the whatsmeow connection and per-user message processing.
type Client struct {
	debounce  time.Duration
	whitelist map[string]struct{}
	ai        aiClient
	media     mediaClient
	hist      *history.Store
	sink      tui.EventChannel
	cli       *whatsmeow.Client
	container *sqlstore.Container
	closeOnce sync.Once
	closeErr  error

	// metricsMu guards the cumulative cache counters emitted to the TUI.
	metricsMu        sync.Mutex
	requests         int64
	cachedTokens     int64
	promptTokens     int64
	completionTokens int64
	totalAIDuration  time.Duration
	tpsSamples       []tpsSample
	metricsDirty     bool
	metricsPath      string

	mu      sync.Mutex
	pending map[string]*pendingUser

	// aiSem bounds concurrent AI requests globally (max 2).
	aiSem chan struct{}

	// queueMu guards userQueues, the strict per-user FIFO chains, and
	// activeWorkers, the number of workers currently holding an aiSem slot.
	queueMu       sync.Mutex
	userQueues    map[string]*userQueue
	activeWorkers int

	// reconnectMu serializes Reconnect() calls and guards runCtx, the
	// context Run() was started with (reused for reconnect attempts).
	reconnectMu sync.Mutex
	runCtx      context.Context

	// groupNameMu guards groupNames, the cached group JID -> display name map.
	groupNameMu sync.Mutex
	groupNames  map[string]string

	// Token-based history compaction settings (0 disables compaction).
	compactThreshold int
	compactKeep      int

	// groupWhitelistMu guards whitelist, groupWhitelist, whitelistEnabled and
	// whitelistPath.
	groupWhitelistMu sync.Mutex
	groupWhitelist   map[string]struct{}
	whitelistEnabled bool
	whitelistPath    string

	// memberLabelsMu guards memberLabels (group digits -> user digits -> label)
	// and memberLabelsPath.
	memberLabelsMu   sync.Mutex
	memberLabels     map[string]map[string]string
	memberLabelsPath string

	// reminderMu guards reminders, remindersPath and reminderSeq.
	reminderMu    sync.Mutex
	reminders     []reminder
	remindersPath string
	reminderSeq   int64

	// sandboxMu guards sandboxMaxMBValue and sandboxTempTTLHoursValue
	// (0 means the 10 MB / 24h defaults).
	sandboxMu                sync.Mutex
	sandboxMaxMBValue        int
	sandboxTempTTLHoursValue int

	// mediaMu guards pendingMedia and mediaSeq (on-demand downloadable
	// incoming media, keyed by short ID; see media_store.go).
	mediaMu      sync.Mutex
	pendingMedia map[string]pendingMedia
	mediaSeq     uint64

	// toolStatsMu guards toolStats, the per-user runtime tool counters
	// (in-memory only; see UserToolStats). Keys are history keys —
	// the same identifier passed as userID to processUser and to
	// UserToolStats, before history sanitization.
	toolStatsMu sync.Mutex
	toolStats   map[string]toolStat

	// userNames is the O(1) PushName cache (user digits -> trimmed PushName)
	// persisted to data/user_names.json; see user_names.go.
	userNames *UserNames
}

// NewClient creates a WhatsApp client. dbPath is the SQLite file backing the
// whatsmeow device store; its parent directory is created if needed.
func NewClient(ctx context.Context, dbPath string, debounceMS int, aiClient aiClient, hist *history.Store, sink tui.EventChannel) (*Client, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("wa: create db dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)", dbPath)
	container, err := sqlstore.New(ctx, "sqlite", dsn, newSinkLogger(sink))
	if err != nil {
		return nil, fmt.Errorf("wa: open device store: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = container.Close()
		return nil, fmt.Errorf("wa: get device: %w", err)
	}
	cli := whatsmeow.NewClient(device, newSinkLogger(sink))
	c := &Client{
		debounce:         time.Duration(debounceMS) * time.Millisecond,
		ai:               aiClient,
		hist:             hist,
		sink:             sink,
		cli:              cli,
		container:        container,
		pending:          make(map[string]*pendingUser),
		toolStats:        make(map[string]toolStat),
		remindersPath:    filepath.Join("data", "reminders.json"),
		aiSem:            make(chan struct{}, 2),
		userQueues:       make(map[string]*userQueue),
		memberLabels:     make(map[string]map[string]string),
		memberLabelsPath: filepath.Join("data", "member_labels.json"),
		userNames:        NewUserNames(filepath.Join("data", "user_names.json")),
	}
	c.userNames.SetErrorHandler(func(err error) {
		sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: save user names: %v", err), At: time.Now()})
	})
	if err := c.loadMemberLabels(); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = container.Close()
		return nil, fmt.Errorf("wa: load member labels: %w", err)
	}
	if err := c.userNames.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = container.Close()
		return nil, fmt.Errorf("wa: load user names: %w", err)
	}
	if err := c.loadReminders(); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = container.Close()
		return nil, fmt.Errorf("wa: load reminders: %w", err)
	}
	if err := c.loadMetrics(); err != nil {
		sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: load metrics: %v", err), At: time.Now()})
	}
	c.emitMetrics()
	return c, nil
}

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

// toolStat is one user's runtime tool counters for the Manage tab breakdown.
type toolStat struct {
	calls   int
	outputs int
}

// recordToolCall increments the runtime counters for userID after one tool
// execution finishes: calls always grows, and outputs grows when the tool
// produced output (non-blank result that is not an "error: ..." failure).
func (c *Client) recordToolCall(userID, result string) {
	if c == nil || userID == "" {
		return
	}
	c.toolStatsMu.Lock()
	defer c.toolStatsMu.Unlock()
	if c.toolStats == nil {
		c.toolStats = make(map[string]toolStat)
	}
	st := c.toolStats[userID]
	st.calls++
	if r := strings.TrimSpace(result); r != "" && !strings.HasPrefix(r, "error:") && !strings.HasPrefix(r, "error: ") {
		st.outputs++
	}
	c.toolStats[userID] = st
}

// UserToolStats returns the runtime tool call/output counters for userID,
// or (0, 0) when the user has no recorded tool executions.
func (c *Client) UserToolStats(userID string) (calls, outputs int) {
	if c == nil || userID == "" {
		return 0, 0
	}
	c.toolStatsMu.Lock()
	defer c.toolStatsMu.Unlock()
	st := c.toolStats[userID]
	return st.calls, st.outputs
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
