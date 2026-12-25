package config

import (
	"fmt"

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
			CompactThresholdTokens: hoconIntegerWithDefault(cfg, "history.compact_threshold_tokens", 100000),
			CompactKeepTokens:      hoconIntegerWithDefault(cfg, "history.compact_keep_tokens", 20000),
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
			MaxMB:        hoconIntegerWithDefault(cfg, "sandbox.max_mb", 10),
			TempTTLHours: hoconIntegerWithDefault(cfg, "sandbox.temp_ttl_hours", 24),
		},
	}

	if err := c.validateConfig(); err != nil {
		return nil, err
	}
	return c, nil
}
