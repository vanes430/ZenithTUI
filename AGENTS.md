# AGENTS.md — zenith-tui

Guidelines for AI agents (and humans) working in this repository.

## Project Overview

**zenith-tui** is a Go WhatsApp AI bot with a terminal dashboard. It bridges
WhatsApp messages (via `whatsmeow`) to an OpenAI-compatible chat-completions
model and renders a live monitoring UI (via Bubble Tea v2): pairing/QR,
chat/session monitor, logs, and cache-hit metrics.

- Go **1.27.5** (`go.mod`: `go 1.27.5`), `CGO_ENABLED=0` (pure-Go SQLite via
  `modernc.org/sqlite`).
- Entrypoint: `cmd/zenith/main.go`, flag `-config` (default `config.conf`).
  `./start.sh` builds `./zenith`, runs it, and restarts it in a loop when it
  exits with code **42** (the TUI restart action; see Graceful shutdown).

## Tech Stack

Direct dependencies from `go.mod` (do not add new deps casually; prefer stdlib
and existing modules):

| Module | Version | Purpose |
| --- | --- | --- |
| `charm.land/bubbletea/v2` | v2.4.1 | TUI dashboard, logs, live chat/session monitor, cache-hit metrics |
| `charm.land/lipgloss/v2` | v2.1.1 | TUI styling/rendering |
| `github.com/charmbracelet/x/ansi` | v0.12.0 | ANSI handling (e.g. paste flattening) in the TUI |
| `go.mau.fi/whatsmeow` | v0.0.0-20261222190848-64f7de68a738 | WhatsApp client (pairing, message send/receive) |
| `modernc.org/sqlite` | v1.40.1 | Zero-CGO SQLite store backing the whatsmeow device/session DB |
| `github.com/openai/openai-go/v3` | v3.84.0 | OpenAI SDK v3 LLM client |
| `github.com/gurkankaymak/hocon` | v1.5.0 | HOCON config parsing (`config.conf`) — the only configuration source |
| `github.com/nyaruka/phonenumbers/v2` | v2.1.3 | Phone-number validation for `@<digits>` mentions |
| `google.golang.org/protobuf` | v1.36.12 | WhatsApp message protos (`waE2E`) |

There is **no** `github.com/skip2/go-qrcode` dependency. Pairing QR payloads
are turned into a clickable `api.qrserver.com` link by the TUI (see
Configuration).

## Directory Layout

