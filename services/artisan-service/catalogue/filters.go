package catalogue

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Public search accepts only typed, filterable public properties. Restrict
// free text to product descriptors rather than enabling probes for arbitrary
// notes, batch references, access instructions or private evidence.
func (a Attribute) searchable() bool {
	if !a.Filterable {
		return false
	}
	switch a.Type {
	case "string":
		switch a.Key {
		case "brand", "model", "country_of_origin", "manufacturer", "colour", "material", "grade", "configuration", "finish", "fabric", "equipment_brand", "style", "upholstery", "mattress_size":
			return true
		}
		return false
	case "integer", "boolean", "decimal", "enum", "enum_set", "date":
		return a.Key != "access_requirements" && a.Key != "batch_ref"
	default:
		return false
	}
}

func (n Node) FilterFields() ([]string, error) {
	var fields []Attribute
	if err := json.Unmarshal(n.Attributes, &fields); err != nil {
		return nil, err
	}
	keys := []string{}
	for _, a := range fields {
		if a.searchable() {
			keys = append(keys, a.Key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

// Parse an exact-match filter without converting numbers to floating point.
// Decode one key at a time to reject duplicates, including escaped spellings.
func (n Node) MatchFilter(raw string) (json.RawMessage, error) {
	invalid := fmt.Errorf("choose up to eight distinct public filters from the selected type")
	if len(raw) == 0 || len(raw) > 2048 {
		return nil, invalid
	}
	var fields []Attribute
	if err := json.Unmarshal(n.Attributes, &fields); err != nil {
		return nil, err
	}
	allowed := map[string]Attribute{}
	for _, a := range fields {
		if a.searchable() {
			allowed[a.Key] = a
		}
	}
	d := json.NewDecoder(strings.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, invalid
	}
	values := map[string]json.RawMessage{}
	for d.More() {
		key, e := d.Token()
		k, ok := key.(string)
		if e != nil || !ok || len(values) >= 8 || values[k] != nil {
			return nil, invalid
		}
		a, ok := allowed[k]
		var value json.RawMessage
		if !ok || d.Decode(&value) != nil || !a.valid(value) || a.Type == "string" && len(value) > 162 {
			return nil, invalid
		}
		values[k] = value
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') || len(values) == 0 {
		return nil, invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, invalid
	}
	return json.Marshal(values)
}
