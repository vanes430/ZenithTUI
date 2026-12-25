package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"zenith-tui/internal/config"
)

// configLoadedMsg carries the async result of loading the Config form.
type configLoadedMsg struct {
	fields []configField
	err    error
}

// configSavedMsg carries the async result of saving the Config form.
type configSavedMsg struct {
	restart bool
	err     error
}

// startConfigLoad resets the form navigation and launches an async config
// load so Update never blocks on disk I/O. It is called when the Config tab
// is opened and when [ ↻ Reload ] is clicked.
func (m *Model) startConfigLoad() tea.Cmd {
	m.configScroll = 0
	m.configFocus = 0
	m.configRevealSecret = false
	m.configDirty = false
	m.configErr = ""
	if m.configPath == "" {
		m.configErr = "config path not set"
		m.configFields = nil
		m.configLoaded = true
		m.configStatus = ""
		m.configStatusErr = false
		return nil
	}
	m.configStatus = "loading…"
	m.configStatusErr = false
	path := m.configPath
	return func() tea.Msg {
		cfg, err := config.Load(path)
		if err != nil {
			return configLoadedMsg{err: err}
		}
		return configLoadedMsg{fields: fieldsFromConfig(cfg)}
	}
}

// handleConfigLoaded applies a completed async config load.
func (m Model) handleConfigLoaded(msg configLoadedMsg) (tea.Model, tea.Cmd) {
	m.configLoaded = true
	m.configStatus = ""
	m.configStatusErr = false
	if msg.err != nil {
		m.configErr = msg.err.Error()
		m.configFields = nil
		return m, nil
	}
	m.configErr = ""
	m.configFields = msg.fields
	return m, nil
}

// startConfigSave launches an async save of the form so Update never blocks
// on disk I/O. Only the validation-free in-memory parse happens here;
// config.Save runs inside the tea.Cmd closure.
func (m *Model) startConfigSave(restart bool) tea.Cmd {
	m.configStatus = "saving…"
	m.configStatusErr = false
	path := m.configPath
	fields := append([]configField(nil), m.configFields...)
	return func() tea.Msg {
		if path == "" {
			return configSavedMsg{restart: restart, err: fmt.Errorf("config path not set")}
		}
		cfg, err := configFromFields(fields)
		if err != nil {
			return configSavedMsg{restart: restart, err: err}
		}
		if err := config.Save(path, cfg); err != nil {
			return configSavedMsg{restart: restart, err: err}
		}
		return configSavedMsg{restart: restart}
	}
}

// handleConfigSaved applies a completed async config save.
func (m Model) handleConfigSaved(msg configSavedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.configStatus = "✗ " + msg.err.Error()
		m.configStatusErr = true
		return m, nil
	}
	m.configDirty = false
	m.configStatus = "✓ Saved! Click Restart to apply"
	m.configStatusErr = false
	if msg.restart {
		if !m.guardBusyAction("restart") {
			return m, nil
		}
		return m.exitWith(ExitRestart)
	}
	return m, nil
}

// configReasoningEffortValues are the valid reasoning_effort values, in
// cycle order for Left/Right on that field.
var configReasoningEffortValues = []string{"none", "off", "minimal", "low", "medium", "high", "xhigh", "max"}

// isConfigSecretKey reports whether a field key names a secret (contains
// "api_key", case-insensitive).
func isConfigSecretKey(key string) bool {
	return strings.Contains(strings.ToLower(key), "api_key")
}

// isConfigReasoningEffortKey reports whether a field key is reasoning_effort.
func isConfigReasoningEffortKey(key string) bool {
	return strings.EqualFold(key, "reasoning_effort")
}

// maskConfigSecretValue masks a secret for display: first 4 + bullets +
// last 4 when longer than 10 runes, all bullets when non-empty and short,
// or empty when the value is empty.
func maskConfigSecretValue(value string) string {
	if value == "" {
		return ""
	}
	r := []rune(value)
	if len(r) > 10 {
		return string(r[:4]) + "••••••" + string(r[len(r)-4:])
	}
	return "••••••••"
}

// toggleConfigBoolValue flips a boolean string ("true" <-> "false").
func toggleConfigBoolValue(value string) string {
	b, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		b = false
	}
	return strconv.FormatBool(!b)
}

// cycleConfigReasoningEffortValue moves value by delta through
// configReasoningEffortValues, wrapping at the ends.
func cycleConfigReasoningEffortValue(value string, delta int) string {
	idx := -1
	for i, v := range configReasoningEffortValues {
		if strings.EqualFold(v, strings.TrimSpace(value)) {
			idx = i
			break
		}
	}
	if idx < 0 {
		if delta < 0 {
			return configReasoningEffortValues[len(configReasoningEffortValues)-1]
		}
		return configReasoningEffortValues[0]
	}
	n := len(configReasoningEffortValues)
	return configReasoningEffortValues[(idx+delta%n+n)%n]
}

// configFocusedFieldHint returns a concise hint for the currently focused
// field, shown at the front of the Config footer.
func (m Model) configFocusedFieldHint() string {
	if m.configFocus < 0 || m.configFocus >= len(m.configFields) {
		return ""
	}
	f := m.configFields[m.configFocus]
	switch {
	case isConfigSecretKey(f.key):
		if m.configRevealSecret {
			return f.key + ": revealed (Ctrl+R hide)"
		}
		return f.key + ": masked (Ctrl+R reveal)"
	case isConfigReasoningEffortKey(f.key):
		return f.key + ": ←/→ to cycle"
	case f.isBool:
		return f.key + ": Space to toggle"
	case f.isInt && strings.EqualFold(f.key, "max_tokens"):
		return "max_tokens: max output tokens (0 = default)"
	case f.isInt:
		return f.key + ": integer"
	default:
		return f.key + ": type to edit"
	}
}
