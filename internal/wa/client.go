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
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	_ "modernc.org/sqlite"

	"zenith-tui/internal/ai"
	"zenith-tui/internal/history"
	"zenith-tui/internal/logfile"
	"zenith-tui/internal/tui"
)

// aiClient is the subset of *ai.Client used by the WhatsApp handler.
type aiClient interface {
	Reply(requestContext context.Context, userID, memory string, historyMessages []history.Message) (*ai.Result, error)
	Compact(requestContext context.Context, existingMemory string, older []history.Message) (string, error)
	EstimateContextTokens(memory string, historyMessages []history.Message) int
	CacheKey(userID string) string
}

// mediaClient is the subset of *ai.MediaClient used for image analysis.
type mediaClient interface {
	AnalyzeImage(requestContext context.Context, data []byte, mimeType, caption string) (string, error)
}

// Client owns the whatsmeow connection and per-user message processing.
type Client struct {
	debounce     time.Duration
	whitelist    map[string]struct{}
	ai           aiClient
	media        mediaClient
	historyStore *history.Store
	sink         tui.EventChannel
	cli          *whatsmeow.Client
	container    *sqlstore.Container
	closeOnce    sync.Once
	closeErr     error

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

	// maxReplyTokens caps outgoing WhatsApp text via the long-reply guard
	// (0 falls back to ai.DefaultMaxReplyTokens).
	maxReplyTokens int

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

	// groupNotesMu serializes reads/writes of per-group shared notes stored
	// as markdown files under groupNotesDir (data/group_notes/<group>.md).
	groupNotesMu  sync.Mutex
	groupNotesDir string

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

	// userNames is the O(1) PushName cache (user digits -> trimmed PushName)
	// persisted to data/user_names.json; see user_names.go.
	userNames *UserNames
}

// NewClient creates a WhatsApp client. dbPath is the SQLite file backing the
// whatsmeow device store; its parent directory is created if needed.
func NewClient(requestContext context.Context, dbPath string, debounceMS int, aiClient aiClient, historyStore *history.Store, sink tui.EventChannel, fileLog *logfile.Writer) (*Client, error) {
	installSignalLogger(sink, fileLog)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("wa: create db dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)", dbPath)
	container, err := sqlstore.New(requestContext, "sqlite", dsn, newSinkLogger(sink, fileLog))
	if err != nil {
		return nil, fmt.Errorf("wa: open device store: %w", err)
	}
	device, err := container.GetFirstDevice(requestContext)
	if err != nil {
		_ = container.Close()
		return nil, fmt.Errorf("wa: get device: %w", err)
	}
	cli := whatsmeow.NewClient(device, newSinkLogger(sink, fileLog))
	client := &Client{
		debounce:         time.Duration(debounceMS) * time.Millisecond,
		ai:               aiClient,
		historyStore:     historyStore,
		sink:             sink,
		cli:              cli,
		container:        container,
		pending:          make(map[string]*pendingUser),
		remindersPath:    filepath.Join("data", "reminders.json"),
		aiSem:            make(chan struct{}, 2),
		userQueues:       make(map[string]*userQueue),
		memberLabels:     make(map[string]map[string]string),
		memberLabelsPath: filepath.Join("data", "member_labels.json"),
		groupNotesDir:    filepath.Join("data", "group_notes"),
		userNames:        NewUserNames(filepath.Join("data", "user_names.json")),
	}
	client.userNames.SetErrorHandler(func(err error) {
		sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: save user names: %v", err), At: time.Now()})
	})
	if err := client.loadMemberLabels(); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = container.Close()
		return nil, fmt.Errorf("wa: load member labels: %w", err)
	}
	if err := client.userNames.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = container.Close()
		return nil, fmt.Errorf("wa: load user names: %w", err)
	}
	if err := client.loadReminders(); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = container.Close()
		return nil, fmt.Errorf("wa: load reminders: %w", err)
	}
	if err := client.loadMetrics(); err != nil {
		sink.Emit(tui.LogEvent{Level: "warn", Message: fmt.Sprintf("wa: load metrics: %v", err), At: time.Now()})
	}
	client.emitMetrics()
	return client, nil
}
