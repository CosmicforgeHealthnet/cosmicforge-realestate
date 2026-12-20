package apidoc

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

var writeShortletContract = flag.Bool("write-shortlet-price-contract", false, "regenerate the Property Operations personal booking request schema")

// checkPersonalBookingContract permits exactly one additional optional object
// in the retained internal spec. Neither the old Owner specs nor its Postman
// collection acquire the candidate extension.
func checkPersonalBookingContract(t *testing.T, root string, original, generated []byte) {
	t.Helper()
	parse := func(src []byte) (map[string]any, map[string]any) {
		var doc map[string]any
		if err := yaml.Unmarshal(src, &doc); err != nil {
			t.Fatal(err)
		}
		return doc, doc["components"].(map[string]any)["schemas"].(map[string]any)
	}
	before, base := parse(original)
	after, updated := parse(generated)
	const name = "CustomerBookingInputInput"
	old := base[name].(map[string]any)["properties"].(map[string]any)
	request := updated[name].(map[string]any)
	fields := request["properties"].(map[string]any)
	price, ok := fields["expected_price"].(map[string]any)
	if _, exists := old["expected_price"]; exists || !ok || price["type"] != "object" || price["additionalProperties"] != false ||
		len(price["properties"].(map[string]any)) != 3 || !reflect.DeepEqual(price["required"], []any{"pricing_version_id", "currency", "total_minor"}) {
		t.Fatal("expected one complete, optional shortlet price guard")
	}
	old["expected_price"] = price
	if !reflect.DeepEqual(before, after) {
		t.Fatal("retained Owner internal contract changed outside the optional booking price guard")
	}

	// Make the signed request independently resolvable without publishing a
	// second copy of the complete Owner API.
	request["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	request["title"] = "Property Operations personal customer shortlet booking"
	request["$comment"] = "POST /internal/v1/property-operations/personal/customer-shortlet-bookings. Signed Marketplace customer only. A price mismatch returns 409 STAY_PRICE_CHANGED before reservation."
	request["$defs"] = map[string]any{"GuestInputInput": updated["GuestInputInput"]}
	items := fields["guest_list"].(map[string]any)["items"].(map[string]any)
	if items["$ref"] != "#/components/schemas/GuestInputInput" || updated["GuestInputInput"] == nil {
		t.Fatal("unexpected guest schema")
	}
	items["$ref"] = "#/$defs/GuestInputInput"
	raw, err := json.MarshalIndent(request, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := filepath.Join(root, "contracts", "schemas", "property-operations-personal-booking.schema.json")
	if *writeShortletContract {
		if err := os.WriteFile(path, raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), raw) {
		t.Fatal("refresh the candidate booking contract using go test ./origins/owner/internal/apidoc -run TestGeneratedFilesAreCurrent -args -write-shortlet-price-contract")
	}
}
