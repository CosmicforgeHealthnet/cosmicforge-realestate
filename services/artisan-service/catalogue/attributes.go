package catalogue

import (
	"encoding/json"
	"fmt"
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

func (a Attribute) valid(raw json.RawMessage) bool {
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

// ValidateAttributes checks one canonical version. Authorisation and media
// ownership are checked by the calling service before publication.
func (n Node) ValidateAttributes(role string, version int, values map[string]json.RawMessage) error {
	if n.Role != role || (n.Level != "PRODUCT_TYPE" && n.Level != "SERVICE_TYPE") || version != n.SchemaVersion {
		return fmt.Errorf("choose a canonical type and its current schema version for this role")
	}
	var fields []Attribute
	if err := json.Unmarshal(n.Attributes, &fields); err != nil {
		return err
	}
	known := make(map[string]bool, len(fields))
	for _, field := range fields {
		known[field.Key] = true
		value, provided := values[field.Key]
		if !provided && !field.Required {
			continue
		}
		if !field.valid(value) {
			return fmt.Errorf("missing or invalid %s", field.Key)
		}
	}
	for key := range values {
		if !known[key] {
			return fmt.Errorf("unknown attribute %q", key)
		}
	}
	return nil
}
