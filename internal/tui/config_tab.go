package tui

import (
	"fmt"
	"image/color"
	"reflect"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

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

// Config form row kinds.
const (
	configRowBlank = iota
	configRowSection
	configRowField
)

// configRow is one visual row of the Config form: a blank spacer, a section
// header, or an editable field row.
type configRow struct {
	idx      int
	kind     int
	section  string
	fieldIdx int
}

var configRows = buildConfigRows()

// buildConfigRows assembles the Config form's visual rows, inserting section
// headers and blank spacers between sections.
func buildConfigRows() []configRow {
	rows := make([]configRow, 0, len(configFieldDefs)+9)
	lastSection := ""
	for i, def := range configFieldDefs {
		if def.section != lastSection {
			if lastSection != "" {
				rows = append(rows, configRow{idx: len(rows), kind: configRowBlank, fieldIdx: -1})
			}
			rows = append(rows, configRow{idx: len(rows), kind: configRowSection, section: def.section, fieldIdx: -1})
			lastSection = def.section
		}
		rows = append(rows, configRow{idx: len(rows), kind: configRowField, section: def.section, fieldIdx: i})
	}
	return rows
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

// handleConfigKey handles key presses while the Config tab is active. Typing
// edits the focused field and never reaches the Dashboard console input.
func (m Model) handleConfigKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isCopyKey(msg) {
		return m.copyConfigField()
	}
	if msg.Keystroke() == "ctrl+r" ||
		(msg.Mod&tea.ModCtrl != 0 && (msg.Code == 'r' || msg.Code == 'R' || msg.Text == "r" || msg.Text == "R")) {
		m.configRevealSecret = !m.configRevealSecret
		return m, nil
	}
	focusedValid := m.configFocus >= 0 && m.configFocus < len(m.configFields)
	if focusedValid {
		f := &m.configFields[m.configFocus]
		if f.isBool {
			switch msg.String() {
			case "space", "left", "right", "enter":
				f.value = toggleConfigBoolValue(f.value)
				m.configDirty = true
				return m, nil
			}
			if msg.Text == " " {
				f.value = toggleConfigBoolValue(f.value)
				m.configDirty = true
				return m, nil
			}
		} else if isConfigReasoningEffortKey(f.key) {
			switch msg.String() {
			case "left":
				f.value = cycleConfigReasoningEffortValue(f.value, -1)
				m.configDirty = true
				return m, nil
			case "right":
				f.value = cycleConfigReasoningEffortValue(f.value, 1)
				m.configDirty = true
				return m, nil
			}
		}
	}
	switch msg.String() {
	case "ctrl+s":
		return m, m.startConfigSave(false)
	case "up", "shift+tab":
		m.moveConfigFocus(-1)
		return m, nil
	case "down", "tab":
		m.moveConfigFocus(1)
		return m, nil
	case "pgup":
		m.configScroll = clampInt(m.configScroll-m.configPageStep(), 0, m.configScrollLimit())
		return m, nil
	case "pgdown":
		m.configScroll = clampInt(m.configScroll+m.configPageStep(), 0, m.configScrollLimit())
		return m, nil
	case "ctrl+u":
		if focusedValid {
			f := &m.configFields[m.configFocus]
			if !f.isBool && !isConfigReasoningEffortKey(f.key) && f.value != "" {
				f.value = ""
				m.configDirty = true
			}
		}
		return m, nil
	case "backspace":
		if focusedValid {
			f := &m.configFields[m.configFocus]
			if !f.isBool && !isConfigReasoningEffortKey(f.key) && f.value != "" {
				r := []rune(f.value)
				f.value = string(r[:len(r)-1])
				m.configDirty = true
			}
		}
		return m, nil
	}
	if msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && msg.Text != "" && focusedValid {
		f := &m.configFields[m.configFocus]
		if f.isBool || isConfigReasoningEffortKey(f.key) {
			return m, nil
		}
		var b strings.Builder
		for _, r := range msg.Text {
			if !unicode.IsControl(r) {
				b.WriteRune(r)
			}
		}
		if b.Len() > 0 {
			f.value += b.String()
			m.configDirty = true
		}
	}
	return m, nil
}

// handleConfigPaste inserts pasted text (flattened to one line) at the end
// of the focused field, where the Config cursor always sits, and marks the
// form dirty.
func (m Model) handleConfigPaste(content string) (tea.Model, tea.Cmd) {
	if m.configFocus < 0 || m.configFocus >= len(m.configFields) {
		return m, nil
	}
	if f := m.configFields[m.configFocus]; f.isBool || isConfigReasoningEffortKey(f.key) {
		return m, nil
	}
	flat := flattenPaste(content)
	if flat == "" {
		return m, nil
	}
	m.configFields[m.configFocus].value += flat
	m.configDirty = true
	return m, nil
}

// copyConfigField copies the focused field's value to the clipboard.
func (m Model) copyConfigField() (tea.Model, tea.Cmd) {
	if m.configFocus < 0 || m.configFocus >= len(m.configFields) {
		return m, nil
	}
	m.configStatus = "✓ Copied field value"
	m.configStatusErr = false
	return m, tea.SetClipboard(m.configFields[m.configFocus].value)
}

// handleConfigRightClick copies the focused field's value when right-clicking
// inside the Config panel (mirrors the Logs right-click copy).
func (m Model) handleConfigRightClick(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseRight {
		return m, nil
	}
	x, y, w, h := m.configPanelBounds()
	if msg.X < x || msg.X >= x+w || msg.Y < y || msg.Y >= y+h {
		return m, nil
	}
	return m.copyConfigField()
}

// handleConfigMouse handles left-click releases on the Config tab: the
// Save/Reload/Save & Restart pills and the editable field rows.
func (m Model) handleConfigMouse(msg tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	for _, p := range m.configPills() {
		if msg.Y == p.hit.y && msg.X >= p.hit.x && msg.X < p.hit.x+p.hit.w {
			switch p.action {
			case "reload":
				if m.guardDiscardUnsaved("reload") {
					return m, m.startConfigLoad()
				}
			case "save":
				return m, m.startConfigSave(false)
			case "restart":
				return m, m.startConfigSave(true)
			}
			return m, nil
		}
	}
	px, py, pw, ph := m.configPanelBounds()
	ix, iy, iw, ih := px+1, py+1, pw-2, ph-2
	if iw > 0 && ih > 0 && msg.X >= ix && msg.X < ix+iw && msg.Y >= iy && msg.Y < iy+ih {
		row := m.configScroll + (msg.Y - iy)
		for _, r := range configRows {
			if r.idx == row && r.kind == configRowField && r.fieldIdx >= 0 && r.fieldIdx < len(m.configFields) {
				if m.configFocus != r.fieldIdx {
					m.configRevealSecret = false
				}
				m.configFocus = r.fieldIdx
				m.ensureConfigFocusVisible()
				break
			}
		}
	}
	return m, nil
}

// handleConfigWheel scrolls the Config form with the mouse wheel.
func (m Model) handleConfigWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if msg.Y < tabH {
		return m, nil
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		m.configScroll = clampInt(m.configScroll-3, 0, m.configScrollLimit())
	case tea.MouseWheelDown:
		m.configScroll = clampInt(m.configScroll+3, 0, m.configScrollLimit())
	}
	return m, nil
}

