# ZenithTUI

A pure-Go (`CGO_ENABLED=0`) WhatsApp AI bot with a full-screen Bubble Tea v2 terminal dashboard. Bridges WhatsApp messages (via `whatsmeow`) to OpenAI-compatible and Anthropic `/messages` LLM endpoints with prompt caching, per-user memory compaction, tool calling, image vision, and live monitoring.

## Features

- **Full-Screen Terminal Dashboard (Bubble Tea v2 + Lipgloss v2)**
  - GitHub Dark Default theme with rounded capsule pills (`…`)
  - 4 color-coded browser-style tabs:
    - **Dashboard:** Live Logs (filtering: `All`, `AI`, `WA`, `Err`, scrollbar, `[expand]`/`[collapse]`, in-app mouse drag-select copy), System & Bot stats (`Host RAM`, `Process RAM`, `Load`, `Uptime`, `Bot Number`, `Thread 1`/`Thread 2`, `FIFO`, `Prompt Cache Hit`, `Input`/`Output`/`Cached`, `Avg TPS`), Console input (no leading `/`), and 2×2 mouse-clickable buttons (`Restart`, `Quit`, `Reconnect`/`Connect`, `Disconnect`).
    - **Config:** Adaptive reflection-driven form editor for `config.conf` (`Save`, `Reload`, `Save & Restart`).
    - **Manage:** Per-user history management (`Compact`, `Delete`, `Refresh`) and WhatsApp group lock/unlock toggle showing real group names.
    - **Prompts:** Multi-line editor for `prompts/*.md` with live hot-reload (no restart required).
- **HOCON-Only Configuration (Zero Env)** — All settings live in `config.conf` (see `config.example.conf`).
- **Peak-Time / Off-Peak Model Switching** — Supports a dedicated `command_code` toggle that automatically switches between `model_peak_time` and `model_off_peak` based on UTC hours (`00:30–16:30 UTC` peak / `16:30–00:30 UTC` off-peak).
- **Strict Concurrency & Isolation**
  - Async 300ms read receipts (`MarkRead`) per incoming message.
  - Max 2 concurrent AI requests globally with strict FIFO queues per user.
  - Per-user DM (`data/history/<number>/`) and per-group-member (`data/history/<groupID>__<number>/`) isolated `history.json` + `memory.json`.
  - Pre-turn auto-compaction when estimated context exceeds `compact_threshold_tokens` (keeping the newest `compact_keep_tokens`).
  - Atomic JSON writes (temp file + `fsync` + rename).
- **Tools & Mini-Agents**
  - `send_progress` — intermediate quoted progress updates during multi-step tool calls.
  - **Long-Reply Guard** — final chat replies estimated over `openai.max_reply_tokens` (default 1000) are withheld from WhatsApp, returned to the model as a `<system_guard>` system message, and regenerated concisely (tools disabled, max 2 retries, then truncated); `send_progress` messages are capped tighter (300 tokens), and any remaining oversized outgoing text is truncated at the WhatsApp send layer as a last resort.
  - `browser_search` — web search cleaned by a dedicated search-cleaner mini-agent.
  - `browser_fetch` — URL extraction via TinyFish Fetch API cleaned by a fetch-cleaner mini-agent.
  - `image_vision` — image-only vision tool powered by Anthropic `/messages` (`data/temp/` scoped).
- **WhatsApp Access Control (`data/whitelist.json`)**
  - Admin commands: `/unlock`, `/lock` (groups), `/whitelist on|off` (DM only), `/whitelist add|del <number|@tag>`.
  - User command: `/reset` (resets only the sender's own DM or current group session + memory).
  - Outgoing `@<number>` mention detection and incoming `@<digits>` LID → phone resolution (`nyaruka/phonenumbers/v2`).
  - XML-wrapped `<incoming_message>` context with `<reply_on_message>` and no unrelated group chat leakage.

## Tech Stack

- Go **1.27.5** (`CGO_ENABLED=0`)
- `charm.land/bubbletea/v2` & `charm.land/lipgloss/v2`
- `go.mau.fi/whatsmeow` + `modernc.org/sqlite` (WAL + `busy_timeout`)
- `github.com/openai/openai-go/v3`
- `github.com/gurkankaymak/hocon`
- `github.com/nyaruka/phonenumbers/v2`

## Quick Start

```sh
cp config.example.conf config.conf
# Edit config.conf with your API keys and model settings

bash start.sh
```

`start.sh` builds `./zenith` with `CGO_ENABLED=0`, launches the TUI, automatically restarts on exit code `42` (the **Restart** button), exits cleanly on `0` (**Quit**), and prompts on unexpected crashes.

Manual build & vet:

```sh
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go build -o ./zenith ./cmd/zenith
```

## Server & TUI terpisah (ala OpenCode `serve`/`attach`)

Default `./zenith` tetap jalan seperti sebelumnya (supervisor: spawn/attach
server background via Unix socket `data/zenith.sock`, lalu tampilkan panel;
tutup panel tidak mematikan server).

Server HTTP mandiri (foreground, untuk attach dari terminal/mesin lain):

```sh
./zenith -mode serve -host 127.0.0.1 -port 4096
# bind non-localhost wajib password:
./zenith -mode serve -host 0.0.0.0 -port 4096 -password rahasia
```

TUI sebagai client murni ke server yang sedang jalan (tidak spawn/stop server):

```sh
./zenith -mode attach -server http://127.0.0.1:4096
./zenith -mode attach -server http://10.0.0.5:4096 -password rahasia
```

API HTTP: `GET /api/info`, `POST /api/rpc/{method}` (body = params JSON;
method: `ping`, `reconnect`, `disconnect`, `sessions`, `reset`, `compact`,
`reset_metrics`, `manage_data`, `toggle_group`, `shutdown`), dan stream
event SSE di `GET /event`. Server juga tetap mendengarkan Unix socket yang
sama (`-socket`), jadi panel lokal `supervisor`/`tui` bisa attach ke server
yang sama. Hentikan server lokal dengan `./zenith -mode stop`.

## Directory Layout

```text
cmd/zenith/main.go        Wiring, model selection, graceful shutdown
internal/config/          HOCON config load, validate, atomic save
internal/prompt/          Static & hot-reloadable prompt loader
internal/history/         Per-user/group JSON history & memory store
internal/ai/              OpenAI SDK v3 client, compaction, tools, Anthropic media vision
internal/wa/              whatsmeow client, whitelist, message XML, FIFO queue, logger
internal/tui/             Bubble Tea v2 dashboard (Dashboard, Config, Manage, Prompts)
prompts/                  Editable Markdown system prompts (hot-reloaded)
data/                     Runtime state (gitignored: wa.db, whitelist.json, history/, temp/)
```

## License

MIT
