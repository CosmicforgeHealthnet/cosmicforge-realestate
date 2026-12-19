package catalogue

import (
	"slices"
	"testing"
)

func TestCatalogueSearchAttributes(t *testing.T) {
	seed, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	var cement, service Node
	var leaves int
	for _, n := range seed.Nodes {
		if n.Level != "PRODUCT_TYPE" && n.Level != "SERVICE_TYPE" {
			continue
		}
		leaves++
		fields, e := n.FilterFields()
		if e != nil || len(fields) == 0 || !slices.IsSorted(fields) {
			t.Fatal(n.Key, e)
		}
		for _, hidden := range []string{"access_requirements", "batch_ref", "certification_refs", "safety_document_refs", "insurance_refs", "qualification_refs"} {
			if slices.Contains(fields, hidden) {
				t.Fatal(n.Key, hidden)
			}
		}
		switch n.ID.String() {
		case "0b274e69-abc0-55ce-bb9f-bb9fee0863bf":
			cement = n
		case "4dd8c099-e728-50cd-b421-e90043e61ae7":
			service = n
		}
	}
	if leaves != 1089 {
		t.Fatal(leaves)
	}
	if _, e := cement.MatchFilter(`{"unit_of_sale":"BAG","weight_kg":50.00}`); e != nil {
		t.Fatal(e)
	}
	if _, e := service.MatchFilter(`{"duration_minutes":50,"recurring_available":true}`); e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{`{}`, `[]`, `{"brand":"one","br\u0061nd":"two"}`, `{"unit_of_sale":"BAG"}[]`, `{"brand":12}`, `{"weight_kg":-1}`, `{"unit_of_sale":"UNKNOWN"}`, `{"batch_ref":"PRIVATE"}`, `{"duration_minutes":50}`} {
		if _, e := cement.MatchFilter(raw); e == nil {
			t.Fatal(raw)
		}
	}
}
