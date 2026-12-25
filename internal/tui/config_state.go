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
func (model *Model) startConfigLoad() tea.Cmd {
	model.configScroll = 0
	model.configFocus = 0
	model.configRevealSecret = false
	model.configDirty = false
	model.configErr = ""
	if model.configPath == "" {
		model.configErr = "config path not set"
		model.configFields = nil
		model.configLoaded = true
		model.configStatus = ""
		model.configStatusErr = false
		return nil
	}
	model.configStatus = "loading…"
	model.configStatusErr = false
	path := model.configPath
	return func() tea.Msg {
		configuration, err := config.Load(path)
		if err != nil {
			return configLoadedMsg{err: err}
		}
		return configLoadedMsg{fields: fieldsFromConfig(configuration)}
	}
}

// handleConfigLoaded applies a completed async config load.
func (model Model) handleConfigLoaded(message configLoadedMsg) (tea.Model, tea.Cmd) {
	model.configLoaded = true
	model.configStatus = ""
	model.configStatusErr = false
	if message.err != nil {
		model.configErr = message.err.Error()
		model.configFields = nil
		return model, nil
	}
	model.configErr = ""
	model.configFields = message.fields
	return model, nil
}

// startConfigSave launches an async save of the form so Update never blocks
// on disk I/O. Only the validation-free in-memory parse happens here;
// config.Save runs inside the tea.Cmd closure.
func (model *Model) startConfigSave(restart bool) tea.Cmd {
	model.configStatus = "saving…"
	model.configStatusErr = false
	path := model.configPath
	fields := append([]configField(nil), model.configFields...)
	return func() tea.Msg {
		if path == "" {
			return configSavedMsg{restart: restart, err: fmt.Errorf("config path not set")}
		}
		configuration, err := configFromFields(fields)
		if err != nil {
			return configSavedMsg{restart: restart, err: err}
		}
		if err := config.Save(path, configuration); err != nil {
			return configSavedMsg{restart: restart, err: err}
		}
		return configSavedMsg{restart: restart}
	}
}

// handleConfigSaved applies a completed async config save.
func (model Model) handleConfigSaved(message configSavedMsg) (tea.Model, tea.Cmd) {
	if message.err != nil {
		model.configStatus = "✗ " + message.err.Error()
		model.configStatusErr = true
		return model, nil
	}
	model.configDirty = false
	model.configStatus = "✓ Saved! Click Restart to apply"
	model.configStatusErr = false
	if message.restart {
		if !model.guardBusyAction("restart") {
			return model, nil
		}
		return model.exitWith(ExitRestart)
	}
	return model, nil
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
	runes := []rune(value)
	if len(runes) > 10 {
		return string(runes[:4]) + "••••••" + string(runes[len(runes)-4:])
	}
	return "••••••••"
}

// toggleConfigBoolValue flips a boolean string ("true" <-> "false").
func toggleConfigBoolValue(value string) string {
	enabled, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		enabled = false
	}
	return strconv.FormatBool(!enabled)
}

// cycleConfigReasoningEffortValue moves value by delta through
// configReasoningEffortValues, wrapping at the ends.
func cycleConfigReasoningEffortValue(value string, delta int) string {
	index := -1
	for i, candidate := range configReasoningEffortValues {
		if strings.EqualFold(candidate, strings.TrimSpace(value)) {
			index = i
			break
		}
	}
	if index < 0 {
		if delta < 0 {
			return configReasoningEffortValues[len(configReasoningEffortValues)-1]
		}
		return configReasoningEffortValues[0]
	}
	count := len(configReasoningEffortValues)
	return configReasoningEffortValues[(index+delta%count+count)%count]
}

// configFocusedFieldHint returns a concise hint for the currently focused
// field, shown at the front of the Config footer.
func (model Model) configFocusedFieldHint() string {
	if model.configFocus < 0 || model.configFocus >= len(model.configFields) {
		return ""
	}
	field := model.configFields[model.configFocus]
	switch {
	case isConfigSecretKey(field.key):
		if model.configRevealSecret {
			return field.key + ": revealed (Ctrl+R hide)"
		}
		return field.key + ": masked (Ctrl+R reveal)"
	case isConfigReasoningEffortKey(field.key):
		return field.key + ": ←/→ to cycle"
	case field.isBool:
		return field.key + ": Space to toggle"
	case field.isInt && strings.EqualFold(field.key, "max_tokens"):
		return "max_tokens: max output tokens (0 = default)"
	case field.isInt:
		return field.key + ": integer"
	default:
		return field.key + ": type to edit"
	}
}
