package catalogue

import (
	"encoding/json"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestCanonicalAttributeSchemas(t *testing.T) {
	seed, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, node := range seed.Nodes {
		if node.Level != "PRODUCT_TYPE" && node.Level != "SERVICE_TYPE" {
			continue
		}
		checked++
		var fields []Attribute
		if err := json.Unmarshal(node.Attributes, &fields); err != nil {
			t.Fatal(err)
		}
		values := make(map[string]json.RawMessage)
		for _, field := range fields {
			var sample any
			switch field.Type {
			case "string":
				sample = "Example"
			case "integer", "decimal":
				sample = 1
			case "date":
				sample = "2030-12-01"
			case "boolean":
				sample = false
			case "enum":
				sample = field.Options[0]
			case "enum_set":
				sample = field.Options[:1]
			case "media_ref_array":
				sample = []ids.ID{ids.New()}
			}
			values[field.Key], err = json.Marshal(sample)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := node.ValidateAttributes(node.Role, node.SchemaVersion, values); err != nil {
			t.Fatalf("%s: %v", node.Key, err)
		}
		if node.ValidateAttributes(node.Role, node.SchemaVersion+1, values) == nil || node.ValidateAttributes("BOTH", node.SchemaVersion, values) == nil {
			t.Fatalf("wrong role or stale schema accepted for %s", node.Key)
		}
		values["unlisted_field"] = json.RawMessage("true")
		if node.ValidateAttributes(node.Role, node.SchemaVersion, values) == nil {
			t.Fatalf("unknown attribute accepted for %s", node.Key)
		}
	}
	if checked != 1089 {
		t.Fatalf("checked %d canonical schemas", checked)
	}
}
