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
- Process modes (OpenCode-style server/TUI split): `-mode supervisor`
  (default; spawns/attaches the detached background server over the Unix
  socket, then runs the panel), `-mode serve` (foreground server on Unix
  socket + HTTP API at `-host`/`-port`, default `127.0.0.1:4096`:
  `GET /api/info`, `POST /api/rpc/{method}`, SSE `GET /event`; basic-auth
  `-username`/`-password`, required for non-loopback binds), `-mode server`
  (server, Unix IPC only — what the supervisor spawns), `-mode tui`
  (panel attached to the local Unix server, or offline with Start Server),
  `-mode attach -server http://host:port` (panel as a pure HTTP client of
  an external `serve` backend; never spawns/stops it), `-mode stop`.
  HTTP and Unix transports share one RPC handler and one event backlog.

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
  client.go reply.go reply_guard.go
                            OpenAI SDK v3 client, prompt-cache keying, tool loop (max 10 tool calls/turn; 11th cancelled with system summary notice), mini-agents, long-reply guard
  media.go                  MediaClient: Anthropic-compatible POST {base_url}/messages for image analysis
internal/ipc/               Unix-socket Hub (JSON-lines RPC + event backlog) + HTTPServer (`/api/info`, `/api/rpc/{method}`, SSE `/event`) + HTTPClient (attach-mode transport, reconnecting SSE)
internal/logfile/           Append-only backend log writer (`data/zenith.log`)
internal/tools/             Model-callable tools — one file per tool, plus registry and context plumbing
  registry.go               Tool/Registry: sorted Names()/Specs() (byte-stable), Execute() returns "error: ..." strings
  context.go                ctx-carried ProgressSender / ToolObserver / GroupMemberLister / UserWorkspace / FileSender / ReminderSetter / ReminderLister / ReminderCanceller / SandboxLimits / MediaDownloader + GroupMember / Reminder types
  sandbox.go                resolveSandboxPath (strict in-workspace; rejects traversal/symlink escape) + atomicWriteFile
  web/                      browser_search (Parallel MCP + TinyFish combined), browser_fetch (TinyFish)
  image_vision.go           image_vision tool (sandbox-first, legacy data/temp/ fallback)
  send_progress.go          send_progress tool (intermediate WhatsApp progress message)
  list_group_members.go     list_group_members tool (required case-insensitive regex + admin status)
  create_file.go edit_file.go delete_file.go   sandboxed file create / exact edit / delete
  read_file.go list_files.go send_file.go      sandboxed read / recursive list / batch WhatsApp send
  zip_files.go              zip_files tool (archive + extract inside the sandbox)
  reminder.go               reminder tool (set / list / cancel one-time chat reminders)
  download_media.go         download_media tool (on-demand download of a pending <media> item into the sandbox)
internal/wa/
  client.go                 whatsmeow client, QR/pairing events to TUI, Close()/Reconnect()/Disconnect(); starts reminder scheduler (1m ticker), sandbox cleanup (1m ticker), and metrics saver (5s ticker)
  message.go                Incoming pipeline: on-demand <media> registration (never auto-downloaded), XML wrap, triggers
  queue.go                  Per-user FIFO queues, global AI semaphore (max 2), processUser turn, compaction, private-chat mid-turn steering
  logger.go                 sinkLogger -> TUI; suppressedDebugPrefixes + humanizeDebug (see below)
  whitelist.go              Sender/group whitelist persisted to data/whitelist.json
  member_labels.go          Per-group member-label cache persisted to data/member_labels.json (atomic)
  reminders.go              Persisted one-time chat reminders (data/reminders.json); 1m scheduler delivery
  media_store.go            Bounded pending-media registry for on-demand download_media (20 MB cap per download)
  metrics.go                Prompt-cache counters persisted to data/metrics.json (5s auto-save; ResetMetrics zeroes + saves immediately)
  cleanup.go                Sandbox/temp auto-cleanup on a 1m ticker (sandbox config: max_mb / temp_ttl_hours)
  xml_global.go xml_private.go xml_group.go   Incoming-message XML: shared/private parts; group adds role+label attrs; <media> + <reply_on_message from="self">
