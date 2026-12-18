package e2e

import (
	"maps"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// Reuse the listing's verified media but keep the test batch private.
func exerciseCementImport(t *testing.T, p *crossEnv, token string, listing map[string]any) {
	t.Helper()
	type obj = map[string]any
	const imports = providerPrefix + "/vendor/product-imports"
	post := func(path string, data any, want int) obj {
		t.Helper()
		return providerRoute(t, p, token, "POST", path, data, want)
	}
	row := maps.Clone(listing)
	attrs := maps.Clone(listing["attributes"].(obj))
	attrs["condition"] = "USED"
	row["attributes"] = attrs
	options := obj{"kind": "STANDARD", "gtin": "4006381333932", "size": "50 kg"}
	row["variants"] = []obj{{"sku": "SECONDARY-50", "label": "Sealed bag", "price_minor": 850000, "options": options}}
	batch := obj{"workspace_id": row["workspace_id"], "rows": []any{row}}
	bad := post(imports, batch, 201)
	if issues := bad["issues"].([]any); len(issues) != 1 || issues[0].(obj)["code"] != "INVALID_VARIANT" {
		t.Fatalf("invalid check digit accepted: %v", bad)
	}
	post(imports+"/"+bad["id"].(string)+"/commit", nil, 409)
	options["gtin"] = "4006381333931"
	preview := post(imports, batch, 201)
	if len(preview["issues"].([]any)) != 0 {
		t.Fatal(preview)
	}
	path := imports + "/" + preview["id"].(string) + "/commit"
	first := post(path, nil, 200)["product_ids"].([]any)[0].(string)
	if post(path, nil, 200)["product_ids"].([]any)[0] != first {
		t.Fatal("duplicate product on import replay")
	}
	// An imported draft has no publication rights under the new-only rule.
	post(providerPrefix+"/vendor/products/"+first+"/submit", obj{"version": 1}, 422)
	t.Log("J12 checked the barcode, import replay and condition restriction before moderation")
}

func exerciseWholesalePrices(t *testing.T, p *crossEnv, owner, employee, product, sku, branch, order string) {
	t.Helper()
	type obj = map[string]any
	const vendor = providerPrefix + "/vendor"
	post := func(path string, data any, want int) obj {
		t.Helper()
		return providerRoute(t, p, owner, "POST", vendor+path, data, want)
	}
	path := "/products/" + product + "/prices"
	plan := obj{"product_version": 1, "expected_version": 0, "sku_id": sku, "mode": "ALL_UNITS", "minimum_qty": "2",
		"tiers":     []obj{{"unit_price_minor": 850000, "through_qty": "49"}, {"unit_price_minor": 810000, "through_qty": "200"}},
		"ends_at":   time.Now().UTC().Add(time.Hour),
		"audiences": []obj{{"warehouse_id": branch, "tiers": []obj{{"unit_price_minor": 845000}}}, {"prior_order_id": order, "tiers": []obj{{"unit_price_minor": 815000}}}}}
	providerRoute(t, p, employee, "POST", vendor+path, plan, 404)
	book := post(path, plan, 201)["id"]
	post(path, plan, 409)
	check := func(qty string, amount float64) any {
		t.Helper()
		data := obj{"price_book_id": book, "qty": qty}
		if amount == 0 {
			post("/quotes/preview", data, 422)
			return nil
		}
		preview := post("/quotes/preview", data, 201)
		if preview["subtotal_minor"] != amount {
			t.Fatalf("incorrect price for %s bags: %v", qty, preview)
		}
		return preview["id"]
	}
	check("1", 0)
	check("49", 49*850000)
	locked := check("50", 50*810000).(string)
	check("201", 0)
	plan["mode"], plan["expected_version"] = "MARGINAL", 1
	updated := post(path, plan, 201)
	post("/quotes/preview", obj{"price_book_id": book, "qty": "50"}, 404)
	book = updated["id"]
	check("50", 49*850000+810000)
	old := providerRoute(t, p, owner, "GET", vendor+"/quotes/"+locked, nil, 200)
	if old["subtotal_minor"] != float64(50*810000) {
		t.Fatal("historical quote rewritten")
	}
	t.Log("J13 checked branch and customer rate setup, quantity limits, all-units and marginal prices, and immutable history")
}

func exerciseCementCoupon(t *testing.T, p *crossEnv, owner, buyer, product, sku string) {
	t.Helper()
	type obj = map[string]any
	const offers = providerPrefix + "/vendor/promotions"
	const cart = buyerPrefix + "/commerce-carts"
	const path = buyerPrefix + "/commerce-checkouts"
	deal := obj{"variant_id": sku, "product_version": 1, "code": "ONEBAG", "minimum_minor": 850000, "discount_minor": 10000, "budget_minor": 10000, "max_uses": 4, "per_buyer": 4, "starts_at": time.Now().UTC().Add(-time.Hour), "ends_at": time.Now().UTC().Add(time.Hour)}
	promo := providerRoute(t, p, owner, "POST", offers, deal, 201)["id"].(string)
	post := func(addr string, input obj, want int) obj {
		t.Helper()
		return providerRoute(t, p, buyer, "POST", addr, input, want)
	}
	item := post(cart, obj{"product_id": product, "product_version": 1, "variant_id": sku, "quantity": "1"}, 201)["id"].(string)
	quote := func() (gatewayHold, string) {
		t.Helper()
		id := post(path, obj{"cart_line_ids": []string{item}}, 201)["id"].(string)
		q := post(path+"/"+id+"/quote", obj{"version": 1, "coupons": map[string]string{sku: "ONEBAG"}}, 200)["quote"].(obj)
		if q["subtotal_minor"] != 840000.0 || q["currency"] != "NGN" {
			t.Fatal("incorrect discount")
		}
		return gatewayHold{path: path + "/" + id + "/hold", body: obj{"version": 2, "quote_digest": q["digest"]}}, q["id"].(string)
	}
	check := func(expected float64) {
		t.Helper()
		for _, row := range providerRoute(t, p, owner, "GET", offers, nil, 200)["items"].([]any) {
			if entry := row.(obj); entry["id"] == promo && entry["committed_minor"] == expected {
				return
			}
		}
		t.Fatalf("promotion commitment differs from %v", expected)
	}
	// Move only the quote deadline in the disposable Provider database. The
	// Marketplace copy still looks usable, so the remote guard must deny it.
	expired, id := quote()
	db, err := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(t.Context())
	if tag, err := db.Exec(t.Context(), "UPDATE vendor_commerce_quotes SET expires_at=now()-interval '1 second' WHERE id=$1", id); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("quote deadline: %v", err)
	}
	post(expired.path, expired.body, 409)
	check(0)
	batch := make([]gatewayHold, 2)
	for i := range batch {
		batch[i], _ = quote()
	}
	winner := competeForHold(t, p, buyer, "gateway_coupon", "PROMOTION_UNAVAILABLE", 200, batch)
	check(10000)
	post(path+"/"+winner+"/cancel", obj{"version": 3}, 200)
	check(0)
	fresh, _ := quote()
	next := post(fresh.path, fresh.body, 200)
	check(10000)
	providerRoute(t, p, owner, "POST", offers+"/"+promo+"/withdraw", nil, 200)
	check(10000)
	post(path+"/"+next["id"].(string)+"/cancel", obj{"version": 3}, 200)
	check(0)
	mustStatus(t, p.asUser(buyer, "DELETE", cart+"/"+item, nil, ids.New().String()), 200)
	t.Log("J13 rejected expired quote, enforced one coupon budget and released it on cancellation")
}
