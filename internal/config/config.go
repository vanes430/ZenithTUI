package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gurkankaymak/hocon"
)

// Config is the application configuration. All values come from the HOCON
// config file; there is intentionally no environment-variable fallback.
type Config struct {
	OpenAI      OpenAI
	CommandCode CommandCode
	WhatsApp    WhatsApp
	History     History
	Prompt      Prompt
	TUI         TUI
	Search      Search
	Tinyfish    Tinyfish
	Media       Media
	Sandbox     Sandbox
}

// Sandbox configures sandbox workspace quota and auto-cleanup. The whole
// section is optional: omitted values default to 10 MB / 24h.
type Sandbox struct {
	MaxMB        int
	TempTTLHours int
}

type CommandCode struct {
	Enabled         bool
	BaseURL         string
	APIKey          string
	Model           string
	ModelPeakTime   string
	ModelOffPeak    string
	ReasoningEffort string
}

type Media struct {
	BaseURL string
	APIKey  string
	Model   string
}

type OpenAI struct {
	APIKey               string
	BaseURL              string
	Model                string
	MaxTokens            int
	PromptCacheKeyPrefix string
	ReasoningEffort      string
}

type WhatsApp struct {
	DBPath     string
	DebounceMS int
	QRSize     string
}

type History struct {
	Dir                    string
	MaxMessages            int
	CompactThresholdTokens int
	CompactKeepTokens      int
}

type Prompt struct {
	SystemFile string
}

type TUI struct {
	MaxLogs int
}

type Search struct {
	URL    string
	APIKey string
	Model  string
}

type Tinyfish struct {
	APIKey string
}