internal/tui/
  model.go                  Bubble Tea v2 model/update/view, tabs, paste/copy routing, mouse handling
  events.go                 EventChannel (non-blocking Emit) and event types
  console.go logs.go stats.go sysstats.go theme.go   Dracula palette (native terminal bg); console `reset metrics` command
  config_tab.go manage_tab.go prompts_tab.go ai_raw_tab.go   Config / Manage / Prompts / AI Raw tabs (async Config/Prompts I/O; AI Raw filter/search/export)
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
  history/<sanitized_user>/history.json   chat history <sanitized_user>/memory.json   compaction memory   group_notes.sha  last seen group notes hash
  whitelist.json           _sender/group whitelist (path hardcoded in main)
  reminders.json            persisted one-time chat reminders (reminder tool)
  group_notes/<group>.md    shared per-group persistent notes (group_notes tool; <group>.md.bak backup and <group>.md.meta.json last-editor/time metadata)
  metrics.json              persisted prompt-cache counters (5s auto-save; `reset metrics` zeroes)
  temp/<historyKey>/        legacy downloaded images/stickers (image_vision fallback)
  workspaces/<sanitized_user>/   isolated per-user file-tool sandbox (data/workspaces/<user>/; download_media saves under incoming/)
  member_labels.json        per-group member labels (<group digits> -> <user digits> -> label)
  exports/                  AI Raw payload exports (ai_raw_<timestamp>_<direction>.json)
```

History is **one directory per sanitized user** (`history/store.go`:
`<history.dir>/<sanitized_jid>/history.json` and `memory.json`), not a flat
`<jid>.json` file.

### Tools (`internal/tools/`)

Keep tools modular: **one file per tool** in `internal/tools/`, registered
through `registry.go`. Dependencies are passed via `context.go` context keys
(`ProgressSender`, `ToolObserver`, `GroupMemberLister`, `UserWorkspace`,
`FileSender`, `ReminderSetter`/`ReminderLister`/`ReminderCanceller`,
`SandboxLimits`, `MediaDownloader`) so tools never import WhatsApp/OpenAI types.
`Registry.Specs()`/`Names()` are sorted alphabetically to keep requests
byte-stable for prompt caching.

- Always registered (`tools.DefaultTools()`, wired in `ai.NewClient`):
  `send_progress`, `list_group_members`, `create_file`, `edit_file`,
  `delete_file`, `send_file`, `read_file`, `list_files`, `zip_files`,
  `reminder`, `download_media`, `group_notes`.
- Registered in `cmd/zenith/main.go`:
  - `browser_search` always (concurrently queries keyless Parallel public
    MCP `https://mcp.parallel.ai/mcp` and, when `tinyfish.api_key` is set,
    TinyFish Search `https://api.search.tinyfish.ai`; `query` required,
    `max_results` clamped 1–10 default 5 per provider, 25s timeout; merged
    results passed through the `SummarizeSearch` cleaner, raw results on
    cleaner failure; final results cached in-memory 5 min, per-provider 429
    cooldown 5 min).
  - `browser_fetch` only when `tinyfish.api_key != ""` (POST
    `https://api.fetch.tinyfish.ai`, `X-API-Key`, 1–5 `urls`, markdown,
    50s timeout; cleaned when text > 2000 chars or a `goal` is given;
    output capped at 12000 chars).
  - `image_vision` only when the media client is configured (below).
- Startup log: after registration, `main.go` emits one TUI log event
  `registered tools (N):` followed by `✓ <name>` per tool (names sorted).
- Tool execution failures are returned to the model as `error: ...` tool
  results (`Registry.Execute`) instead of aborting the turn; each call is
  reported to the `ToolObserver` (logged by `internal/wa`).
