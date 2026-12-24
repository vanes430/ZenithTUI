# AGENTS.md — zenith-tui

Guidelines for AI agents (and humans) working in this repository.

## Project Overview

**zenith-tui** is a Go WhatsApp AI bot with a terminal dashboard. It bridges
WhatsApp messages (via `whatsmeow`) to an OpenAI model and renders a live
monitoring UI (via Bubble Tea v2): pairing/QR, chat/session monitor, logs, and
cache hit metrics.

- Go **1.27.5**, `CGO_ENABLED=0` (pure-Go SQLite via `modernc.org/sqlite`).

## Tech Stack

| Module | Purpose |
| --- | --- |
| `charm.land/bubbletea/v2` | TUI dashboard, logs, live chat/session monitor, cache hit metrics |
| `go.mau.fi/whatsmeow` | WhatsApp client (pairing, message send/receive) |
| `modernc.org/sqlite` | Zero-CGO SQLite store backing the whatsmeow device/session DB |
| `github.com/openai/openai-go/v3` | OpenAI SDK v3 LLM client |
| `github.com/gurkankaymak/hocon` | HOCON config file parsing (`config.conf`) — the only configuration source |
| `github.com/skip2/go-qrcode` | QR code PNG generation for WhatsApp pairing, rendered inside the TUI |

Do not add new dependencies casually; prefer stdlib and existing modules.

## Directory Layout

```
cmd/zenith/main.go        Wiring, lifecycle, graceful shutdown
internal/config/          HOCON-only config loading + validation
internal/prompt/          Loads prompts/system.md; keeps the static prefix immutable for prompt caching
internal/history/         Per-user JSON chat history
internal/ai/              OpenAI SDK v3 client + prompt-cache optimization
internal/wa/              whatsmeow client, QR/pairing via TUI, message handler
internal/tui/             Bubble Tea v2 model/update/view + event channel bridge from WA/AI
prompts/system.md         System prompt markdown (loaded by internal/prompt)
data/                     Runtime data (gitignored): data/history/*.json, data/wa.db
```

### Configuration (Zero Env / HOCON-only)

- **There is no environment-variable configuration.** All settings come from a
  single HOCON file loaded by `internal/config` via
  `github.com/gurkankaymak/hocon`. Do not add `os.Getenv` anywhere.
- `config.conf` is gitignored (it holds secrets such as `openai.api_key`);
  copy `config.example.conf` to `config.conf` and fill in values. Missing or
  invalid fields fail fast at startup.
- WhatsApp QR pairing codes are generated with
  `github.com/skip2/go-qrcode` and rendered **inside the Bubble Tea v2 TUI**
  (as an image/ANSI QR). They must never be printed to stdout — stdout belongs
  to the TUI.

## Engineering Rules

### Prompt caching (highest-impact rule)

The OpenAI client relies on **prompt cache hits** for cost/latency. Preserve them:

- **Never** inject dynamic content into the system-prompt **prefix**: no
  timestamps, random IDs, per-request counters, or user-specific data before or
  inside `prompts/system.md`'s cached prefix.
- Keep `internal/prompt` loading producing a **byte-stable** static prefix; any
  dynamic context goes after it (or in the user turn), never inside it.
- Chat history is **append-only** until compaction. Do not rewrite, reorder, or
  reformat earlier turns — every mutation busts the cache for everything after it.
- Send a stable `PromptCacheKey` (e.g. per-user/conversation) so identical
  prefixes route to the same cache shard.
- Surface and log `CachedTokens` / `PromptTokens` (cache hit rate) via the TUI
  metrics and logs; regressions in hit rate are bugs, not noise.

### Concurrency & safety

- **No blocking calls in Bubble Tea `Update()`** — WA/AI work happens on
  goroutines; they communicate with the TUI through the event channel in
  `internal/tui`. `Update()` only applies events and returns commands.
- **Per-user locking**: JSON history files and in-flight AI requests are
  serialized per user (per-user mutex), so concurrent WhatsApp messages from the
  same user cannot interleave history writes or duplicate AI calls.
- History writes are atomic: write to a temp file, then rename; keep a bounded
  window (truncate old turns) to bound file size and prompt length.
- All goroutines and network calls accept `context.Context`; honor cancellation
  on shutdown (`cmd/zenith/main.go` wires graceful shutdown: stop WA client,
  drain TUI, cancel contexts).
- Sanitize WhatsApp JIDs before using them as filenames under
  `data/history/<sanitized_jid>.json`.

### Build & test

```sh
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go test ./...
```

Keep `CGO_ENABLED=0` — the project ships pure-Go binaries; do not introduce
cgo dependencies. `data/` is gitignored runtime state; never commit
`data/wa.db` or history files.

## Style

- Small, boring, idiomatic Go. Match existing package boundaries; don't leak
  whatsmeow/OpenAI types across `internal/wa` or `internal/ai` boundaries.
- Errors: wrap with context (`fmt.Errorf("...: %w")`); never swallow errors
  silently — route them to logs/TUI.