// moveConfigFocus moves field focus by delta, wrapping at the ends, and
// scrolls the form so the focused row stays visible.
func (m *Model) moveConfigFocus(delta int) {
	n := len(m.configFields)
	if n == 0 {
		return
	}
	next := (m.configFocus + delta + n) % n
	if next != m.configFocus {
		m.configRevealSecret = false
	}
	m.configFocus = next
	m.ensureConfigFocusVisible()
}

// ensureConfigFocusVisible adjusts configScroll so the focused field row is
// inside the visible Config content area.
func (m *Model) ensureConfigFocusVisible() {
	_, ih := m.configInnerSize()
	if ih <= 0 {
		return
	}
	row := 0
	for _, r := range configRows {
		if r.kind == configRowField && r.fieldIdx == m.configFocus {
			row = r.idx
			break
		}
	}
	if row < m.configScroll {
		m.configScroll = row
	}
	if row >= m.configScroll+ih {
		m.configScroll = row - ih + 1
	}
	m.configScroll = clampInt(m.configScroll, 0, max(0, len(configRows)-ih))
}

// configPanelBounds returns the outer rectangle of the Config panel.
func (m Model) configPanelBounds() (x, y, w, h int) {
	w = m.width
	if w <= 0 {
		w = 120
	}
	h = m.height
	if h <= 0 {
		h = 40
	}
	h -= tabH + m.footerHeight()
	if h < 0 {
		h = 0
	}
	return 0, tabH, w, h
}

// configInnerSize returns the usable Config content width and height.
func (m Model) configInnerSize() (iw, ih int) {
	_, _, w, h := m.configPanelBounds()
	if w < 3 || h < 2 {
		return 0, 0
	}
	return w - 2, h - 2
}

// configScrollLimit returns the maximum Config scroll offset.
func (m Model) configScrollLimit() int {
	_, ih := m.configInnerSize()
	if ih <= 0 {
		return 0
	}
	return max(0, len(configRows)-ih)
}