- `group_notes`: group-chat-only shared persistent markdown notes stored at
  `data/group_notes/<group>.md` (like a shared AGENTS.md). `action` is
  `read` (default), `append`, `replace`, or `clear`; `content` is required for
  `append`/`replace` and capped at 12000 runes. Permissions: admins/superadmins
  can append/replace/clear (carefully, preserving useful info; `.bak` backup is
  written before replace/clear); regular members can only `read` or `append`
  notes about themselves via atomic `UpsertMember` (stored as
  `- Name (Number): ...` using WhatsApp-derived identity; replace/clear
  denied). Notes are NOT injected into prompts; instead each session stores
  the SHA-256 of the notes it last saw
  (`history/<sanitized_user>/group_notes.sha`) and, on the next group turn,
  if the latest notes hash differs, a `<group_notes_notice>` tag is inserted
  into the incoming XML telling the model to call `group_notes` action=`read`
  (including the last change time/editor from `<group>.md.meta.json` when
  available). The hash is updated after a successful turn (or refreshed when
  this session modified notes). Admin commands in groups: `/notes` shows notes and
  `/resetnotes` clears them (admin/superadmin only). In private chats the tool
  errors as unavailable. Context plumbing is `tools.GroupNotesStore` +
  `tools.GroupNotesActor` wired in `internal/wa/turn.go`; storage is in
  `internal/wa/group_notes.go`, commands in `group_notes_commands.go`, and
  per-session hash in `internal/history/group_notes.go`. The Manage tab Groups
  column shows a `▤<chars>` notes indicator; `n` ([n] Notes button) opens the
  async notes viewer/editor (`Ctrl+S` save, `Ctrl+X` clear twice-confirm, `Esc`
  close with unsaved guard).
- `list_group_members`: `regex` is **required** and case-insensitive
  (`(?i)` prefix), matched against formatted lines
  `<number> - <name> [admin]` / `[superadmin]`; `limit` default 30, clamped
  1–100; reply reports `matches: N/total`. It needs the `GroupMemberLister`
  from context, which `internal/wa/queue.go` wires only for group chats
  (via `GetGroupInfo`); in DMs it errors as unavailable.
- `image_vision`: `path` is required; it resolves strictly inside the
  caller's sandbox first (e.g. a file saved by `download_media`), falling
  back to a legacy path strictly inside `data/temp/`; MIME is detected by
  extension/content (jpg/png/webp/gif); analysis is delegated to the media
  client's `AnalyzeImage`.
- `zip_files`: `action="archive"` (default) bundles 1–50 `paths` (files or
  directories packed recursively; `"."` packs the whole sandbox; max 500
  files) into `output` inside the sandbox; `action="extract"` unpacks the
  `.zip` at `path` into optional `dest` (default `"."`), rejecting zip-slip
  entries and capping extraction at 500 files / 50 MB uncompressed.
- `reminder`: one-time reminders for the current chat — `action="set"`
  (default; `at` in exact local `YYYY-MM-DD HH:MM` format, future only, plus
  `message`), `action="list"` (ID, due time, message), and `action="cancel"`
  (`id` from the list). Persisted by `internal/wa` to `data/reminders.json`;
  a 1-minute ticker delivers due reminders as `⏰ Reminder: <message>`.
- `download_media`: on-demand download of a pending incoming media item —
  `media_id` (required, from the `<media id="...">` tag) plus optional
  `path` (default `incoming/<sanitized name><ext>` inside the sandbox).
  Backed by the bounded in-memory registry in `internal/wa/media_store.go`
  (owner-checked, 20 MB cap); then inspect images/stickers with
  `image_vision` or process documents with `read_file`/`zip_files`.
- `send_progress`: requires `message`; sends via the context
  `ProgressSender` (wired in `queue.go` to WhatsApp + a TUI chat event).
  Progress text estimated over 300 tokens (or the tighter configured
  reply cap) is rejected before sending and returned to the model as a
  tool error so it can resend a shorter update.
- Long-reply guard (`openai.max_reply_tokens`, default 1000 estimated
  tokens via the `len(text)/4` heuristic): a final chat reply over the
  limit is withheld from WhatsApp in `ai.Reply`, fed back to the model
  as a `<system_guard>` system message, and regenerated concisely with
  tools disabled (max 2 retries, then truncated to the limit with a
  notice). Rejected text is never sent to WhatsApp and never persisted
  to history. `wa.sendReply` truncates any remaining oversized outgoing
  text as a last-resort guard.
