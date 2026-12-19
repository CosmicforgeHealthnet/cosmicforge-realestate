package schemas

import (
	"encoding/json"
	"testing"
)

func TestCatalogueSchemaValueAndVisibility(t *testing.T) {
	lo, hi := json.Number("0"), json.Number("9007199254740991.000000000001")
	a := Attribute{Key: "load", Type: "decimal", Filterable: true, Exclusive: &lo, Maximum: &hi}
	if !a.Searchable() || !a.Valid(json.RawMessage(hi)) || !a.Valid(json.RawMessage("0.000000000001")) {
		t.Fatal("lost an exact supported decimal bound")
	}
	for _, input := range []string{"0", "-1", "1e2", "0.0000000000001", "9007199254740991.000000000002", "null", `"1"`} {
		if a.Valid(json.RawMessage(input)) {
			t.Fatalf("unexpected decimal %q", input)
		}
	}
	for _, hidden := range []Attribute{
		{Key: "batch_ref", Type: "integer", Filterable: true},
		{Key: "access_requirements", Type: "enum", Filterable: true},
		{Key: "qualification_refs", Type: "media_ref_array", Filterable: true},
		{Key: "notes", Type: "string", Filterable: true},
		{Key: "brand", Type: "string"},
	} {
		if hidden.Searchable() {
			t.Fatalf("exposed %s", hidden.Key)
		}
	}
}
