package catalogue

import (
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode"
)

// Only physical characteristics can vary within a product. Proof,
// condition, unit, pack size and regulated performance stay at product scope.
func VariantFields(role, level string, schema json.RawMessage) ([]string, error) {
	keys := []string{}
	if role != "VENDOR" || level != "PRODUCT_TYPE" {
		return keys, nil
	}
	var fields []Attribute
	if err := json.Unmarshal(schema, &fields); err != nil {
		return nil, err
	}
	for _, a := range fields {
		switch a.Key {
		case "colour", "width_mm", "height_mm", "depth_mm", "upholstery", "style", "seating_capacity", "configuration", "mattress_size":
			if a.Type == "string" || a.Type == "enum" || a.Type == "integer" || a.Type == "decimal" {
				keys = append(keys, a.Key)
			}
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (n Node) ValidateVariants(axes []map[string]json.RawMessage) error {
	if len(axes) == 0 {
		return nil
	}
	allowed, err := VariantFields(n.Role, n.Level, n.Attributes)
	if err != nil {
		return err
	}
	var fields []Attribute
	if err = json.Unmarshal(n.Attributes, &fields); err != nil {
		return err
	}
	types := map[string]Attribute{}
	for _, a := range fields {
		types[a.Key] = a
	}
	seen := map[string]bool{}
	for _, values := range axes {
		if len(values) != len(axes[0]) {
			return fmt.Errorf("use the same variant fields for every SKU")
		}
		if len(values) == 0 {
			continue
		}
		normalized := map[string]string{}
		for key, raw := range values {
			a := types[key]
			if !slices.Contains(allowed, key) || axes[0][key] == nil || !a.Valid(raw) {
				return fmt.Errorf("choose a supported variant field and value for this product type")
			}
			switch a.Type {
			case "decimal", "integer":
				value, ok := new(big.Rat).SetString(string(raw))
				if !ok || value.Sign() <= 0 {
					return fmt.Errorf("variant dimensions and capacities must be positive")
				}
				normalized[key] = value.RatString()
			default:
				var s string
				if json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s) != s || len([]rune(s)) > 80 || strings.IndexFunc(s, unicode.IsControl) >= 0 {
					return fmt.Errorf("choose a short variant value without control characters or surrounding spaces")
				}
				normalized[key] = strings.ToLower(s)
			}
		}
		key, err := json.Marshal(normalized)
		if err != nil {
			return err
		}
		if seen[string(key)] {
			return fmt.Errorf("each variant needs a different combination of values")
		}
		seen[string(key)] = true
	}
	return nil
}
