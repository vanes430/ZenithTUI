package config

import "fmt"

func (c *Config) validateConfig() error {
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
