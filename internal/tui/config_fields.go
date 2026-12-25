package tui

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode"

	"zenith-tui/internal/config"
)

// configFieldDefinition describes one editable Config form field.
type configFieldDefinition struct {
	section string
	key     string
	isInt   bool
	isBool  bool
}

// configField is an editable form field with its current value.
type configField struct {
	configFieldDefinition
	value string
}

// configFieldDefinitions is derived by reflection from config.Config so the form
// stays in sync whenever exported struct fields are added or removed.
var configFieldDefinitions = buildConfigFieldDefinitions()

// buildConfigFieldDefinitions walks config.Config: each exported struct field is a
// section, and its exported string, int, and bool fields are the editable
// keys. Go CamelCase names become snake_case HOCON names.
func buildConfigFieldDefinitions() []configFieldDefinition {
	t := reflect.TypeOf(config.Config{})
	defs := make([]configFieldDefinition, 0, 32)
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
			def := configFieldDefinition{section: sectionName, key: camelToSnake(key.Name)}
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
	fields := make([]configField, 0, len(configFieldDefinitions))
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
			def := configFieldDefinition{section: sectionName, key: camelToSnake(key.Name)}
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
			fields = append(fields, configField{configFieldDefinition: def, value: value})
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
