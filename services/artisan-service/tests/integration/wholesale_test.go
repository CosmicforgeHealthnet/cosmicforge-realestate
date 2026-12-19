package integration

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestWholesalePrices(t *testing.T) {
	payment := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		if r.Method != "POST" || r.URL.Path != "/internal/v1/financial-policies/resolve" || json.NewDecoder(r.Body).Decode(&b) != nil || b["policy_key"] != "VENDOR_WHOLESALE" || b["contract_type"] != "WHOLESALE" || b["product"] != "GOODS" {
			t.Error("wrong wholesale policy", b)
			http.NotFound(w, r)
			return
		}
		approvedPreviewTerms(b, ids.New(), time.Now().UTC().Add(-time.Hour), map[string]int{"GOODS": 500})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": b})
	})
	exerciseCommerce(t, exerciseWholesale, payment)
}
func exerciseWholesale(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
	ctx := t.Context()
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post := func(path string, data any) domaintest.Response {
		return k.Actor(owner, "POST", path, ids.New().String(), data)
	}
	path := "/vendor/products/" + line.Product.String() + "/prices"
	body := map[string]any{"product_version": 1, "expected_version": 0, "sku_id": line.Variant, "mode": "ALL_UNITS", "wholesale": true, "tiers": []any{map[string]int{"unit_price_minor": 80}}}
	expect(post(path, body), 400)
	body["minimum_qty"] = "2"
	expect(post(path, body), 409)
	setModel := func(model string) {
		t.Helper()
		tag, e := k.RT.Pool.Exec(ctx, `UPDATE provider_role_applications a SET state='EVIDENCE_REQUIRED',details=jsonb_build_object('merchant_models',jsonb_build_array($2::text))
 FROM provider_onboarding_flows f JOIN vendor_warehouses w ON w.workspace_id=f.workspace_id
 WHERE a.flow_id=f.id AND w.id=$1 AND a.role='VENDOR'`, warehouse, model)
		if e != nil || tag.RowsAffected() != 1 {
			t.Fatal("merchant model fixture", e)
		}
	}
	setModel("WHOLESALE")
	book := expect(post(path, body), 201)
	if book["wholesale"] != true {
		t.Fatal(book)
	}
	price := expect(post("/vendor/quotes/preview", map[string]any{"price_book_id": book["id"], "qty": "3"}), 201)
	preview := "/finance/fee-preview?preview_id=" + price["id"].(string)
	expect(k.Actor(owner, "GET", preview, "", nil), 404)
	if got := expect(k.Actor(owner, "GET", preview+"&kind=VENDOR_WHOLESALE", "", nil), 200); got["gross_minor"] != 240.0 || got["fee_minor"] != 12.0 || got["locked"] != false {
		t.Fatal(got)
	}
	buyer := ids.New()
	call := func(action string, in any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/commerce/"+action, ids.New().String(), in)
	}
	quote := func(lines ...domainkit.CommerceLine) domaintest.Response {
		return call("quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: ids.New(), Currency: "NGN", Delivery: "UNSELECTED", Lines: lines})
	}
	small := line
	small.Quantity = "1"
	expect(quote(small), 422)
	retail := line
	err := k.RT.Pool.QueryRow(ctx, `SELECT p.id,k.variant_id FROM vendor_products p JOIN provider_workspaces w ON w.id=p.workspace_id JOIN vendor_product_skus k ON k.product_id=p.id WHERE w.created_by=$1`, other).Scan(&retail.Product, &retail.Variant)
	if err != nil {
		t.Fatal(err)
	}
	expect(quote(retail, line), 409)
	r := quote(line)
	expect(r, 200)
	var data struct{ Data domainkit.CommerceQuote }
	if err = json.Unmarshal(r.Raw, &data); err != nil {
		t.Fatal(err)
	}
	q := data.Data
	if len(q.Lines) != 1 || !q.Lines[0].Wholesale || q.Amount != 240 || q.Lines[0].Book == nil || q.Lines[0].Book.String() != book["id"] {
		t.Fatal(string(r.Raw))
	}
	c := domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: q.Checkout, Quote: q.ID, Digest: q.Digest}
	setModel("RETAIL")
	expect(call("commitments/hold", c), 409)
	setModel("WHOLESALE")
	expect(call("commitments/hold", c), 200)
	expect(call("commitments/cancel", c), 200)
}
