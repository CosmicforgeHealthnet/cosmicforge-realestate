package api

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

var (
	idType   = reflect.TypeOf(ids.ID{})
	timeType = reflect.TypeOf(time.Time{})
)

// Schema returns the JSON Schema of a request/response struct type, derived
// from its json tags. Struct tag `schema:"..."` adds rules, comma separated:
// required, enum=A|B, pattern=^x$, min=1, max=10 (string length or integer
// bounds), maxItems=20.
func Schema(t reflect.Type) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == reflect.TypeOf(json.RawMessage{}):
		return map[string]any{}
	case t == idType:
		return map[string]any{"type": "string", "format": "uuid"}
	case t == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": Schema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object"}
	case reflect.Struct:
		props := map[string]any{}
		var required []string
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.Anonymous && f.Tag.Get("json") == "" && f.Type.Kind() == reflect.Struct {
				child := Schema(f.Type)
				if fields, ok := child["properties"].(map[string]any); ok {
					for k, v := range fields {
						props[k] = v
					}
					if keys, ok := child["required"].([]string); ok {
						required = append(required, keys...)
					}
					continue
				}
			}
			name, ok := jsonName(f)
			if !ok {
				continue
			}
			s := Schema(f.Type)
			for _, rule := range schemaRules(f.Tag.Get("schema")) {
				k, v, _ := strings.Cut(strings.TrimSpace(rule), "=")
				switch k {
				case "required":
					required = append(required, name)
				case "enum":
					s["enum"] = strings.Split(v, "|")
				case "pattern":
					s["pattern"] = v
				case "min", "max":
					n, _ := strconv.Atoi(v)
					key := map[string]string{"min": "minLength", "max": "maxLength"}[k]
					if s["type"] == "integer" || s["type"] == "number" {
						key = map[string]string{"min": "minimum", "max": "maximum"}[k]
					}
					s[key] = n
				case "maxItems":
					n, _ := strconv.Atoi(v)
					s["maxItems"] = n
				}
			}
			props[name] = s
		}
		out := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	}
	return map[string]any{}
}

// Do not split regex quantifiers such as {1,63}.
func schemaRules(tag string) []string {
	var rules []string
	start, depth := 0, 0
	for i, r := range tag {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				rules = append(rules, tag[start:i])
				start = i + 1
			}
		}
	}
	return append(rules, tag[start:])
}

func jsonName(f reflect.StructField) (string, bool) {
	if !f.IsExported() {
		return "", false
	}
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		name = f.Name
	}
	return name, true
}