// configPageStep is the number of lines pgup/pgdown scroll the Config panel.
func (m Model) configPageStep() int {
	_, ih := m.configInnerSize()
	step := ih / 2
	if step < 1 {
		step = 1
	}
	return step
}

// configPill is one action pill on the Config panel's bottom border.
type configPill struct {
	action   string
	rendered string
	hit      btnHit
}

// configPills renders the Save, Reload, and Save & Restart pills right-aligned
// on the Config panel's bottom border and returns their exact screen hit boxes.
func (m Model) configPills() []configPill {
	x, y, w, h := m.configPanelBounds()
	if w < 2 || h < 2 {
		return nil
	}
	saveFg := cDim
	if m.configDirty {
		saveFg = cEmerald
	}
	defs := []struct {
		label  string
		action string
		fg     color.Color
	}{
		{"Save", "save", saveFg},
		{"Reload", "reload", cIndigo},
		{"Save & Restart", "restart", cAmber},
	}
	rendered := make([]string, len(defs))
	total := 0
	for i, d := range defs {
		rendered[i] = renderPill(cPillBg, d.fg, false, d.label)
		total += lipgloss.Width(rendered[i])
		if i > 0 {
			total++
		}
	}
	by := y + h - 1
	cursor := x + w - 1 - total
	if cursor < x+1 {
		cursor = x + 1
	}
	var pills []configPill
	for i, d := range defs {
		pw := lipgloss.Width(rendered[i])
		if cursor+pw > x+w-1 {
			continue
		}
		pills = append(pills, configPill{
			action:   d.action,
			rendered: rendered[i],
			hit:      btnHit{x: cursor, y: by, w: pw},
		})
		cursor += pw + 1
	}
	return pills
}

// renderConfig draws the full-screen Config panel as an interactive form.
func (m Model) renderConfig(g *grid, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	title := ""
	titleFg := cMuted
	if m.configDirty {
		title = "* Unsaved changes"
		titleFg = cAmber
	}
	ix, iy, iw, ih := g.panelPill(x, y, w, h, title, cPillBg, titleFg, false)
	if m.configStatus != "" {
		style := lipgloss.NewStyle().Foreground(cEmerald)
		if m.configStatusErr {
			style = lipgloss.NewStyle().Foreground(cRose)
		}
		g.put(x+2, y+h-1, truncateStyled(style.Render(m.configStatus), max(0, w-4)))
	}
	for _, p := range m.configPills() {
		g.put(p.hit.x, p.hit.y, p.rendered)
	}
	if iw <= 0 || ih <= 0 {
		return
	}
	if m.configErr != "" {
		msg := lipgloss.NewStyle().Foreground(cRose).Render("config error: " + sanitizeText(m.configErr))
		g.put(ix, iy, fitStyled(msg, iw))
		return
	}
	if !m.configLoaded {
		g.put(ix, iy, fitStyled(dimHint.Render("config not loaded"), iw))
		return
	}
	if len(m.configFields) == 0 {
		g.put(ix, iy, fitStyled(dimHint.Render("no config fields"), iw))
		return
	}
	scroll := clampInt(m.configScroll, 0, max(0, len(configRows)-ih))
	// Scroll indicator ("↑/↓ more" in cDim) on the bottom-left of the panel
	// border, so a bottom-border status message never overlaps it.
	if len(configRows) > ih {
		above := scroll > 0
		below := scroll+ih < len(configRows)
		indicator := ""
		switch {
		case above && below:
			indicator = "↑/↓ more"
		case above:
			indicator = "↑ more"
		case below:
			indicator = "↓ more"
		}
		if indicator != "" {
			styled := lipgloss.NewStyle().Foreground(cDim).Render(indicator)
			if maxW := w - 4; maxW > 0 {
				if lipgloss.Width(styled) > maxW {
					styled = truncateStyled(styled, maxW)
				}
				g.put(x+2, y+h-1, styled)
			}
		}
	}
	labelW := configLabelWidth(iw)
	for row := range ih {
		idx := scroll + row
		if idx >= len(configRows) {
			break
		}
		r := configRows[idx]
		switch r.kind {
		case configRowSection:
			g.put(ix, iy+row, fitStyled(sectionDivider(r.section, iw), iw))
		case configRowField:
			if r.fieldIdx < len(m.configFields) {
				g.put(ix, iy+row, fitStyled(m.renderConfigField(r.fieldIdx, labelW, iw), iw))
			}
		}
	}
}

