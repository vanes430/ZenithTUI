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
	configType := reflect.TypeOf(config.Config{})
	definitions := make([]configFieldDefinition, 0, 32)
	for i := range configType.NumField() {
		section := configType.Field(i)
		if !section.IsExported() || section.Type.Kind() != reflect.Struct {
			continue
		}
		sectionName := camelToSnake(section.Name)
		for j := range section.Type.NumField() {
			key := section.Type.Field(j)
			if !key.IsExported() {
				continue
			}
			definition := configFieldDefinition{section: sectionName, key: camelToSnake(key.Name)}
			switch key.Type.Kind() {
			case reflect.String:
			case reflect.Int:
				definition.isInt = true
			case reflect.Bool:
				definition.isBool = true
			default:
				continue
			}
			definitions = append(definitions, definition)
		}
	}
	return definitions
}

// camelToSnake converts a Go CamelCase identifier to snake_case, treating a
// run of uppercase letters as one acronym (APIKey -> api_key, BaseURL ->
// base_url, DebounceMS -> debounce_ms, QRSize -> qr_size,
// CompactThresholdTokens -> compact_threshold_tokens).
func camelToSnake(value string) string {
	runes := []rune(value)
	var builder strings.Builder
	builder.Grow(len(value) + 4)
	for i, char := range runes {
		if unicode.IsUpper(char) {
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) ||
					(unicode.IsUpper(prev) && nextLower) {
					builder.WriteByte('_')
				}
			}
			builder.WriteRune(unicode.ToLower(char))
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

// fieldsFromConfig converts a loaded Config into editable form fields by
// walking the struct values with reflection.
func fieldsFromConfig(configuration *config.Config) []configField {
	fields := make([]configField, 0, len(configFieldDefinitions))
	if configuration == nil {
		return fields
	}
	reflectValue := reflect.ValueOf(configuration).Elem()
	reflectType := reflectValue.Type()
	for i := range reflectType.NumField() {
		section := reflectType.Field(i)
		if !section.IsExported() || section.Type.Kind() != reflect.Struct {
			continue
		}
		structValue := reflectValue.Field(i)
		sectionName := camelToSnake(section.Name)
		for j := range section.Type.NumField() {
			key := section.Type.Field(j)
			if !key.IsExported() {
				continue
			}
			definition := configFieldDefinition{section: sectionName, key: camelToSnake(key.Name)}
			fieldValue := structValue.Field(j)
			var value string
			switch key.Type.Kind() {
			case reflect.String:
				value = fieldValue.String()
			case reflect.Int:
				definition.isInt = true
				value = strconv.Itoa(int(fieldValue.Int()))
			case reflect.Bool:
				definition.isBool = true
				value = strconv.FormatBool(fieldValue.Bool())
			default:
				continue
			}
			fields = append(fields, configField{configFieldDefinition: definition, value: value})
		}
	}
	return fields
}

// configFromFields parses the form values into a Config by reflection.
// Integer and boolean fields are parsed here; validation happens in
// config.Save.
func configFromFields(fields []configField) (*config.Config, error) {
	configuration := &config.Config{}
	reflectValue := reflect.ValueOf(configuration).Elem()
	for _, formField := range fields {
		rawValue := strings.TrimSpace(formField.value)
		full := formField.section + "." + formField.key
		field, ok := configFieldByHOCON(reflectValue, formField.section, formField.key)
		if !ok {
			continue
		}
		switch field.Kind() {
		case reflect.String:
			field.SetString(rawValue)
		case reflect.Int:
			number, err := strconv.Atoi(rawValue)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid integer %q", full, formField.value)
			}
			field.SetInt(int64(number))
		case reflect.Bool:
			enabled, err := strconv.ParseBool(rawValue)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid boolean %q", full, formField.value)
			}
			field.SetBool(enabled)
		}
	}
	return configuration, nil
}

// configFieldByHOCON resolves the settable field addressed by a snake_case
// section and key pair, reporting false when no matching field exists.
func configFieldByHOCON(reflectValue reflect.Value, section, key string) (reflect.Value, bool) {
	reflectType := reflectValue.Type()
	for i := range reflectType.NumField() {
		structField := reflectType.Field(i)
		if !structField.IsExported() || structField.Type.Kind() != reflect.Struct {
			continue
		}
		if camelToSnake(structField.Name) != section {
			continue
		}
		structValue := reflectValue.Field(i)
		structType := structValue.Type()
		for j := range structType.NumField() {
			keyField := structType.Field(j)
			if !keyField.IsExported() || camelToSnake(keyField.Name) != key {
				continue
			}
			switch keyField.Type.Kind() {
			case reflect.String, reflect.Int, reflect.Bool:
				return structValue.Field(j), true
			}
		}
	}
	return reflect.Value{}, false
}
