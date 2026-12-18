package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Quote only. The ordinary buyer checkout that follows must still have
// access to all stock and the original list price.
func exerciseCustomerRFQ(t *testing.T, p *crossEnv, provider, buyer, other, workspace, product, sku string) {
	t.Helper()
	const prefix = "/api/v1/marketplace/rfqs"
	const tenders = platform.VendorArtisanAPIPrefix + "/vendor/procurement/rfqs"
	now := time.Now().UTC()
	request := map[string]any{"products": []map[string]any{{"product_id": product, "product_version": 1}}, "quantity": "2", "unit": "BAG", "region": "NG-LA", "budget_minor": 1800000, "deadline": now.Add(time.Hour), "due_at": now.AddDate(0, 0, 7)}
	created := providerRoute(t, p, buyer, "POST", prefix, request, 201)
	id := created["id"].(string)
	history := providerRoute(t, p, buyer, "GET", prefix, nil, 200)["items"].([]any)
	if len(history) != 1 || history[0].(map[string]any)["id"] != id {
		t.Fatal("missing buyer quote history")
	}
	path := prefix + "/" + id
	providerRoute(t, p, other, "GET", path, nil, 404)
	var line string
	for _, item := range providerRoute(t, p, provider, "GET", tenders, nil, 200)["items"].([]any) {
		row := item.(map[string]any)
		if row["id"] != id {
			continue
		}
		if row["budget_minor"] != nil || row["buyer_id"] != nil || row["invited_products"].([]any)[0].(map[string]any)["product_id"] != product {
			t.Fatal("customer request scope")
		}
		line = row["lines"].([]any)[0].(map[string]any)["id"].(string)
	}
	if line == "" {
		t.Fatal("seller did not receive request")
	}
	terms := map[string]any{"basis": "STOCK", "product_id": product, "product_version": 1, "sku_id": sku, "quantity": "2", "unit_minor": 840000, "tax_per_unit_minor": 0, "shipping_per_unit_minor": 0, "brand": "Test Cement", "grade": "42.5", "lead_days": 2, "warranty": "Manufacturer terms apply", "terms": "Pickup only", "expires_at": now.Add(30 * time.Minute)}
	bid := providerRoute(t, p, provider, "POST", tenders+"/"+id+"/bids", map[string]any{"line_id": line, "expected_version": 0, "seller_id": workspace, "offer": terms}, 201)
	view := providerRoute(t, p, buyer, "GET", path, nil, 200)
	offers := view["offers"].([]any)
	if len(offers) != 1 || view["buyer_id"] != nil || view["digest"] != created["digest"] {
		t.Fatal("unexpected buyer quotation")
	}
	current := offers[0].(map[string]any)
	if current["id"] != bid["id"] || current["seller_id"] != nil || current["sku_id"] != sku || current["unit_minor"] != float64(840000) {
		t.Fatal("wrong seller offer")
	}
	cancel := map[string]any{"version": 1, "digest": created["digest"]}
	providerRoute(t, p, buyer, "POST", path+"/cancel", cancel, 200)
	closed := providerRoute(t, p, buyer, "GET", path, nil, 200)
	if closed["state"] != "CANCELLED" || len(closed["offers"].([]any)) != 0 {
		t.Fatal("stale quotations after cancellation")
	}
}
