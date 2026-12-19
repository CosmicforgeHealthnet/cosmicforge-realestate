package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestScopedPriceBooks(t *testing.T) { exerciseCommerce(t, exercisePrices) }

func exercisePrices(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
	type obj = map[string]any
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	expect := func(r domaintest.Response, want int) obj {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		if want >= 400 {
			return nil
		}
		return r.Data()
	}
	repeat, known, first := ids.New(), ids.New(), ids.New()
	collected := func(buyer ids.ID) ids.ID {
		q, h, o := ids.New(), ids.New(), ids.New()
		exec("INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at) VALUES($1,$2,$3,repeat('a',64),'{}',now()+interval '1 day')", q, buyer, ids.New())
		exec("INSERT INTO vendor_checkout_holds(id,quote_id,state) VALUES($1,$2,'PAID')", h, q)
		exec(`INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 SELECT $1,$2,workspace_id,$3,repeat('a',64),$4,'1','{}',now()+interval '1 day','COLLECTED' FROM vendor_warehouses WHERE id=$5`, o, h, ids.New(), ids.New(), warehouse)
		return o
	}
	previous := collected(known)
	another := collected(known)
	collected(repeat)
	path := "/vendor/products/" + line.Product.String() + "/prices"
	tier := func(price int) []obj { return []obj{{"unit_price_minor": price}} }
	post := func(path string, data any) domaintest.Response {
		return k.Actor(owner, "POST", path, ids.New().String(), data)
	}
	customer := obj{"prior_order_id": previous, "tiers": tier(90)}
	group := obj{"completed_orders": 1, "tiers": tier(95)}
	branch := obj{"warehouse_id": warehouse, "tiers": tier(80)}
	body := obj{"product_version": 1, "expected_version": 0, "sku_id": line.Variant, "mode": "ALL_UNITS", "tiers": tier(100), "minimum_qty": "2", "starts_at": time.Now().UTC().Add(-time.Hour), "ends_at": time.Now().UTC().Add(time.Hour)}
	for _, cases := range [][]obj{{customer, {"prior_order_id": another, "tiers": tier(90)}}, {group, group}, {branch, branch}, {{"warehouse_id": ids.New(), "tiers": tier(20)}}, {{"completed_orders": 1, "warehouse_id": warehouse, "tiers": tier(50)}}} {
		body["audiences"] = cases
		expect(post(path, body), 400)
	}
	body["audiences"] = []obj{group, customer, branch}
	expect(k.Actor(other, "POST", path, ids.New().String(), body), 404)
	book := expect(post(path, body), 201)["id"]
	listed := k.Actor(owner, "GET", "/vendor/price-books?product_id="+line.Product.String(), "", nil)
	expect(listed, 200)
	if len(listed.Items()[0].(obj)["audiences"].([]any)) != 3 || strings.Contains(string(listed.Raw), known.String()) {
		t.Fatal("price audience disclosure or omission")
	}
	preview := func(qty string) domaintest.Response {
		return post("/vendor/quotes/preview", obj{"price_book_id": book, "qty": qty})
	}
	expect(preview("1"), 422)
	saved := expect(preview("2"), 201)
	if saved["subtotal_minor"] != 200.0 {
		t.Fatal(saved)
	}
	call := func(buyer ids.ID, action string, b any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/commerce/"+action, ids.New().String(), b)
	}
	quote := func(buyer ids.ID, qty, currency string) domaintest.Response {
		l := line
		l.Quantity = qty
		return call(buyer, "quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: ids.New(), Currency: currency, Delivery: "UNSELECTED", Lines: []domainkit.CommerceLine{l}})
	}
	expect(quote(known, "1", "NGN"), 422)
	expect(quote(known, "2", "USD"), 400)
	for buyer, amount := range map[ids.ID]float64{known: 180, repeat: 190, first: 200} {
		res := quote(buyer, "2", "NGN")
		data := expect(res, 200)
		if data["subtotal_minor"] != amount || strings.Contains(string(res.Raw), previous.String()) || strings.Contains(string(res.Raw), known.String()) {
			t.Fatal("incorrect audience or private order leaked")
		}
		if buyer == known {
			hold := domainkit.CommerceHoldRequest{Buyer: buyer, Quote: ids.MustParse(data["id"].(string)), Checkout: ids.MustParse(data["checkout_ref"].(string)), Digest: data["digest"].(string)}
			expect(call(buyer, "commitments/hold", hold), 200)
			expect(call(buyer, "commitments/cancel", hold), 200)
		}
	}
	// The register's prechecked warehouse selects the counter rate.
	session, device := ids.New(), ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	coupon := obj{"variant_id": line.Variant, "product_version": 1, "code": "SAVE10", "minimum_minor": 100, "discount_minor": 10, "budget_minor": 100, "max_uses": 10, "per_buyer": 1, "starts_at": time.Now().UTC().Add(-time.Hour), "ends_at": time.Now().UTC().Add(time.Hour)}
	expect(k.ActorSession(owner, session, "POST", "/vendor/promotions", ids.New().String(), coupon), 201)
	for buyer, amount := range map[ids.ID]float64{known: 170, repeat: 180, first: 190} {
		purchase := line
		purchase.Quantity = "2"
		response := expect(call(buyer, "quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: ids.New(), Currency: "NGN", Delivery: "UNSELECTED", Lines: []domainkit.CommerceLine{purchase}, Coupons: map[string]string{line.Variant.String(): "SAVE10"}}), 200)
		if response["subtotal_minor"] != amount {
			t.Fatal("coupon applied against the wrong buyer rate")
		}
	}
	reg := expect(k.ActorSession(owner, session, "POST", "/vendor/pos/registers", ids.New().String(), obj{"warehouse_id": warehouse, "label": "Tiers"}), 201)["id"]
	stockPath := "/vendor/pos/registers/" + reg.(string) + "/stock?"
	stock := func(query string) domaintest.Response { return k.Actor(owner, "GET", stockPath+query, "", nil) }
	expect(stock("gtin=4006381333932"), 400)
	expect(stock("sku=BAG&gtin=4006381333931"), 400)
	view := stock("sku=BAG")
	expect(view, 200)
	if len(view.Items()) == 0 || view.Items()[0].(obj)["tiers"].([]any)[0].(obj)["unit_price_minor"] != 80.0 || strings.Contains(string(view.Raw), previous.String()) {
		t.Fatal("counter price disclosure or mismatch", string(view.Raw))
	}
	shift := expect(post("/vendor/pos/shifts", obj{"register_id": reg, "device_id": device, "opening_minor": 0}), 201)["id"]
	var lot ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM vendor_stock_lots WHERE sku_id=$1 AND batch='b'", line.Variant).Scan(&lot); e != nil {
		t.Fatal(e)
	}
	item := obj{"lot_id": lot, "product_id": line.Product, "product_version": 1, "variant_id": line.Variant, "quantity": "2", "unit": "BAG", "subtotal_minor": 200}
	cart := obj{"local_id": ids.New(), "device_id": device, "shift_id": shift, "currency": "NGN", "mode": "CASH", "occurred_at": time.Now().UTC(), "lines": []obj{item}, "amount_minor": 200}
	expect(post("/vendor/pos/sales", cart), 409)
	item["subtotal_minor"], cart["amount_minor"], cart["local_id"] = 160, 160, ids.New()
	expect(post("/vendor/pos/sales", cart), 201)
	body["expected_version"], body["starts_at"], body["ends_at"] = 1, time.Now().UTC().Add(time.Hour), time.Now().UTC().Add(2*time.Hour)
	old := "/vendor/price-books/" + book.(string)
	book = expect(post(path, body), 201)["id"]
	expect(k.Actor(other, "GET", old, "", nil), 404)
	revision := expect(k.Actor(owner, "GET", old, "", nil), 200)
	if revision["version"] != float64(1) || len(revision["audiences"].([]any)) != 3 {
		t.Fatal("price history changed")
	}
	expect(preview("2"), 409)
	expect(quote(first, "2", "NGN"), 409)
	history := expect(k.Actor(owner, "GET", "/vendor/quotes/"+saved["id"].(string), "", nil), 200)
	if history["subtotal_minor"] != 200.0 {
		t.Fatal("old preview rewritten")
	}
}