```
cmd/zenith/main.go          Wiring, lifecycle, graceful shutdown, exit-code-42 restart contract
internal/config/            HOCON-only config: Load (parse+validate, fail fast) and Save (atomic write)
internal/prompt/            LoadSystem (byte-stable prompt text) + HotPrompt (mtime hot-reload)
internal/history/           Per-user JSON chat history + memory (see paths below)
internal/ai/
  client.go                 OpenAI SDK v3 client, prompt-cache keying, tool loop (max 5 rounds), mini-agents
  media.go                  MediaClient: Anthropic-compatible POST {base_url}/messages for image analysis
internal/tools/             Model-callable tools — one file per tool, plus registry and context plumbing
  registry.go               Tool/Registry: sorted Names()/Specs() (byte-stable), Execute() returns "error: ..." strings
  context.go                ctx-carried ProgressSender / ToolObserver / GroupMemberLister / UserWorkspace / FileSender + GroupMember type
  sandbox.go                resolveSandboxPath (strict in-workspace; rejects traversal/symlink escape) + atomicWriteFile
  browser_search.go         browser_search tool (web search endpoint, optional summarizer cleaner)
  browser_fetch.go          browser_fetch tool (TinyFish fetch API, optional summarizer cleaner)
  image_vision.go           image_vision tool (local image strictly inside data/temp/)
  send_progress.go          send_progress tool (intermediate WhatsApp progress message)
  list_group_members.go     list_group_members tool (required case-insensitive regex + admin status)
  create_file.go edit_file.go delete_file.go   sandboxed file create / exact edit / delete
  read_file.go list_files.go send_file.go      sandboxed read / recursive list / batch WhatsApp send
  file_tools_test.go        file-tool sandbox + per-user isolation tests
internal/wa/
  client.go                 whatsmeow client, QR/pairing events to TUI, Close()/Reconnect()/Disconnect()
  message.go                Incoming pipeline: media/sticker download+auto-analysis, XML wrap, triggers
  queue.go                  Per-user FIFO queues, global AI semaphore (max 2), processUser turn, compaction
  logger.go                 sinkLogger -> TUI; suppressedDebugPrefixes + humanizeDebug (see below)
  whitelist.go              Sender/group whitelist persisted to data/whitelist.json
  member_labels.go          Per-group member-label cache persisted to data/member_labels.json (atomic)
  xml_global.go xml_private.go xml_group.go   Incoming-message XML: shared/private parts; group adds role+label attrs
internal/tui/
  model.go                  Bubble Tea v2 model/update/view, tabs, paste/copy routing, mouse handling
  events.go                 EventChannel (non-blocking Emit) and event types
  console.go logs.go stats.go sysstats.go theme.go   Dracula palette (native terminal bg)
  config_tab.go manage_tab.go prompts_tab.go ai_raw_tab.go   Config / Manage / Prompts / AI Raw tabs
  clipboard_scratch_test.go logs_repeat_test.go guard_busy_test.go
prompts/
  system.md                 System prompt (required; loaded by internal/prompt)
  compact.md                Compaction mini-agent prompt (optional; built-in default if missing)
  search_cleaner.md         Search-results cleaner prompt (optional; built-in default if missing)
  fetch_cleaner.md          Fetch cleaner prompt (optional; built-in default if missing)
  media_analyzer.md         Media/vision system prompt (optional; empty if missing)
config.example.conf         Template HOCON config — copy to config.conf (gitignored) and fill in
start.sh                    Build + run loop (restart on exit 42; prompt to re-run on other errors)
data/                       Runtime data (gitignored)
  wa.db                     WhatsApp device store (whatsapp.db_path in the example config)
  history/<sanitized_user>/history.json   chat history <sanitized_user>/memory.json   compaction memory
  whitelist.json           _sender/group whitelist (path hardcoded in main)
  temp/<historyKey>/        downloaded images/stickers awaiting analysis
  workspaces/<sanitized_user>/   isolated per-user file-tool sandbox (data/workspaces/<user>/)
  member_labels.json        per-group member labels (<group digits> -> <user digits> -> label)
```

History is **one directory per sanitized user** (`history/store.go`:
`<history.dir>/<sanitized_jid>/history.json` and `memory.json`), not a flat
`<jid>.json` file.

### Tools (`internal/tools/`)

Keep tools modular: **one file per tool** in `internal/tools/`, registered
through `registry.go`. Dependencies are passed via `context.go` context keys
(`ProgressSender`, `ToolObserver`, `GroupMemberLister`, `UserWorkspace`,
`FileSender`) so tools never import WhatsApp/OpenAI types.
`Registry.Specs()`/`Names()` are sorted alphabetically to keep requests
byte-stable for prompt caching.

- Always registered (`tools.DefaultTools()`, wired in `ai.NewClient`):
  `send_progress`, `list_group_members`, `create_file`, `edit_file`,
  `delete_file`, `send_file`, `read_file`, `list_files`.
- Conditionally registered in `cmd/zenith/main.go`:
  - `browser_search` only when `search.url != ""` (POST endpoint, Bearer
    `search.api_key`, payload model `search.model`; `query` required,
    `max_results` clamped 1–10 default 5, 20s timeout; result passed through
    the `SummarizeSearch` cleaner, raw results on cleaner failure).
  - `browser_fetch` only when `tinyfish.api_key != ""` (POST
    `https://api.fetch.tinyfish.ai`, `X-API-Key`, 1–5 `urls`, markdown,
    50s timeout; cleaned when text > 2000 chars or a `goal` is given;
    output capped at 12000 chars).
  - `image_vision` only when the media client is configured (below).
- Startup log: after registration, `main.go` emits one TUI log event
  `registered tool :` followed by `\n✓ <name>` per tool (names sorted).
- Tool execution failures are returned to the model as `error: ...` tool
  results (`Registry.Execute`) instead of aborting the turn; each call is
  reported to the `ToolObserver` (logged by `internal/wa`).
- `list_group_members`: `regex` is **required** and case-insensitive
  (`(?i)` prefix), matched against formatted lines
  `<number> - <name> [admin]` / `[superadmin]`; `limit` default 30, clamped
  1–100; reply reports `matches: N/total`. It needs the `GroupMemberLister`
  from context, which `internal/wa/queue.go` wires only for group chats
  (via `GetGroupInfo`); in DMs it errors as unavailable.
