package tui

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"zenith-tui/internal/config"
)

// configFieldDef describes one editable Config form field.
type configFieldDef struct {
	section string
	key     string
	isInt   bool
	isBool  bool
}

// configField is an editable form field with its current value.
type configField struct {
	configFieldDef
	value string
}

// configFieldDefs is derived by reflection from config.Config so the form
// stays in sync whenever exported struct fields are added or removed.
var configFieldDefs = buildConfigFieldDefs()

// buildConfigFieldDefs walks config.Config: each exported struct field is a
// section, and its exported string, int, and bool fields are the editable
// keys. Go CamelCase names become snake_case HOCON names.
func buildConfigFieldDefs() []configFieldDef {
	t := reflect.TypeOf(config.Config{})
	defs := make([]configFieldDef, 0, 32)
	for i := range t.NumField() {
		section := t.Field(i)
		if !section.IsExported() || section.Type.Kind() != reflect.Struct {
			continue
		}
		sectionName := camelToSnake(section.Name)
		for j := range section.Type.NumField() {
			key := section.Type.Field(j)
			if !key.IsExported() {
				continue
			}
			def := configFieldDef{section: sectionName, key: camelToSnake(key.Name)}
			switch key.Type.Kind() {
			case reflect.String:
			case reflect.Int:
				def.isInt = true
			case reflect.Bool:
				def.isBool = true
			default:
				continue
			}
			defs = append(defs, def)
		}
	}
	return defs
}

// camelToSnake converts a Go CamelCase identifier to snake_case, treating a
// run of uppercase letters as one acronym (APIKey -> api_key, BaseURL ->
// base_url, DebounceMS -> debounce_ms, QRSize -> qr_size,
// CompactThresholdTokens -> compact_threshold_tokens).
func camelToSnake(s string) string {
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i, r := range rs {
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := rs[i-1]
				nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) ||
					(unicode.IsUpper(prev) && nextLower) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// fieldsFromConfig converts a loaded Config into editable form fields by
// walking the struct values with reflection.
func fieldsFromConfig(c *config.Config) []configField {
	fields := make([]configField, 0, len(configFieldDefs))
	if c == nil {
		return fields
	}
	rv := reflect.ValueOf(c).Elem()
	rt := rv.Type()
	for i := range rt.NumField() {
		section := rt.Field(i)
		if !section.IsExported() || section.Type.Kind() != reflect.Struct {
			continue
		}
		sv := rv.Field(i)
		sectionName := camelToSnake(section.Name)
		for j := range section.Type.NumField() {
			key := section.Type.Field(j)
			if !key.IsExported() {
				continue
			}
			def := configFieldDef{section: sectionName, key: camelToSnake(key.Name)}
			fv := sv.Field(j)
			var value string
			switch key.Type.Kind() {
			case reflect.String:
				value = fv.String()
			case reflect.Int:
				def.isInt = true
				value = strconv.Itoa(int(fv.Int()))
			case reflect.Bool:
				def.isBool = true
				value = strconv.FormatBool(fv.Bool())
			default:
				continue
			}
			fields = append(fields, configField{configFieldDef: def, value: value})
		}
	}
	return fields
}

// configFromFields parses the form values into a Config by reflection.
// Integer and boolean fields are parsed here; validation happens in
// config.Save.
func configFromFields(fields []configField) (*config.Config, error) {
	c := &config.Config{}
	rv := reflect.ValueOf(c).Elem()
	for _, f := range fields {
		v := strings.TrimSpace(f.value)
		full := f.section + "." + f.key
		field, ok := configFieldByHOCON(rv, f.section, f.key)
		if !ok {
			continue
		}
		switch field.Kind() {
		case reflect.String:
			field.SetString(v)
		case reflect.Int:
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid integer %q", full, f.value)
			}
			field.SetInt(int64(n))
		case reflect.Bool:
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid boolean %q", full, f.value)
			}
			field.SetBool(b)
		}
	}
	return c, nil
}

// configFieldByHOCON resolves the settable field addressed by a snake_case
// section and key pair, reporting false when no matching field exists.
func configFieldByHOCON(rv reflect.Value, section, key string) (reflect.Value, bool) {
	rt := rv.Type()
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() || sf.Type.Kind() != reflect.Struct {
			continue
		}
		if camelToSnake(sf.Name) != section {
			continue
		}
		sv := rv.Field(i)
		st := sv.Type()
		for j := range st.NumField() {
			kf := st.Field(j)
			if !kf.IsExported() || camelToSnake(kf.Name) != key {
				continue
			}
			switch kf.Type.Kind() {
			case reflect.String, reflect.Int, reflect.Bool:
				return sv.Field(j), true
			}
		}
	}
	return reflect.Value{}, false
}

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
