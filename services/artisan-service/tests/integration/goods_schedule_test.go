package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"testing"
	"time"
)

func TestFutureGoodsSchedules(t *testing.T) { exerciseCommerce(t, exerciseSchedule) }

func exerciseSchedule(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
	ctx := t.Context()
	type body = map[string]any
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	buyer := ids.New()
	request := func(actor ids.ID, method, path, key string, data any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, method, "/vendor-artisan/commerce/"+path, key, data)
	}
	send := func(path string, data any, code int) body {
		t.Helper()
		return expect(request(buyer, "POST", path, ids.New().String(), data), code)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	var workspace ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT workspace_id FROM vendor_warehouses WHERE id=$1", warehouse).Scan(&workspace); e != nil {
		t.Fatal(e)
	}
	// Seller's second approved product with a separately published supply policy.
	alternate := line
	alternate.Product, alternate.Variant = ids.New(), ids.New()
	exec(`WITH created AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version)
 SELECT $1,workspace_id,category_type_id,'PUBLISHED',1 FROM vendor_products WHERE id=$3 RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT $1,1,schema_version,schema_snapshot,payload||$2::jsonb,created_by FROM vendor_product_versions WHERE product_id=$3 AND version=1`,
		alternate.Product, body{"title": "Imported binder", "supply": body{"lead_days": 2, "backorder": "REQUEST_QUOTE"}, "listing_modes": []string{"PREORDER", "RFQ", "READY_STOCK"}, "variants": []any{body{"id": alternate.Variant, "label": "Alternative", "price_minor": 125}}}, line.Product)
	exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision)
 SELECT $1,1,policy_id,category_case_id,repeat('c',64),$2,'KEEP' FROM vendor_publication_reviews WHERE product_id=$3`, alternate.Product, ids.New(), line.Product)
	exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'SCHEDULED',$3)`, workspace, alternate.Product, alternate.Variant)
	demand := domainkit.GoodsScheduleDemand{Buyer: buyer, GoodsScheduleInput: domainkit.GoodsScheduleInput{Line: line, Model: "PREORDER", Start: time.Now().UTC().Add(72 * time.Hour), Count: 1}}
	send("goods-schedules", demand, 409)
	demand.Line = alternate
	early := demand
	early.Start = time.Now().UTC().Add(time.Hour)
	send("goods-schedules", early, 409)
	send("goods-schedules", demand, 201)
	demand.Model = "BACKORDER"
	back := send("goods-schedules", demand, 201)
	id := ids.MustParse(back["id"].(string))
	sellerPath := "/vendor/goods-schedules/" + id.String() + "/offer"
	offer := domainkit.GoodsProposal{Line: line, Limit: 350, Expires: time.Now().UTC().Add(time.Hour)}
	expect(k.Actor(other, "POST", sellerPath, ids.New().String(), offer), 404)
	offer.Line.Quantity = "2"
	expect(k.Actor(owner, "POST", sellerPath, ids.New().String(), offer), 409)
	offer.Line = line
	accepted := expect(k.Actor(owner, "POST", sellerPath, ids.New().String(), offer), 201)
	if accepted["substitution"] != true {
		t.Fatal(accepted)
	}
	read := func(actor ids.ID, id ids.ID, want int) body {
		t.Helper()
		return expect(request(actor, "GET", "goods-schedules/"+id.String(), "", nil), want)
	}
	read(ids.New(), id, 404)
	if read(buyer, id, 200)["offer"].(body)["line"].(body)["product_id"] != line.Product.String() {
		t.Fatal("hidden substitution")
	}
	action := domainkit.BuyerScheduleAction{ID: id, Buyer: buyer, GoodsScheduleAction: domainkit.GoodsScheduleAction{Action: "ACCEPT", Terms: strings.Repeat("x", 64)}}
	act := func(want int) body { t.Helper(); return send("goods-schedules/actions", action, want) }
	act(409)
	action.Terms = accepted["terms_digest"].(string)
	act(200)
	action.Action, action.Occurrence = "RELEASE", 1
	act(409)
	// A currently available recurring request is released by purchaser
	// choice only. Later dates are closed and cancellation leaves this
	// first checkout untouched.
	demand.Model, demand.Line, demand.Count, demand.Interval = "RECURRING", line, 3, 7
	demand.Start = time.Now().UTC().Add(-time.Minute)
	id = ids.MustParse(send("goods-schedules", demand, 201)["id"].(string))
	sellerPath = "/vendor/goods-schedules/" + id.String() + "/offer"
	approved := expect(k.Actor(owner, "POST", sellerPath, ids.New().String(), offer), 201)
	action.ID, action.Action, action.Terms, action.Occurrence = id, "ACCEPT", approved["terms_digest"].(string), 0
	act(200)
	action.Action, action.Occurrence = "RELEASE", 2
	act(409)
	action.Occurrence = 1
	checkout := ids.MustParse(act(200)["checkout_id"].(string))
	if act(200)["checkout_id"] != checkout.String() {
		t.Fatal("duplicate checkout")
	}
	action.Action, action.Occurrence = "CANCEL", 0
	act(200)
	v := read(buyer, id, 200)
	if v["state"] != "CANCELLED" || v["releases"].([]any)[0].(body)["checkout_id"] != checkout.String() {
		t.Fatal(v)
	}
	seller := k.Actor(owner, "GET", "/vendor/goods-schedules/"+id.String(), "", nil)
	expect(seller, 200)
	if strings.Contains(string(seller.Raw), checkout.String()) || strings.Contains(string(seller.Raw), buyer.String()) {
		t.Fatal("buyer history exposed")
	}
	if len(k.Actor(owner, "GET", "/vendor/goods-schedules?workspace_id="+workspace.String(), "", nil).Items()) != 3 {
		t.Fatal("schedule queue")
	}
	q := domainkit.QuoteRequest{Buyer: buyer, Checkout: checkout, Currency: "NGN", Delivery: "UNSELECTED", Lines: []domainkit.CommerceLine{line}}
	q.Lines[0].Quantity = "1"
	send("quotes", q, 409)
	q.Lines[0] = line
	quote := send("quotes", q, 200)
	hold := domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: checkout, Quote: ids.MustParse(quote["id"].(string)), Digest: quote["digest"].(string)}
	send("commitments/hold", hold, 200)
	send("commitments/cancel", hold, 200)
}
