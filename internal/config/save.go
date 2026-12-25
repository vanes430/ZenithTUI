package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gurkankaymak/hocon"
)

// Save validates c, formats a clean HOCON file with all sections, and
// writes it atomically to path (temp file in the same directory, fsync, then
// rename).
func Save(path string, c *Config) error {
	if c == nil {
		return fmt.Errorf("config: nil config")
	}
	if err := c.validateConfig(); err != nil {
		return err
	}
	data := formatHOCONConfig(c)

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

// formatHOCONConfig renders c as clean, sectioned HOCON.
func formatHOCONConfig(c *Config) string {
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

// hoconIntegerWithDefault returns the integer at key, or def when the key is
// absent (which hocon reports as 0). Negative explicit values are preserved so
// validation can reject them.
func hoconIntegerWithDefault(cfg *hocon.Config, key string, def int) int {
	if v, err := cfg.GetIntE(key); err == nil {
		if v == 0 {
			return def
		}
		return v
	}
	return def
}
