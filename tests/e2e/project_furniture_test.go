package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const projectFurnitureCategory = "vendor/furniture-home-accessories-interior-living/furniture"
const projectCabinetType = "c0570dc0-aa38-5a05-88de-ed21cf3d4873"
const projectCabinetPrice int64 = 12500000

// The cabinet has its own category policy, evidence case, moderation and SKU.
// The existing cement approval cannot authorize a different department.
func publishProjectCabinet(t *testing.T, p *crossEnv, workspace, owner, reviewer, supervisor string, mfa *bizUser, upload func(string, string, string) ids.ID, decide func(string, string)) (string, string) {
	t.Helper()
	const prefix = platform.VendorArtisanAPIPrefix
	post := func(path string, in any, status int) response {
		t.Helper()
		return mustStatus(t, p.as(owner, "POST", prefix+path, in), status)
	}
	publishFurniturePolicy(t, p, reviewer, supervisor, mfa, projectCabinetType, "Display cabinet")
	photo := upload("display-cabinet.png", "IMAGE", "")
	listing := map[string]any{"workspace_id": workspace, "category_type_id": projectCabinetType, "schema_version": 1,
		"title": "Living room display cabinet", "description": "Oak display cabinet with glazed doors", "currency": "NGN", "listing_modes": []string{"READY_STOCK", "MADE_TO_ORDER"}, "supply": map[string]any{"lead_days": 2, "backorder": "DENY"}, "media_ids": []ids.ID{photo},
		"attributes": map[string]any{"brand": "Home furniture", "unit_of_sale": "PIECE", "condition": "NEW"},
		"variants":   []map[string]any{{"sku": "DISPLAY-OAK-1", "label": "Oak cabinet", "price_minor": projectCabinetPrice}},
		"region":     "NG-LA", "delivery_terms": "Deliver to site", "return_terms": "Return unopened furniture within 14 days", "warranty_terms": "Manufacturer terms apply", "warranty_days": 30, "warranty_issuer": "Home furniture", "return_window_days": 14}
	var product struct{ ID, State string }
	post("/vendor/products", listing, 201).data(t, &product)
	productPath := "/vendor/products/" + product.ID
	version := map[string]int{"version": 1}
	post(productPath+"/submit", version, 403)
	document := upload("furniture-proof.pdf", "VENDOR", projectFurnitureCategory)
	var proof struct{ ID string }
	post("/workspaces/"+workspace+"/verification-cases", map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": "VENDOR", "category_key": projectFurnitureCategory, "media_ids": []ids.ID{document}}, 201).data(t, &proof)
	verify := "/verification-cases/" + proof.ID
	post(verify+"/submit", nil, 202)
	eventually(t, 30*time.Second, "Furniture verification", func() bool {
		return bytes.Contains(mustStatus(t, p.as(owner, "GET", prefix+verify, nil), 200).body, []byte(`"status":"VERIFIED"`))
	})
	post(verify+"/eligibility-review", nil, 200)
	decide("PROVIDER_ELIGIBILITY", "APPROVED")
	post(verify+"/eligibility-review", nil, 200)
	post(productPath+"/submit", version, 200)
	decide("MODERATION", "KEEP")
	post(productPath+"/publish", version, 200).data(t, &product)
	if product.State != "PUBLISHED" {
		t.Fatal(product.State)
	}
	var detail struct {
		Variants []struct{ ID string } `json:"variants"`
	}
	mustStatus(t, p.as("", "GET", "/api/v1/marketplace/catalogue/products/"+product.ID, nil), 200).data(t, &detail)
	if len(detail.Variants) != 1 || detail.Variants[0].ID == "" {
		t.Fatal("missing approved cabinet variant")
	}
	return product.ID, detail.Variants[0].ID
}

func publishFurniturePolicy(t *testing.T, p *crossEnv, reviewer, supervisor string, mfa *bizUser, leaf, alias string) {
	t.Helper()
	admin := func(token, path string, in any, code string) response {
		t.Helper()
		return mustStatus(t, adminRequest(t, p.gateway, token, "POST", "/vendor-artisan/categories/"+path, in, code, ids.New().String()), 200)
	}
	policy := map[string]any{"category_type_id": leaf, "role": "VENDOR", "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute), "listing_modes": []string{"READY_STOCK", "MADE_TO_ORDER"}, "conditions": []string{"NEW"}, "required_proofs": []string{"LEGAL", "CATEGORY"}, "aliases": []string{alias}, "collections": []string{"Home furnishing"}}
	var rule struct{ ID, Digest, State string }
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", "/vendor-artisan/categories/drafts", policy, "", ids.New().String()), 201).data(t, &rule)
	admin(reviewer, rule.ID+"/submit", map[string]string{"digest": rule.Digest}, "")
	admin(supervisor, rule.ID+"/approve", map[string]string{"digest": rule.Digest, "rationale": "Reviewed the furniture listing policy"}, mfa.code(t))
	admin(supervisor, rule.ID+"/publish", nil, "").data(t, &rule)
	if rule.State != "PUBLISHED" {
		t.Fatal(rule.State)
	}
}
