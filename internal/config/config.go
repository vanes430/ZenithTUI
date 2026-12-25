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
	appConfig, err := hocon.ParseResourceUnresolved(path)
	if err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if appConfig, err = appConfig.Resolve(); err != nil {
		return nil, fmt.Errorf("config: resolve %s: %w", path, err)
	}

	configuration := &Config{
		OpenAI: OpenAI{
			APIKey:               appConfig.GetString("openai.api_key"),
			BaseURL:              appConfig.GetString("openai.base_url"),
			Model:                appConfig.GetString("openai.model"),
			MaxTokens:            appConfig.GetInt("openai.max_tokens"),
			PromptCacheKeyPrefix: appConfig.GetString("openai.prompt_cache_key_prefix"),
			ReasoningEffort:      appConfig.GetString("openai.reasoning_effort"),
		},
		CommandCode: CommandCode{
			Enabled:         appConfig.GetBoolean("command_code.enabled"),
			BaseURL:         appConfig.GetString("command_code.base_url"),
			APIKey:          appConfig.GetString("command_code.api_key"),
			Model:           appConfig.GetString("command_code.model"),
			ModelPeakTime:   appConfig.GetString("command_code.model_peak_time"),
			ModelOffPeak:    appConfig.GetString("command_code.model_off_peak"),
			ReasoningEffort: appConfig.GetString("command_code.reasoning_effort"),
		},
		WhatsApp: WhatsApp{
			DBPath:     appConfig.GetString("whatsapp.db_path"),
			DebounceMS: appConfig.GetInt("whatsapp.debounce_ms"),
			QRSize:     appConfig.GetString("whatsapp.qr_size"),
		},
		History: History{
			Dir:                    appConfig.GetString("history.dir"),
			MaxMessages:            appConfig.GetInt("history.max_messages"),
			CompactThresholdTokens: hoconIntegerWithDefault(appConfig, "history.compact_threshold_tokens", 100000),
			CompactKeepTokens:      hoconIntegerWithDefault(appConfig, "history.compact_keep_tokens", 20000),
		},
		Prompt: Prompt{
			SystemFile: appConfig.GetString("prompt.system_file"),
		},
		TUI: TUI{
			MaxLogs: appConfig.GetInt("tui.max_logs"),
		},
		Search: Search{
			URL:    appConfig.GetString("search.url"),
			APIKey: appConfig.GetString("search.api_key"),
			Model:  appConfig.GetString("search.model"),
		},
		Tinyfish: Tinyfish{
			APIKey: appConfig.GetString("tinyfish.api_key"),
		},
		Media: Media{
			BaseURL: appConfig.GetString("media.base_url"),
			APIKey:  appConfig.GetString("media.api_key"),
			Model:   appConfig.GetString("media.model"),
		},
		Sandbox: Sandbox{
			MaxMB:        hoconIntegerWithDefault(appConfig, "sandbox.max_mb", 10),
			TempTTLHours: hoconIntegerWithDefault(appConfig, "sandbox.temp_ttl_hours", 24),
		},
	}

	if err := configuration.validateConfig(); err != nil {
		return nil, err
	}
	return configuration, nil
}
