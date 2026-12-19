// Package schemas validates typed catalogue values and their public search scope.
package schemas

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type Attribute struct {
	Filterable bool         `json:"filterable"`
	Key        string       `json:"key"`
	Type       string       `json:"type"`
	Required   bool         `json:"required"`
	Options    []string     `json:"options"`
	Minimum    *json.Number `json:"minimum"`
	Exclusive  *json.Number `json:"minimum_exclusive"`
	Maximum    *json.Number `json:"maximum"`
}

// Keep the decimal representation through validation and subsequent storage.
var decimalValue = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,29})(\.[0-9]{1,12})?$`)

func (a Attribute) validNumber(raw json.RawMessage) bool {
	if !decimalValue.Match(raw) || a.Type == "integer" && strings.Contains(string(raw), ".") {
		return false
	}
	value, ok := new(big.Rat).SetString(string(raw))
	if !ok {
		return false
	}
	for _, bound := range []*json.Number{a.Minimum, a.Exclusive, a.Maximum} {
		if bound == nil {
			continue
		}
		limit, ok := new(big.Rat).SetString(bound.String())
		if !ok {
			return false
		}
		cmp := value.Cmp(limit)
		if bound == a.Minimum && cmp < 0 || bound == a.Exclusive && cmp <= 0 || bound == a.Maximum && cmp > 0 {
			return false
		}
	}
	return true
}

// Valid checks a single value without coercing numbers or accepting null.
func (a Attribute) Valid(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return false
	}
	var value string
	switch a.Type {
	case "string":
		return json.Unmarshal(raw, &value) == nil && strings.TrimSpace(value) != "" && len(value) <= 4096
	case "boolean":
		return string(raw) == "true" || string(raw) == "false"
	case "integer", "decimal":
		return a.validNumber(raw)
	case "date":
		if json.Unmarshal(raw, &value) != nil {
			return false
		}
		_, err := time.Parse(time.DateOnly, value)
		return err == nil
	case "enum":
		return json.Unmarshal(raw, &value) == nil && slices.Contains(a.Options, value)
	case "enum_set", "media_ref_array":
		var values []string
		if json.Unmarshal(raw, &values) != nil || len(values) == 0 {
			return false
		}
		seen := map[string]bool{}
		for _, item := range values {
			if seen[item] {
				return false
			}
			seen[item] = true
			if a.Type == "enum_set" {
				if !slices.Contains(a.Options, item) {
					return false
				}
			} else if _, err := ids.ParseV7(item); err != nil {
				return false
			}
		}
		return true
	}
	return false
}

// Searchable permits only typed, filterable public properties. Restrict
// free text to product descriptors rather than enabling probes for arbitrary
// notes, batch references, access instructions or private evidence.
func (a Attribute) Searchable() bool {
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
