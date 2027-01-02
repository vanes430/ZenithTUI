package config

import "fmt"

func (configuration *Config) validateConfig() error {
	if configuration.OpenAI.APIKey == "" {
		return fmt.Errorf("config: openai.api_key must not be empty")
	}
	if configuration.OpenAI.Model == "" {
		return fmt.Errorf("config: openai.model must not be empty")
	}
	if configuration.OpenAI.MaxTokens < 0 {
		return fmt.Errorf("config: openai.max_tokens must be >= 0")
	}
	if configuration.OpenAI.MaxReplyTokens < 0 {
		return fmt.Errorf("config: openai.max_reply_tokens must be >= 0")
	}
	if configuration.OpenAI.MaxReplyTokens == 0 {
		configuration.OpenAI.MaxReplyTokens = 1000
	}
	if configuration.OpenAI.PromptCacheKeyPrefix == "" {
		return fmt.Errorf("config: openai.prompt_cache_key_prefix must not be empty")
	}
	if configuration.CommandCode.Enabled {
		if configuration.CommandCode.APIKey == "" {
			return fmt.Errorf("config: command_code.api_key must not be empty when enabled")
		}
		if configuration.CommandCode.BaseURL == "" {
			return fmt.Errorf("config: command_code.base_url must not be empty when enabled")
		}
		if configuration.CommandCode.Model == "" && configuration.CommandCode.ModelPeakTime == "" && configuration.CommandCode.ModelOffPeak == "" {
			return fmt.Errorf("config: command_code.model must not be empty when enabled (or set model_peak_time / model_off_peak)")
		}
	}
	if configuration.WhatsApp.DBPath == "" {
		return fmt.Errorf("config: whatsapp.db_path must not be empty")
	}
	if configuration.WhatsApp.DebounceMS < 0 {
		return fmt.Errorf("config: whatsapp.debounce_ms must be >= 0")
	}
	if configuration.WhatsApp.QRSize == "" {
		configuration.WhatsApp.QRSize = "300x300"
	}
	if configuration.History.Dir == "" {
		return fmt.Errorf("config: history.dir must not be empty")
	}
	if configuration.History.MaxMessages < 0 {
		return fmt.Errorf("config: history.max_messages must be >= 0")
	}
	if configuration.History.CompactThresholdTokens < 0 {
		return fmt.Errorf("config: history.compact_threshold_tokens must be >= 0")
	}
	if configuration.History.CompactKeepTokens < 0 {
		return fmt.Errorf("config: history.compact_keep_tokens must be >= 0")
	}
	if configuration.Prompt.SystemFile == "" {
		return fmt.Errorf("config: prompt.system_file must not be empty")
	}
	if configuration.TUI.MaxLogs < 1 {
		return fmt.Errorf("config: tui.max_logs must be >= 1")
	}
	// Sandbox values are optional (omitted -> defaults in Load); an explicit
	// negative is still rejected.
	if configuration.Sandbox.MaxMB < 0 {
		return fmt.Errorf("config: sandbox.max_mb must be >= 0")
	}
	if configuration.Sandbox.TempTTLHours < 0 {
		return fmt.Errorf("config: sandbox.temp_ttl_hours must be >= 0")
	}
	return nil
}
