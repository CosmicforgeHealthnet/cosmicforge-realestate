package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestLegacyTradeNavigationAndAgencyForms(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	ctx := t.Context()
	seed, e := catalogue.Open()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = seed.Apply(ctx, k.RT.Pool); e != nil {
		t.Fatal(e)
	}
	const cleaning = "artisan/cleaning-housekeeping-hygiene/cleaning-hygiene-services"
	const mapping = "/artisan/trade-mappings"
	const services = "/artisan/services"
	agency, vendor := k.Account("agency@craft.test"), k.Account("retailer@craft.test")
	if _, e = k.RT.Pool.Exec(ctx, "UPDATE domain_accounts SET email_verified_at=now() WHERE id IN ($1,$2)", agency, vendor); e != nil {
		t.Fatal(e)
	}
	request := func(who ids.ID, method, path string, body any, status int) map[string]any {
		t.Helper()
		r := k.Actor(who, method, path, ids.New().String(), body)
		if r.Status != status {
			t.Fatalf("%s %s: got %d want %d %s", method, path, r.Status, status, r.Raw)
		}
		return r.Data()
	}
	enroll := func(who ids.ID, role string, details map[string]any) string {
		t.Helper()
		draft := request(who, "POST", "/onboarding", map[string]any{"legal_type": "BUSINESS", "roles": []string{role}}, 201)
		path := "/onboarding/" + draft["id"].(string)
		request(who, "PUT", path+"/role-details/"+role, map[string]any{"expected_version": 1, "details": details}, 200)
		request(who, "POST", path+"/submit", nil, 202)
		return draft["workspace_id"].(string)
	}
	shop := enroll(vendor, "VENDOR", map[string]any{"merchant_models": []string{"RETAIL"}, "categories": []string{"vendor/building-materials-construction-supplies/cement-concrete-aggregates"}})
	ws := enroll(agency, "ARTISAN", map[string]any{"regions": []string{"NG-LA"}, "categories": []string{cleaning}})
	out := request(vendor, "GET", mapping, nil, 200)
	items := out["items"].([]any)
	if out["navigation_only"] != true || out["taxonomy_version"] != seed.Version || len(items) != 16 || len(items) != len(usecases.Trades) {
		t.Fatal("trade mapping incomplete")
	}
	byTrade := map[string]string{}
	for i, raw := range items {
		m := raw.(map[string]any)
		key := m["trade"].(string)
		leaf := m["example_service_type_id"].(string)
		if byTrade[key] != "" || key != usecases.Trades[i] {
			t.Fatal("unexpected mapping", m)
		}
		byTrade[key] = leaf
		form := request(vendor, "GET", "/categories/"+leaf+"/schema?role=ARTISAN", nil, 200)
		if form["role"] != "ARTISAN" || form["level"] != "SERVICE_TYPE" || form["parent_id"] != m["subcategory_id"] || form["key"] != m["example_key"] || form["schema_version"] != m["schema_version"] || !strings.HasPrefix(form["key"].(string), m["category_key"].(string)+"/") {
			t.Fatal("mapping points outside schema", m)
		}
	}
	if byTrade["CLEANING"] == byTrade["PEST_CONTROL"] || byTrade["PLUMBING"] != "f0482de1-fcd3-5848-ba56-491d87900b04" {
		t.Fatal("unexpected legacy routing")
	}
	leaf := byTrade["CLEANING"]
	request(agency, "GET", "/categories/"+leaf+"/schema?role=VENDOR", nil, 404)
	request(agency, "GET", "/categories/"+leaf+"/schema?version=9", nil, 409)
	attrs := map[string]any{"property_type": []string{"RESIDENTIAL"}, "pricing_model": "FIXED", "duration_minutes": 90, "crew_size": 1, "materials_included": true, "supplies_included": true, "emergency_available": false, "recurring_available": true}
	body := map[string]any{"workspace_id": ws, "service_type_id": leaf, "schema_version": 1, "scope": "Regular house cleaning", "exclusions": "Pest control", "materials": "Supplies included", "booking_conditions": "Clear access", "warranty_terms": "Report omissions within a day", "mode": "BOOKING", "price_model": "FIXED", "rate_minor": 80000, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "attributes": attrs}
	request(agency, "POST", services, body, 422)
	attrs["cleaning_type"] = "Housekeeping"
	attrs["brand"] = "Unsafe unrelated field"
	request(agency, "POST", services, body, 422)
	delete(attrs, "brand")
	body["workspace_id"] = shop
	request(vendor, "POST", services, body, 403)
	body["workspace_id"] = ws
	request(vendor, "POST", services, body, 403)
	id := request(agency, "POST", services, body, 201)["id"].(string)
	request(vendor, "GET", services+"/"+id+"/schema", nil, 404)
	request(agency, "POST", services+"/"+id+"/submit", map[string]int{"version": 1}, 403)
	request(agency, "GET", mapping, nil, 200)
	request(agency, "POST", services+"/"+id+"/submit", map[string]int{"version": 1}, 403)
	var granted bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_role_grants WHERE state='ACTIVE' OR (workspace_id=$1 AND role='ARTISAN'))`, shop).Scan(&granted); err != nil || granted {
		t.Fatal("trade navigation changed roles", err)
	}
	// Simulate an existing saved form whose schema predates the pinned catalogue.
	historical := ids.New()
	_, e = k.RT.Pool.Exec(ctx, `WITH saved AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'DRAFT') RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,7,'[{"key":"previous_field"}]', $4,$5 FROM saved`, historical, ws, leaf, body, agency)
	if e != nil {
		t.Fatal(e)
	}
	snap := request(agency, "GET", services+"/"+historical.String()+"/schema", nil, 200)
	if snap["schema_version"] != 7.0 || snap["attributes"].([]any)[0].(map[string]any)["key"] != "previous_field" {
		t.Fatal("saved form replaced")
	}
}
