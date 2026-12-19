package e2e

import (
	"maps"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const sofaType = "52fd35f7-ad93-5892-a992-6ec6b196baa0"

func exerciseCatalogueForms(t *testing.T, p *crossEnv, owner string, cement map[string]any) {
	t.Helper()
	type obj = map[string]any
	for _, sample := range []struct {
		leaf, key string
		attrs     obj
	}{
		{sofaType, "condition", obj{"condition": "NEW", "unit_of_sale": "PIECE"}},
		{cement["category_type_id"].(string), "grade", maps.Clone(cement["attributes"].(obj))},
		{"aab103aa-c7e7-5ccc-ba65-dc3fec6598f3", "voltage_v", obj{"condition": "NEW", "unit_of_sale": "PIECE", "rated_power_w": 450, "voltage_v": 48}},
		{"3c09d209-b2c2-5fcd-b29f-86286529350c", "capacity_kg", obj{"brand": "Home", "model": "WL9", "condition": "NEW", "unit_of_sale": "PIECE", "capacity_kg": 9}},
	} {
		path := providerPrefix + "/categories/" + sample.leaf
		schema := providerRoute(t, p, owner, "GET", path+"/schema?role=VENDOR&version=1", nil, 200)
		found := false
		for _, v := range schema["attributes"].([]any) {
			field := v.(obj)
			if field["key"] == sample.key && field["required"] == true {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing required %s in %s", sample.key, sample.leaf)
		}
		input := obj{"role": "VENDOR", "schema_version": 1, "attributes": sample.attrs}
		providerRoute(t, p, owner, "POST", path+"/validate", input, 200)
		unit := sample.attrs["unit_of_sale"]
		sample.attrs["unit_of_sale"] = "NOT_A_UNIT"
		providerRoute(t, p, owner, "POST", path+"/validate", input, 422)
		sample.attrs["unit_of_sale"] = unit
		delete(sample.attrs, sample.key)
		providerRoute(t, p, owner, "POST", path+"/validate", input, 422)
	}
	foreign := maps.Clone(cement)
	foreign["media_ids"] = []ids.ID{ids.New()}
	foreign["variants"] = []obj{{"sku": "UNBOUND-IMAGE", "label": "Loose", "price_minor": 1000}}
	providerRoute(t, p, owner, "POST", providerPrefix+"/vendor/products", foreign, 422)
	t.Log("J12 validated furniture, cement, appliance and solar forms and rejected an unbound image")
}

func exerciseSofaStock(t *testing.T, p *crossEnv, owner, reviewer, supervisor string, mfa *bizUser, upload func(string, string, string) ids.ID, decide func(string, string), template map[string]any, warehouse string) {
	t.Helper()
	type obj = map[string]any
	publishFurniturePolicy(t, p, reviewer, supervisor, mfa, sofaType, "Upholstered sofas")
	post := func(path string, data any, want int) obj {
		t.Helper()
		return providerRoute(t, p, owner, "POST", providerPrefix+"/vendor/"+path, data, want)
	}
	listing := maps.Clone(template)
	listing["title"], listing["description"], listing["category_type_id"] = "Linen sofa", "Two and three seat linen sofas", sofaType
	listing["media_ids"] = []ids.ID{upload("two-seater.png", "IMAGE", "")}
	listing["listing_modes"] = []string{"READY_STOCK"}
	listing["attributes"] = obj{"brand": "Home furniture", "unit_of_sale": "PIECE", "condition": "NEW"}
	listing["variants"] = []obj{
		{"label": "Ivory loveseat", "sku": "IVORY-2", "price_minor": 8000000, "options": obj{"kind": "STANDARD", "colour": "Ivory", "size": "2 seat"}},
		{"label": "Blue sofa", "sku": "BLUE-3", "price_minor": 12000000, "options": obj{"kind": "STANDARD", "colour": "Blue", "size": "3 seat"}},
	}
	product := post("products", listing, 201)["id"].(string)
	root := "products/" + product + "/"
	version := obj{"version": 1}
	post(root+"submit", version, 200)
	decide("MODERATION", "KEEP")
	post(root+"publish", version, 200)
	read := func(first, second bool) (string, string) {
		t.Helper()
		detail := providerRoute(t, p, "", "GET", "/api/v1/marketplace/catalogue/products/"+product, nil, 200)
		variants := detail["variants"].([]any)
		if len(variants) != 2 {
			t.Fatalf("received %d sofa variants", len(variants))
		}
		a, b := variants[0].(obj), variants[1].(obj)
		if a["id"] == b["id"] || a["price_minor"] != float64(8000000) || b["price_minor"] != float64(12000000) || a["in_stock"] != first || b["in_stock"] != second || a["options"].(obj)["colour"] != "Ivory" || b["options"].(obj)["size"] != "3 seat" {
			t.Fatalf("unexpected sofa configurations %v", variants)
		}
		return a["id"].(string), b["id"].(string)
	}
	a, b := read(false, false)
	stock := func(sku, batch string) any {
		return post("inventory/receive", obj{"warehouse_id": warehouse, "sku_id": sku, "qty": "1", "batch": batch, "unit": "PIECE", "owner_ref": "VENDOR"}, 201)["lot_id"]
	}
	lot := stock(a, "IVORY")
	read(true, false)
	stock(b, "BLUE")
	read(true, true)
	hold := post("inventory/reserve", obj{"lot_id": lot, "unit": "PIECE", "qty": "1", "expires_at": time.Now().UTC().Add(5 * time.Minute)}, 201)["id"].(string)
	read(false, true)
	post("reservations/"+hold+"/release", nil, 200)
	read(true, true)
	t.Log("J12 two sofa sizes retained separate prices and availability during receipt, hold and release")
}
