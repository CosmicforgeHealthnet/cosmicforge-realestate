package catalogue

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCategoryVariantFields(t *testing.T) {
	seed, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	var sofa, cement Node
	checked := 0
	for _, n := range seed.Nodes {
		axes, err := VariantFields(n.Role, n.Level, n.Attributes)
		if err != nil {
			t.Fatal(n.Key, err)
		}
		if n.Level != "PRODUCT_TYPE" {
			if len(axes) != 0 {
				t.Fatal("variant fields on non-product", n.Key)
			}
			continue
		}
		checked++
		if !slices.Contains(axes, "colour") || slices.Contains(axes, "condition") || slices.Contains(axes, "unit_of_sale") {
			t.Fatal(n.Key, axes)
		}
		if strings.HasSuffix(n.Key, "/sofas") {
			sofa = n
		}
		if strings.HasSuffix(n.Key, "/ordinary-portland-cement") {
			cement = n
		}
	}
	if checked != 802 || sofa.Key == "" || cement.Key == "" {
		t.Fatal(checked)
	}
	type values = map[string]json.RawMessage
	a := values{"seating_capacity": json.RawMessage("2"), "width_mm": json.RawMessage("1800.0"), "colour": json.RawMessage(`"Blue"`)}
	b := values{"seating_capacity": json.RawMessage("3"), "width_mm": json.RawMessage("2200"), "colour": json.RawMessage(`"Blue"`)}
	if err := sofa.ValidateVariants([]values{a, b}); err != nil {
		t.Fatal(err)
	}
	if cement.ValidateVariants([]values{a}) == nil {
		t.Fatal("sofa fields accepted on cement")
	}
	for _, bad := range [][]values{
		{a, {"seating_capacity": json.RawMessage("2"), "width_mm": json.RawMessage("1800"), "colour": json.RawMessage(`"blue"`)}},
		{a, {"colour": json.RawMessage(`"Red"`)}},
		{{"condition": json.RawMessage(`"USED"`)}},
		{{"seating_capacity": json.RawMessage("2.5")}},
		{{"width_mm": json.RawMessage("-12")}},
		{{"colour": json.RawMessage(`" "`)}},
		{{"safety_document_refs": json.RawMessage(`[]`)}},
	} {
		if sofa.ValidateVariants(bad) == nil {
			t.Fatal("invalid combination accepted", bad)
		}
	}
}