// Load reads and validates the HOCON configuration from path.
func Load(path string) (*Config, error) {
	cfg, err := hocon.ParseResourceUnresolved(path)
	if err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if cfg, err = cfg.Resolve(); err != nil {
		return nil, fmt.Errorf("config: resolve %s: %w", path, err)
	}

	c := &Config{
		OpenAI: OpenAI{
			APIKey:               cfg.GetString("openai.api_key"),
			BaseURL:              cfg.GetString("openai.base_url"),
			Model:                cfg.GetString("openai.model"),
			MaxTokens:            cfg.GetInt("openai.max_tokens"),
			PromptCacheKeyPrefix: cfg.GetString("openai.prompt_cache_key_prefix"),
			ReasoningEffort:      cfg.GetString("openai.reasoning_effort"),
		},
		CommandCode: CommandCode{
			Enabled:         cfg.GetBoolean("command_code.enabled"),
			BaseURL:         cfg.GetString("command_code.base_url"),
			APIKey:          cfg.GetString("command_code.api_key"),
			Model:           cfg.GetString("command_code.model"),
			ModelPeakTime:   cfg.GetString("command_code.model_peak_time"),
			ModelOffPeak:    cfg.GetString("command_code.model_off_peak"),
			ReasoningEffort: cfg.GetString("command_code.reasoning_effort"),
		},
		WhatsApp: WhatsApp{
			DBPath:     cfg.GetString("whatsapp.db_path"),
			DebounceMS: cfg.GetInt("whatsapp.debounce_ms"),
			QRSize:     cfg.GetString("whatsapp.qr_size"),
		},
		History: History{
			Dir:                    cfg.GetString("history.dir"),
			MaxMessages:            cfg.GetInt("history.max_messages"),
			CompactThresholdTokens: hoconIntDefault(cfg, "history.compact_threshold_tokens", 100000),
			CompactKeepTokens:      hoconIntDefault(cfg, "history.compact_keep_tokens", 20000),
		},
		Prompt: Prompt{
			SystemFile: cfg.GetString("prompt.system_file"),
		},
		TUI: TUI{
			MaxLogs: cfg.GetInt("tui.max_logs"),
		},
		Search: Search{
			URL:    cfg.GetString("search.url"),
			APIKey: cfg.GetString("search.api_key"),
			Model:  cfg.GetString("search.model"),
		},
		Tinyfish: Tinyfish{
			APIKey: cfg.GetString("tinyfish.api_key"),
		},
		Media: Media{
			BaseURL: cfg.GetString("media.base_url"),
			APIKey:  cfg.GetString("media.api_key"),
			Model:   cfg.GetString("media.model"),
		},
		Sandbox: Sandbox{
			MaxMB:        hoconIntDefault(cfg, "sandbox.max_mb", 10),
			TempTTLHours: hoconIntDefault(cfg, "sandbox.temp_ttl_hours", 24),
		},
	}

	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Save validates c, formats a clean HOCON file with all sections, and
// writes it atomically to path (temp file in the same directory, fsync, then
// rename).
func Save(path string, c *Config) error {
	if c == nil {
		return fmt.Errorf("config: nil config")
	}
	if err := c.validate(); err != nil {
		return err
	}
	data := formatHOCON(c)

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("config: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.WriteString(data); err != nil {
		cleanup()
		return fmt.Errorf("config: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("config: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("config: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("config: rename temp file: %w", err)
	}
	return nil
}

// formatHOCON renders c as clean, sectioned HOCON.
func formatHOCON(c *Config) string {
	var b strings.Builder
	b.WriteString("openai {\n")
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(c.OpenAI.APIKey))
	fmt.Fprintf(&b, "  base_url = %s\n", strconv.Quote(c.OpenAI.BaseURL))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(c.OpenAI.Model))
	fmt.Fprintf(&b, "  max_tokens = %d\n", c.OpenAI.MaxTokens)
	fmt.Fprintf(&b, "  prompt_cache_key_prefix = %s\n", strconv.Quote(c.OpenAI.PromptCacheKeyPrefix))
	fmt.Fprintf(&b, "  reasoning_effort = %s\n", strconv.Quote(c.OpenAI.ReasoningEffort))
	b.WriteString("}\n\n")

	b.WriteString("command_code {\n")
	fmt.Fprintf(&b, "  enabled = %t\n", c.CommandCode.Enabled)
	fmt.Fprintf(&b, "  base_url = %s\n", strconv.Quote(c.CommandCode.BaseURL))
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(c.CommandCode.APIKey))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(c.CommandCode.Model))
	fmt.Fprintf(&b, "  model_peak_time = %s\n", strconv.Quote(c.CommandCode.ModelPeakTime))
	fmt.Fprintf(&b, "  model_off_peak = %s\n", strconv.Quote(c.CommandCode.ModelOffPeak))
	fmt.Fprintf(&b, "  reasoning_effort = %s\n", strconv.Quote(c.CommandCode.ReasoningEffort))
	b.WriteString("}\n\n")

	b.WriteString("whatsapp {\n")
	fmt.Fprintf(&b, "  db_path = %s\n", strconv.Quote(c.WhatsApp.DBPath))
	fmt.Fprintf(&b, "  debounce_ms = %d\n", c.WhatsApp.DebounceMS)
	fmt.Fprintf(&b, "  qr_size = %s\n", strconv.Quote(c.WhatsApp.QRSize))
	b.WriteString("}\n\n")

	b.WriteString("history {\n")
	fmt.Fprintf(&b, "  dir = %s\n", strconv.Quote(c.History.Dir))
	fmt.Fprintf(&b, "  max_messages = %d\n", c.History.MaxMessages)
	fmt.Fprintf(&b, "  compact_threshold_tokens = %d\n", c.History.CompactThresholdTokens)
	fmt.Fprintf(&b, "  compact_keep_tokens = %d\n", c.History.CompactKeepTokens)
	b.WriteString("}\n\n")

	b.WriteString("prompt {\n")
	fmt.Fprintf(&b, "  system_file = %s\n", strconv.Quote(c.Prompt.SystemFile))
	b.WriteString("}\n\n")

	b.WriteString("tui {\n")
	fmt.Fprintf(&b, "  max_logs = %d\n", c.TUI.MaxLogs)
	b.WriteString("}\n\n")

	b.WriteString("search {\n")
	fmt.Fprintf(&b, "  url = %s\n", strconv.Quote(c.Search.URL))
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(c.Search.APIKey))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(c.Search.Model))
	b.WriteString("}\n\n")

	b.WriteString("tinyfish {\n")
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(c.Tinyfish.APIKey))
	b.WriteString("}\n\n")

	b.WriteString("media {\n")
	fmt.Fprintf(&b, "  base_url = %s\n", strconv.Quote(c.Media.BaseURL))
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(c.Media.APIKey))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(c.Media.Model))
	b.WriteString("}\n\n")

	b.WriteString("sandbox {\n")
	sandbox := c.Sandbox
	if sandbox.MaxMB <= 0 {
		sandbox.MaxMB = 10
	}
	if sandbox.TempTTLHours <= 0 {
		sandbox.TempTTLHours = 24
	}
	fmt.Fprintf(&b, "  max_mb = %d\n", sandbox.MaxMB)
	fmt.Fprintf(&b, "  temp_ttl_hours = %d\n", sandbox.TempTTLHours)
	b.WriteString("}\n")
	return b.String()
}