- File tools (`create_file`, `edit_file`, `delete_file`, `read_file`,
  `list_files`, `send_file`, `zip_files`, `download_media`) operate only
  inside the caller's isolated per-user workspace
  `data/workspaces/<user>/` (wired in `queue.go` via `WithUserWorkspace` +
  `sanitizeWorkspaceUser`); paths are relative to that root and resolved by
  `sandbox.go: resolveSandboxPath`, which rejects empty/absolute paths,
  lexical traversal, and symlinks (on the root or any existing ancestor)
  escaping the root. Writes (`create_file`, `edit_file`) go through
  `atomicWriteFile` (temp file in the same dir + sync + rename, perm preserved
  for edits). `edit_file` requires exact `old_string` -> `new_string` matching
  exactly once unless `replace_all=true`. `delete_file` refuses directories and
  the workspace root. `read_file` truncates (default 12000, clamped 100–50000
  chars); `list_files` is recursive, sorted, capped at 200 entries, and ends
  with a one-line quota summary (`sandbox: <used> / <max> (<pct>%) · files
  >24h auto-cleaned when over 10 MB`, from the `sandbox` config).
  `send_file` batches 1–10 files, each sent to WhatsApp as its own message with
  an optional per-file `caption`, via the context `FileSender` (wired in
  `queue.go`); every path is validated before anything is sent.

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
role/label. The shared body also emits `<reply_on_message ...>` with
`from="self"` when the user replies to the bot's own message, and a
self-closing `<media id="..." kind="image|sticker|document" mime="..."
[name="..."] [size="..."] [quoted="true"] />` tag for media-carrying
messages (direct media takes precedence; otherwise a quoted image/sticker
is registered with `quoted="true"`).

### Media / sticker handling

Incoming media (images, stickers, documents) is **never auto-downloaded
and has no precomputed description**. In `internal/wa/message.go` it is
only registered in the bounded in-memory store (`media_store.go`, max 200
pending items, owner-checked by history key) under a short ID (`m1`,
`m2`, …) and rendered as the `<media>` XML tag above. When the model needs
the file it calls `download_media(media_id=...)` to save it into its
sandbox (default `incoming/...`), then inspects images/stickers with
`image_vision` or processes documents with `read_file`/`list_files`/
`zip_files`. Media-only messages (no text) are accepted when a
downloadable media item is present; downloads are capped at 20 MB.
`ai.MediaClient` (`internal/ai/media.go`) POSTs base64 image content to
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
  (api_key, base_url, model, max_tokens, max_reply_tokens (default 1000; long-reply guard), prompt_cache_key_prefix,
  reasoning_effort), `command_code` (enabled, base_url, api_key, model,
  model_peak_time, model_off_peak, reasoning_effort — when enabled it
  overrides the OpenAI endpoint/model, picking peak/off-peak by UTC window
  00:30–16:30), `whatsapp` (db_path, debounce_ms, qr_size; empty qr_size
  defaults to `300x300`), `history` (dir, max_messages,
  compact_threshold_tokens default 100000, compact_keep_tokens default
  20000), `prompt` (system_file), `tui` (max_logs, must be >= 1), `tinyfish`
  (api_key; also used for TinyFish web search when set), `media` (base_url,
  api_key, model), `sandbox` (max_mb default 10, temp_ttl_hours default 24 —
  optional section; drives the 1-minute sandbox auto-cleanup and the
  `list_files` quota summary).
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
navigated away; `f` cycles the direction filter all→req→res→all, `/` is live
search over user/model/summary/direction/payload, `e` asynchronously exports
the selected payload to `data/exports/ai_raw_<timestamp>_<direction>.json`,
`c` clears the ring).

The palette is Dracula (`theme.go`), but the canvas uses the terminal's native
background (cells with no explicit background render transparent); only
elevated surfaces (pills, inputs, cards) carry Dracula backgrounds.

- **Logs**: `Ctrl+F` toggles live search (query filters as you type; Enter
  keeps it, Esc clears). Consecutive duplicates (same level+message, except
  chat levels `in`/`out`/`in_blocked`) coalesce into one row with an `x2`/`x3`
  counter instead of new rows.
- **Manage**: `/` toggles live search over both columns; a vertical column
  divider (`│` with `┬`/`┴` caps) separates sessions from groups. `s` cycles
  the active column's sort mode (Users: smart/messages/tokens/name/recent;
  Groups: name/status/users), `o` toggles ascending/descending, and the
  clickable `[s]` pill on each card's top border shows the current sort.
  Groups show `▤<chars>` notes size when notes exist; `n` or `[n] Notes` opens
  the full-screen group notes editor (Ctrl+S save, Ctrl+X clear with 5s
  repeat confirmation, Esc close with dirty guard, paste and wheel scroll).