- `image_vision`: `path` is required and must resolve strictly inside
  `data/temp/`; MIME is detected by extension/content (jpg/png/webp/gif);
  analysis is delegated to the media client's `AnalyzeImage`.
- `send_progress`: requires `message`; sends via the context
  `ProgressSender` (wired in `queue.go` to WhatsApp + a TUI chat event).
- File tools (`create_file`, `edit_file`, `delete_file`, `read_file`,
  `list_files`, `send_file`) operate only inside the caller's isolated
  per-user workspace `data/workspaces/<user>/` (wired in `queue.go` via
  `WithUserWorkspace` + `sanitizeWorkspaceUser`); paths are relative to that
  root and resolved by `sandbox.go: resolveSandboxPath`, which rejects empty/
  absolute paths, lexical traversal, and symlinks (on the root or any existing
  ancestor) escaping the root. Writes (`create_file`, `edit_file`) go through
  `atomicWriteFile` (temp file in the same dir + sync + rename, perm preserved
  for edits). `edit_file` requires exact `old_string` -> `new_string` matching
  exactly once unless `replace_all=true`. `delete_file` refuses directories and
  the workspace root. `read_file` truncates (default 12000, clamped 100–50000
  chars); `list_files` is recursive, sorted, capped at 200 entries.
  `send_file` batches 1–10 files, each sent to WhatsApp as its own message with
  an optional per-file `caption`, via the context `FileSender` (wired in
  `queue.go`); every path is validated before anything is sent. See
  `file_tools_test.go` (sandbox rejection, per-user isolation, batch send).

### Member labels & incoming XML

`internal/wa/member_labels.go` caches per-group member labels
(`<group digits> -> <user digits> -> label`, persisted atomically to
`data/member_labels.json`). Labels are captured from
`GROUP_MEMBER_LABEL_CHANGE` protocol messages and from `ContextInfo`
member labels on regular group messages (`message.go`), and bulk-loaded from
`HistorySync` conversations (`client.go`).

Incoming-message XML is built in `xml_global.go` (shared base/body),
`xml_private.go`, and `xml_group.go`: only the group variant emits the
`group_id`, `label`, and `role` attributes, so private messages never carry
role/label.

### Media / sticker handling

In `internal/wa/message.go`, incoming images and stickers are downloaded and
saved to `data/temp/<sanitized historyKey>/` **before** the AI turn:

