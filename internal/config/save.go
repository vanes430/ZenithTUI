package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gurkankaymak/hocon"
)

// Save validates configuration, formats a clean HOCON file with all sections, and
// writes it atomically to path (temp file in the same directory, fsync, then
// rename).
func Save(path string, configuration *Config) error {
	if configuration == nil {
		return fmt.Errorf("config: nil config")
	}
	if err := configuration.validateConfig(); err != nil {
		return err
	}
	data := formatHOCONConfig(configuration)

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

// formatHOCONConfig renders configuration as clean, sectioned HOCON.
func formatHOCONConfig(configuration *Config) string {
	var b strings.Builder
	b.WriteString("openai {\n")
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(configuration.OpenAI.APIKey))
	fmt.Fprintf(&b, "  base_url = %s\n", strconv.Quote(configuration.OpenAI.BaseURL))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(configuration.OpenAI.Model))
	fmt.Fprintf(&b, "  max_tokens = %d\n", configuration.OpenAI.MaxTokens)
	fmt.Fprintf(&b, "  prompt_cache_key_prefix = %s\n", strconv.Quote(configuration.OpenAI.PromptCacheKeyPrefix))
	fmt.Fprintf(&b, "  reasoning_effort = %s\n", strconv.Quote(configuration.OpenAI.ReasoningEffort))
	b.WriteString("}\n\n")

	b.WriteString("command_code {\n")
	fmt.Fprintf(&b, "  enabled = %t\n", configuration.CommandCode.Enabled)
	fmt.Fprintf(&b, "  base_url = %s\n", strconv.Quote(configuration.CommandCode.BaseURL))
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(configuration.CommandCode.APIKey))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(configuration.CommandCode.Model))
	fmt.Fprintf(&b, "  model_peak_time = %s\n", strconv.Quote(configuration.CommandCode.ModelPeakTime))
	fmt.Fprintf(&b, "  model_off_peak = %s\n", strconv.Quote(configuration.CommandCode.ModelOffPeak))
	fmt.Fprintf(&b, "  reasoning_effort = %s\n", strconv.Quote(configuration.CommandCode.ReasoningEffort))
	b.WriteString("}\n\n")

	b.WriteString("whatsapp {\n")
	fmt.Fprintf(&b, "  db_path = %s\n", strconv.Quote(configuration.WhatsApp.DBPath))
	fmt.Fprintf(&b, "  debounce_ms = %d\n", configuration.WhatsApp.DebounceMS)
	fmt.Fprintf(&b, "  qr_size = %s\n", strconv.Quote(configuration.WhatsApp.QRSize))
	b.WriteString("}\n\n")

	b.WriteString("history {\n")
	fmt.Fprintf(&b, "  dir = %s\n", strconv.Quote(configuration.History.Dir))
	fmt.Fprintf(&b, "  max_messages = %d\n", configuration.History.MaxMessages)
	fmt.Fprintf(&b, "  compact_threshold_tokens = %d\n", configuration.History.CompactThresholdTokens)
	fmt.Fprintf(&b, "  compact_keep_tokens = %d\n", configuration.History.CompactKeepTokens)
	b.WriteString("}\n\n")

	b.WriteString("prompt {\n")
	fmt.Fprintf(&b, "  system_file = %s\n", strconv.Quote(configuration.Prompt.SystemFile))
	b.WriteString("}\n\n")

	b.WriteString("tui {\n")
	fmt.Fprintf(&b, "  max_logs = %d\n", configuration.TUI.MaxLogs)
	b.WriteString("}\n\n")

	b.WriteString("search {\n")
	fmt.Fprintf(&b, "  url = %s\n", strconv.Quote(configuration.Search.URL))
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(configuration.Search.APIKey))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(configuration.Search.Model))
	b.WriteString("}\n\n")

	b.WriteString("tinyfish {\n")
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(configuration.Tinyfish.APIKey))
	b.WriteString("}\n\n")

	b.WriteString("media {\n")
	fmt.Fprintf(&b, "  base_url = %s\n", strconv.Quote(configuration.Media.BaseURL))
	fmt.Fprintf(&b, "  api_key = %s\n", strconv.Quote(configuration.Media.APIKey))
	fmt.Fprintf(&b, "  model = %s\n", strconv.Quote(configuration.Media.Model))
	b.WriteString("}\n\n")

	b.WriteString("sandbox {\n")
	sandbox := configuration.Sandbox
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

// hoconIntegerWithDefault returns the integer at key, or def when the key is
// absent (which hocon reports as 0). Negative explicit values are preserved so
// validation can reject them.
func hoconIntegerWithDefault(appConfig *hocon.Config, key string, def int) int {
	if v, err := appConfig.GetIntE(key); err == nil {
		if v == 0 {
			return def
		}
		return v
	}
	return def
}
