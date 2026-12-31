package language

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
)

// tagged remembers per type which JSON names carry messages.
var tagged sync.Map

// Localize translates the fields of an answer that are marked with
// translate:"true", for example a list of hints next to normal data.
func Localize(code string, data any) any {
	if data == nil || !Known(code) {
		return data
	}
	names := fields(reflect.TypeOf(data))
	if len(names) == 0 {
		return data
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return data
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	// Große Zahlen dürfen dabei nicht gerundet werden.
	decoder.UseNumber()
	var plain any
	if decoder.Decode(&plain) != nil {
		return data
	}
	return localize(code, plain, names, false)
}

func localize(code string, value any, names map[string]bool, marked bool) any {
	switch value := value.(type) {
	case string:
		if marked {
			return Translate(code, value)
		}
	case []any:
		for i := range value {
			value[i] = localize(code, value[i], names, marked)
		}
	case map[string]any:
		for name := range value {
			value[name] = localize(code, value[name], names, names[name])
		}
	}
	return value
}

func fields(t reflect.Type) map[string]bool {
	if known, ok := tagged.Load(t); ok {
		return known.(map[string]bool)
	}
	names := map[string]bool{}
	collect(t, names, map[reflect.Type]bool{})
	tagged.Store(t, names)
	return names
}

func collect(t reflect.Type, names map[string]bool, seen map[reflect.Type]bool) {
	if seen[t] {
		return
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		collect(t.Elem(), names, seen)
	case reflect.Struct:
		for i := range t.NumField() {
			field := t.Field(i)
			if field.Tag.Get("translate") == "true" {
				name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				names[name] = true
			}
			collect(field.Type, names, seen)
		}
	}
}