// configLabelWidth returns the label column width for the Config form.
func configLabelWidth(iw int) int {
	maxKey := 0
	for _, d := range configFieldDefs {
		if n := lipgloss.Width(d.key); n > maxKey {
			maxKey = n
		}
	}
	if maxKey > iw/3 {
		maxKey = iw / 3
	}
	if maxKey > iw-8 {
		maxKey = max(0, iw-8)
	}
	if maxKey < 0 {
		maxKey = 0
	}
	return maxKey
}

// renderConfigField renders one labeled input row. The focused field uses
// calm text with a subtle border and a soft block cursor.
func (m Model) renderConfigField(fieldIdx, labelW, iw int) string {
	f := m.configFields[fieldIdx]
	focused := fieldIdx == m.configFocus

	prefix := "  "
	labelStyle := lipgloss.NewStyle().Foreground(cMuted)
	if focused {
		prefix = lipgloss.NewStyle().Foreground(cIndigo).Render("▌ ")
		labelStyle = lipgloss.NewStyle().Foreground(cBright)
	}
	label := fitStyled(labelStyle.Render(truncateStyled(f.key, labelW)), labelW)

	boxW := iw - labelW - 1 - 2
	if boxW < 4 {
		return prefix + label
	}
	innerW := boxW - 2
	bg := cSurface
	borderStyle := lipgloss.NewStyle().Foreground(cBorder)
	textStyle := lipgloss.NewStyle().Foreground(cText).Background(bg)
	if focused {
		bg = cPillBg
		borderStyle = lipgloss.NewStyle().Foreground(cDim)
		textStyle = lipgloss.NewStyle().Foreground(cBright).Background(bg)
	}
	bgStyle := lipgloss.NewStyle().Background(bg)

	isEnum := isConfigReasoningEffortKey(f.key)
	typed := f.isBool || isEnum
	displayStyle := textStyle
	display := f.value
	switch {
	case f.isBool:
		if b, err := strconv.ParseBool(strings.TrimSpace(f.value)); err == nil && b {
			display = "[x] true"
			displayStyle = lipgloss.NewStyle().Foreground(cEmerald).Background(bg)
		} else {
			display = "[ ] false"
			displayStyle = lipgloss.NewStyle().Foreground(cMuted).Background(bg)
		}
	case isEnum:
		// Always show cycle arrows so the value reads as a selector; the
		// styled content below recolors them (dim unfocused, bright focused).
		display = "◀ " + f.value + " ▶"
	case isConfigSecretKey(f.key) && !m.configRevealSecret:
		display = maskConfigSecretValue(f.value)
	}
	value := sanitizeConfigLine(display)
	var content string
	if isEnum && innerW >= 6 {
		// Cycle arrows: dim when unfocused, accent when focused.
		arrowFg := color.Color(cDim)
		if focused {
			arrowFg = cIndigo
		}
		arrowStyle := lipgloss.NewStyle().Foreground(arrowFg).Background(bg)
		val := tailFit(sanitizeConfigLine(f.value), innerW-4)
		pad := max(0, innerW-4-lipgloss.Width(val))
		content = arrowStyle.Render("◀ ") + displayStyle.Render(val) +
			arrowStyle.Render(" ▶") + bgStyle.Render(strings.Repeat(" ", pad))
	} else if focused && !typed {
		cursor := lipgloss.NewStyle().Foreground(cIndigo).Background(bg).Render("█")
		cursorW := lipgloss.Width(cursor)
		avail := max(0, innerW-cursorW)
		vis := tailFit(value, avail)
		pad := max(0, innerW-lipgloss.Width(vis)-cursorW)
		content = displayStyle.Render(vis) + cursor + bgStyle.Render(strings.Repeat(" ", pad))
	} else {
		vis := tailFit(value, innerW)
		pad := max(0, innerW-lipgloss.Width(vis))
		content = displayStyle.Render(vis) + bgStyle.Render(strings.Repeat(" ", pad))
	}
	box := borderStyle.Render("│") + content + borderStyle.Render("│")
	return prefix + label + " " + box
}

// tailFit returns the rightmost portion of s that fits in n columns, so the
// cursor and the end of a long value stay visible.
func tailFit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= n {
		return s
	}
	rs := []rune(s)
	w := 0
	i := len(rs)
	for i > 0 {
		rw := lipgloss.Width(string(rs[i-1]))
		if w+rw > n {
			break
		}
		w += rw
		i--
	}
	return string(rs[i:])
}

// sanitizeConfigLine expands tabs and strips terminal control sequences so a
// config line renders on exactly one row without breaking the grid.
func sanitizeConfigLine(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\t", "    ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\r' || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
