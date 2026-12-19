package catalogue

import (
	"encoding/json"
	"fmt"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/taxonomy/schemas"
)

// Attribute keeps the public catalogue type shared across listing and search.
type Attribute = schemas.Attribute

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
		if !field.Valid(value) {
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