- If a media client is configured (`media.base_url` and `media.model` set in
  `main.go`: `waClient.SetMediaClient(...)` plus registering `image_vision`),
  the image/sticker is **auto-analyzed** inline (`AnalyzeImage`, 30s context
  timeout; image caption is the prompt, stickers default to "Describe this
  WhatsApp sticker concisely."). The analysis is embedded in the incoming XML
  as `<image path=... mime=... [sticker="true"]>analysis</image>` stored in
  history. Media-only messages (no text) are accepted only when a media
  client exists.
- If auto-analysis fails, a `warn` log is emitted and processing continues
  with a self-closing `<image path=... mime=... />` — the model can then
  fall back to the `image_vision` tool on that saved path.
- `ai.MediaClient` (`internal/ai/media.go`) POSTs base64 image content to
  `{base_url}/messages` (Anthropic-compatible; `x-api-key` + Bearer,
  `anthropic-version: 2023-06-01`, thinking disabled), with system prompt
  from `prompts/media_analyzer.md` via `HotPrompt`.

### WhatsApp logger noise suppression

`internal/wa/logger.go`: `sinkLogger` forwards whatsmeow logs only to the TUI
event sink (never stdout/stderr; `Sub()` shares the same sink).
`suppressedDebugPrefixes` drops pure-noise debug stanzas so they never reach
the TUI:

```
"<message ", "Decrypting message ", "Stored message secret key ",
"<receipt ", "<ack class=\"receipt\"", "<chatstate ",
"Found message in local cache to accept retry receipt ",
"Unknown element in group node ",
"Processed sender key distribution message from ", "Business name of "
```

Other XML debug output is condensed by `humanizeDebug` into one-line
summaries (e.g. `wa: handshake authenticated`, `sync: requesting app state (...)`).

## Configuration (Zero Env / HOCON-only)

- **There is no environment-variable configuration.** All settings come from
  a single HOCON file loaded by `internal/config` via
  `github.com/gurkankaymak/hocon` (entry: `-config` flag, default
  `config.conf`). Do not add `os.Getenv` anywhere. Missing/invalid fields
  fail fast at startup (`config.Load` validation).
- `config.conf` is gitignored (it holds secrets such as `openai.api_key`);
  copy `config.example.conf` to `config.conf` and fill in values. Never
  commit `config.conf` or anything under `data/`.
- Sections in `config.example.conf` / `internal/config`: `openai`
  (api_key, base_url, model, max_tokens, prompt_cache_key_prefix,
  reasoning_effort), `command_code` (enabled, base_url, api_key, model,
  model_peak_time, model_off_peak, reasoning_effort — when enabled it
  overrides the OpenAI endpoint/model, picking peak/off-peak by UTC window
  00:30–16:30), `whatsapp` (db_path, debounce_ms, qr_size; empty qr_size
  defaults to `300x300`), `history` (dir, max_messages,
  compact_threshold_tokens default 100000, compact_keep_tokens default
  20000), `prompt` (system_file), `tui` (max_logs, must be >= 1), `search`
  (url, api_key, model), `tinyfish` (api_key), `media` (base_url, api_key,
  model).
- QR pairing: whatsmeow QR codes arrive as `tui.QRCodeEvent`; the TUI builds
  `https://api.qrserver.com/v1/create-qr-code/?size=<whatsapp.qr_size>&data=<escaped code>`
  and renders it as a clickable OSC 8 link (`[ Click Here ]`) in the logs.
  QR codes must never be printed to stdout — stdout belongs to the TUI
  (fatal startup errors go to stderr from `main.go` only).

## TUI

Five tabs (`internal/tui/model.go`, `Tab` constants, `Alt+1..5` / `F1..F5`):
**Dashboard** (logs, stats, action buttons, console input), **Config**
(editable HOCON fields loaded from / saved to the `-config` file),
**Manage** (history sessions + WhatsApp groups, group lock toggle),
**Prompts** (editor for files in the prompts dir; saves are picked up live
via `HotPrompt`), **AI Raw** (`ai_raw_tab.go`: live REQ/RES watcher over a
bounded 100-event ring fed by `AIRawEvent`, following the newest entry unless
navigated away).

The palette is Dracula (`theme.go`), but the canvas uses the terminal's native
background (cells with no explicit background render transparent); only
elevated surfaces (pills, inputs, cards) carry Dracula backgrounds.

- **Logs**: `Ctrl+F` toggles live search (query filters as you type; Enter
  keeps it, Esc clears). Consecutive duplicates (same level+message, except
  chat levels `in`/`out`/`in_blocked`) coalesce into one row with an `x2`/`x3`
  counter instead of new rows.
- **Manage**: `/` toggles live search over both columns; a vertical column
  divider (`│` with `┬`/`┴` caps) separates sessions from groups.
- **Config**: `api_key` fields are masked (`Ctrl+R` reveals/hides); typed
  inputs replace free text for bools (Space/←/→/Enter toggles `[x] true`) and
  the `reasoning_effort` enum (←/→ cycles).
- **Guards**: disruptive actions while workers are busy, and actions that
  would discard unsaved Config/Prompts edits, require repeating the same
  action within 5s to force through (`guardBusyAction` /
  `guardDiscardUnsaved` in `model.go`).

Copy/paste behavior (all clipboard writes via `tea.SetClipboard`):

- **Bracketed paste** (`tea.PasteMsg` → `handlePaste`, routed per tab):
  Dashboard console and Config fields use `flattenPaste` (ANSI stripped,
  CRLF/CR/LF/tab → one space, control runes dropped); Prompts preserves line
  breaks and splices at the editor cursor; Manage and AI Raw ignore paste.
- **Copy shortcuts** `Alt+C` / `Ctrl+Y` (`isCopyKey` in `model.go`: checks
  `Keystroke()` plus `Mod`/`Code`/`Text`, because `String()` hides the Alt
  modifier on Alt+letter presses; `Ctrl+C` is never copy — it stays the quit
  key). Handled in the Config tab (copies the focused field's value), the
  Prompts tab (copies the whole current prompt file), and the AI Raw tab
  (copies the selected payload).
- **Right-click** (`MouseReleaseMsg` with `tea.MouseRight`): Dashboard/Logs
  copies the full raw message of the log entry under the cursor; Config
  copies the focused field's value; Prompts copies the current prompt;
  AI Raw copies the selected payload; Manage is a no-op. (Also: drag-selecting log text copies on release, and
  the console `copy` command copies the latest non-meta log entry.)

## Engineering Rules

### Prompt caching (highest-impact rule)

The OpenAI client relies on **prompt cache hits** for cost/latency. Preserve them:

- **Never** inject dynamic content into the system-prompt **prefix**: no
  timestamps, random IDs, per-request counters, or user-specific data before
  or inside `prompts/system.md`'s cached prefix.
- Keep `internal/prompt` loading producing a **byte-stable** static prefix.
  `LoadSystem` trims only trailing newlines; `HotPrompt` returns the cached
  string untouched while the file's mtime is unchanged and reloads on change
  (getters are wired in `main.go` for system/compact/search/fetch/media
  prompts). Any dynamic context goes after the prefix (or in the user turn),
  never inside it. Tool specs are likewise sorted byte-stable
  (`Registry.Specs()`).
- Chat history is **append-only** until compaction. Do not rewrite, reorder,
  or reformat earlier turns — every mutation busts the cache for everything
  after it.
- Send a stable `PromptCacheKey` (`<openai.prompt_cache_key_prefix>:<sanitized userID>`,
  built by `ai.Client.CacheKey`) so identical prefixes route to the same
  cache shard.
- Surface and log `CachedTokens` / `PromptTokens` (cache hit rate) via the TUI
  metrics and logs; regressions in hit rate are bugs, not noise.

### Concurrency & safety

- **No blocking calls in Bubble Tea `Update()`** — WA/AI work happens on
  goroutines; they communicate with the TUI through the event channel in
  `internal/tui` (buffered 256 in `main.go`; `Emit` is non-blocking and drops
  when full). `Update()` only applies events and returns commands.
- **Per-user serialization**: `internal/wa/queue.go` keeps a strict per-user
  FIFO queue (plus optional debounce), a global AI semaphore (max 2
  concurrent requests), and `history.Store.WithUserLock` serializes each AI
  turn per user — concurrent messages from the same user cannot interleave
  history writes or duplicate AI calls.
- History/memory writes are atomic: temp file in the same user directory,
  sync, then rename. `maxMessages > 0` front-trims oldest turns; token-based
  compaction (threshold/keep from `history` config) summarizes older turns
  into `memory.json`. Sanitize JIDs/user IDs before using them as filenames
  under `data/history/<sanitized>/`.
- All goroutines and network calls accept `context.Context`; honor
  cancellation on shutdown (see Graceful shutdown).
- Keep package boundaries: don't leak whatsmeow/OpenAI types across
  `internal/wa`, `internal/ai`, or `internal/tools` (tools use their own
  `GroupMember` type and callback funcs; `internal/wa` depends on narrow
  interfaces for the AI and media clients).

### Graceful shutdown

`cmd/zenith/main.go` wires shutdown with `signal.NotifyContext`
(`os.Interrupt`, `syscall.SIGTERM`):

- `defer stop()` and `defer waClient.Close()` are registered up front.
- After `tea.Program.Run()` returns: `stop()` cancels the WA context, then
  the code waits up to 3s for `waClient.Run(ctx)` to finish.
- `wa.Client.Close()` is idempotent (`sync.Once`): it disconnects the
  WhatsApp client and closes the device-store container.
- Restart contract with `start.sh`: if the final TUI model reports
  `ExitRestart` (console `restart` command / buttons), `main` calls
  `waClient.Close()` explicitly and exits **42**; `start.sh` loops and
  restarts the binary. Normal quit exits 0.

### Build & test

```sh
CGO_ENABLED=0 go build -o zenith ./cmd/zenith
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./...
./zenith -config config.conf     # or: ./start.sh
```

Keep `CGO_ENABLED=0` — the project ships pure-Go binaries; do not introduce
cgo dependencies. The built `/zenith` binary, `data/`, and `config.conf` are
gitignored; never commit them.

## Style

- Small, boring, idiomatic Go. Match existing package boundaries (above).
- Errors: wrap with context (`fmt.Errorf("...: %w")`); never swallow errors
  silently — route them to logs/TUI (stdout belongs to the TUI).
- New model-callable tools go in their own file under `internal/tools/`,
  registered via `Registry`/`DefaultTools` (or conditionally in `main.go`
  when they need config-gated credentials).