- **Config**: `api_key` fields are masked (`Ctrl+R` reveals/hides); typed
  inputs replace free text for bools (Space/←/→/Enter toggles `[x] true`) and
  the `reasoning_effort` enum (←/→ cycles). Config load/save and Prompts
  list/load/save run **asynchronously** in `tea.Cmd` closures
  (`startConfigLoad`/`startConfigSave`, `startPromptsLoad`/
  `startPromptFileLoad`/`startPromptSave`) so `Update()` never blocks on
  disk I/O; results arrive as `configLoadedMsg`/`configSavedMsg` and
  `promptsListMsg`/`promptFileMsg`/`promptSavedMsg`.
- **Console commands** (`console.go`): `help`, `sessions`, `clear`, `copy`,
  `reset <user|all>`, `reset metrics` (zeroes the cumulative prompt-cache
  counters via `wa.Client.ResetMetrics`, persists them immediately, and
  logs `metrics reset to 0`), `compact <nomor>`, plus `reconnect` /
  `disconnect` / `restart` / `quit` (bypassable with `--force`/`-f`).
- **AI Raw ([5])**: `f` cycles the direction filter (all→req→res), `/` live
  search, `e` async payload export, `c` clear; the newest-first list follows
  the latest matching entry unless navigated away.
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
  history writes or duplicate AI calls. **Private chats only** support
  mid-turn steering: a follow-up arriving while tools are running is
  buffered as a steer, drained between tool rounds (`ai.WithSteerDrainer`
  → `Client.drainSteer`), injected as a user message for the next round,
  and appended to history as its own turn afterwards; undrained steers are
  re-enqueued as a normal next turn so nothing is dropped. Group chats
  have no steering — every message is a strict one-turn-at-a-time FIFO job.
- **Metrics persistence** (`internal/wa/metrics.go`): cumulative
  prompt-cache counters (`requests`, cached/prompt/completion tokens,
  total AI duration) are loaded from `data/metrics.json` at startup, marked
  dirty on every turn, and auto-saved atomically every 5 seconds (and on
  shutdown/`Close()`) by `runMetricsSaver`. The console `reset metrics`
  command (`ResetMetrics`, wired via `Model.SetResetMetricsHandler`)
  zeroes all counters, saves immediately, and emits the zeroed values.
- **Sandbox auto-cleanup** (`internal/wa/cleanup.go`, config `sandbox`):
  a 1-minute ticker (`runSandboxCleanup`) removes files under `data/temp/`
  older than `temp_ttl_hours` (default 24h) unconditionally, and for
  per-user workspaces over `max_mb` (default 10 MB) removes stale files
  too, pruning empty dirs and logging freed space to the TUI.
- **Reminders** (`internal/wa/reminders.go`): persisted to
  `data/reminders.json`; `runReminderScheduler` ticks every minute and
  delivers due reminders to their chat (failed sends are retried next tick).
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
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go build -o zenith ./cmd/zenith
./zenith -config config.conf     # or: ./start.sh
```

Keep `CGO_ENABLED=0` — the project ships pure-Go binaries; do not introduce
cgo dependencies. The built `/zenith` binary, `data/`, and `config.conf` are
gitignored; never commit them.

**ZERO TEST rule**: there are **no `*_test.go` files in this repo** and none
may be added — do not create test files and do not reference deleted
`file_tools_test.go` / `clipboard_scratch_test.go` / `logs_repeat_test.go` /
`guard_busy_test.go` files. Verify changes with `go vet` + `go build` only.

## Style

- Small, boring, idiomatic Go. Match existing package boundaries (above).
- Errors: wrap with context (`fmt.Errorf("...: %w")`); never swallow errors
  silently — route them to logs/TUI (stdout belongs to the TUI).
- New model-callable tools go in their own file under `internal/tools/`,
  registered via `Registry`/`DefaultTools` (or conditionally in `main.go`
  when they need config-gated credentials).