// hoconIntDefault returns the integer at key, or def when the key is absent
// (which hocon reports as 0). Negative explicit values are preserved so
// validation can reject them.
func hoconIntDefault(cfg *hocon.Config, key string, def int) int {
	if v, err := cfg.GetIntE(key); err == nil {
		if v == 0 {
			return def
		}
		return v
	}
	return def
}

func (c *Config) validate() error {
	if c.OpenAI.APIKey == "" {
		return fmt.Errorf("config: openai.api_key must not be empty")
	}
	if c.OpenAI.Model == "" {
		return fmt.Errorf("config: openai.model must not be empty")
	}
	if c.OpenAI.MaxTokens < 0 {
		return fmt.Errorf("config: openai.max_tokens must be >= 0")
	}
	if c.OpenAI.PromptCacheKeyPrefix == "" {
		return fmt.Errorf("config: openai.prompt_cache_key_prefix must not be empty")
	}
	if c.CommandCode.Enabled {
		if c.CommandCode.APIKey == "" {
			return fmt.Errorf("config: command_code.api_key must not be empty when enabled")
		}
		if c.CommandCode.BaseURL == "" {
			return fmt.Errorf("config: command_code.base_url must not be empty when enabled")
		}
		if c.CommandCode.Model == "" && c.CommandCode.ModelPeakTime == "" && c.CommandCode.ModelOffPeak == "" {
			return fmt.Errorf("config: command_code.model must not be empty when enabled (or set model_peak_time / model_off_peak)")
		}
	}
	if c.WhatsApp.DBPath == "" {
		return fmt.Errorf("config: whatsapp.db_path must not be empty")
	}
	if c.WhatsApp.DebounceMS < 0 {
		return fmt.Errorf("config: whatsapp.debounce_ms must be >= 0")
	}
	if c.WhatsApp.QRSize == "" {
		c.WhatsApp.QRSize = "300x300"
	}
	if c.History.Dir == "" {
		return fmt.Errorf("config: history.dir must not be empty")
	}
	if c.History.MaxMessages < 0 {
		return fmt.Errorf("config: history.max_messages must be >= 0")
	}
	if c.History.CompactThresholdTokens < 0 {
		return fmt.Errorf("config: history.compact_threshold_tokens must be >= 0")
	}
	if c.History.CompactKeepTokens < 0 {
		return fmt.Errorf("config: history.compact_keep_tokens must be >= 0")
	}
	if c.Prompt.SystemFile == "" {
		return fmt.Errorf("config: prompt.system_file must not be empty")
	}
	if c.TUI.MaxLogs < 1 {
		return fmt.Errorf("config: tui.max_logs must be >= 1")
	}
	// Sandbox values are optional (omitted -> defaults in Load); an explicit
	// negative is still rejected.
	if c.Sandbox.MaxMB < 0 {
		return fmt.Errorf("config: sandbox.max_mb must be >= 0")
	}
	if c.Sandbox.TempTTLHours < 0 {
		return fmt.Errorf("config: sandbox.temp_ttl_hours must be >= 0")
	}
	return nil
}
