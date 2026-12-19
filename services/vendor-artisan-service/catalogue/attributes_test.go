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
		for _, field := range fields {
			if !field.Required {
				continue
			}
			previous := values[field.Key]
			delete(values, field.Key)
			if node.ValidateAttributes(node.Role, node.SchemaVersion, values) == nil {
				t.Fatalf("%s accepted missing %s", node.Key, field.Key)
			}
			values[field.Key] = previous
		}
		if node.ValidateAttributes(node.Role, node.SchemaVersion+1, values) == nil || node.ValidateAttributes("BOTH", node.SchemaVersion, values) == nil {
			t.Fatalf("wrong role or stale schema accepted for %s", node.Key)
		}
		for _, field := range fields {
			if field.Type != "enum" && field.Type != "enum_set" {
				continue
			}
			backup := values[field.Key]
			values[field.Key] = json.RawMessage(`"UNKNOWN_TEST_VALUE"`)
			if field.Type == "enum_set" {
				values[field.Key] = json.RawMessage(`["UNKNOWN_TEST_VALUE"]`)
			}
			if node.ValidateAttributes(node.Role, node.SchemaVersion, values) == nil {
				t.Fatalf("invalid %s accepted for %s", field.Key, node.Key)
			}
			values[field.Key] = backup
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

func TestCatalogueRejectsMalformedHierarchy(t *testing.T) {
	seed, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"cycle", "duplicate", "cross-link", "unreviewed-policy"} {
		draft := *seed
		draft.Nodes = append([]Node(nil), seed.Nodes...)
		changed := false
		for i := range draft.Nodes {
			n := &draft.Nodes[i]
			switch {
			case test == "cycle" && n.Level == "CATEGORY":
				n.ParentID = &n.ID
			case test == "duplicate" && n.Level == "PRODUCT_TYPE":
				n.ID = draft.Nodes[0].ID
			case test == "cross-link" && n.Level == "CROSS_LINK":
				n.CanonicalID = &n.ID
			case test == "unreviewed-policy" && n.Level == "SERVICE_TYPE":
				n.PublicationPolicy = json.RawMessage(`{"state":"PUBLISHED","allow_paid_publication":true}`)
			default:
				continue
			}
			changed = true
			break
		}
		if !changed || draft.validate() == nil {
			t.Fatalf("invalid draft %s accepted", test)
		}
	}
}

func TestDraftPolicyGuardrails(t *testing.T) {
	seed, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"VENDOR", "ARTISAN"} {
		var leaf Node
		for _, n := range seed.Nodes {
			if n.Role == role && n.SchemaVersion > 0 {
				leaf = n
				break
			}
		}
		for k, v := range map[string]any{"risk": "LOW", "allow_paid_publication": nil, "require_verified_role": false, "require_category_eligibility": false, "candidate_listing_modes": []string{"UNKNOWN"}, "condition_default": "USED"} {
			var p map[string]any
			if err := json.Unmarshal(leaf.PublicationPolicy, &p); err != nil {
				t.Fatal(err)
			}
			p[k] = v
			invalid := leaf
			invalid.PublicationPolicy, err = json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			if validateLeaf(invalid) == nil {
				t.Fatalf("%s: allowed %s override", role, k)
			}
		}
	}
}
