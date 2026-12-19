package e2e

import (
	"maps"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A verified hotel orders repair materials at the supplier's latest public
// wholesale tier. It cannot inherit a Marketplace customer's private rates.
func exerciseHotelWholesale(t *testing.T, p *crossEnv, b *bizEnv, seller, product, sku, warehouse string, admins *policyAdminSet, goods map[string]any) {
	t.Helper()
	const vendor = platform.VendorArtisanAPIPrefix + "/vendor"
	type obj = map[string]any
	type record struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
	}
	post := func(path string, data any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(seller, "POST", vendor+path, data), want)
	}
	const gross int64 = 2 * 810000
	amount := gross + gross/100
	policy := maps.Clone(goods)
	policy["version"] = "hotel-procurement-v1"
	policy["policy_key"] = "VENDOR_WHOLESALE"
	policy["contract_type"] = "WHOLESALE"
	policy["evidence_services"] = []string{string(platform.BusinessOperationsService)}
	policyID, v := admins.draftAndSubmit(p, policy)
	admins.approve(p, admins.approver, admins.approverMFA, policyID, v)
	mustStatus(t, admins.call(p, admins.author, "POST", "/financial-policies/"+policyID.String()+"/activate", obj{}, ""), 200)
	post("/inventory/receive", obj{"warehouse_id": warehouse, "sku_id": sku, "batch": "HOTEL-BULK", "qty": "2", "unit": "BAG", "owner_ref": "VENDOR"}, 201)
	plan := obj{"product_version": 1, "expected_version": 2, "sku_id": sku, "mode": "ALL_UNITS", "wholesale": true, "minimum_qty": "2", "tiers": []obj{{"unit_price_minor": 810000}}}
	book := dataOf[record](t, post("/products/"+product+"/prices", plan, 201))
	var page struct {
		Items []struct {
			Book    ids.ID `json:"wholesale_price_book_id"`
			Product ids.ID `json:"listing_id"`
			Variant ids.ID `json:"variant_id"`
			Minimum string `json:"minimum_quantity"`
		}
	}
	b.must(b.owner, "GET", "/supply/catalogue?kind=wholesale&property_id="+b.property.String(), nil, 200).data(t, &page)
	if len(page.Items) != 1 || page.Items[0].Book != book.ID || page.Items[0].Product.String() != product || page.Items[0].Variant.String() != sku || page.Items[0].Minimum != "2" {
		t.Fatal("hotel wholesale catalogue lost current public pricing")
	}
	var periods struct{ Items []record }
	b.must(b.owner, "GET", "/fiscal-periods", nil, 200).data(t, &periods)
	if len(periods.Items) != 1 {
		t.Fatal("missing existing project fiscal period")
	}
	create := func(path string, data any) record {
		t.Helper()
		return dataOf[record](t, b.must(b.owner, "POST", path, data, 201))
	}
	centre := create("/cost-centres", obj{"property_id": b.property, "code": "HOTEL", "name": "Hotel supplies", "reason": "Facilities maintenance"})
	budget := create("/budgets", obj{"cost_centre_id": centre.ID, "fiscal_period_id": periods.Items[0].ID, "currency": "NGN", "reason": "Approved hotel supplies", "lines": []obj{{"line_no": 1, "category": "MAINTENANCE", "amount_minor": amount, "approval_threshold_minor": 10000}}})
	approve := func(action string, operation any) ids.ID {
		t.Helper()
		return b.approval(action, "finance:approve", "", &amount, "NGN", operation, "COMPANY", b.owner.org)
	}
	activation := approve("COMMERCIAL_BUDGET_ACTIVATION", obj{"budget_id": budget.ID, "budget_version": 1})
	b.must(b.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", obj{"version": budget.Version, "approval_id": activation, "reason": "Independent hotel procurement approval"}, 200)
	terms := obj{"source_version": b.node(b.property).Version, "listing_id": product, "listing_version": 1, "variant_id": sku, "unit": "BAG", "quantity": "2", "amount_minor": amount, "goods_tax_minor": gross / 100, "currency": "NGN", "deadline": time.Now().UTC().Add(20 * time.Minute), "wholesale_price_book_id": book.ID}
	request := obj{"property_id": b.property, "budget_id": budget.ID, "budget_line_no": 1, "action": domainkit.ManagedPurchase, "terms": terms}
	pending := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "POST", "/supply/purchase-requests", request, 201))
	path := "/supply/orders/" + pending.ID.String()
	decision := obj{"version": pending.Version, "action": "AUTHORIZE", "digest": pending.Digest}
	b.must(b.owner, "POST", path+"/approve", decision, 403)
	decision["approval_id"] = approve("COMMERCIAL_EXPENSE_APPROVAL", obj{"supply_order_id": pending.ID, "digest": pending.Digest, "decision": "AUTHORIZE", "version": pending.Version})
	b.must(b.owner, "POST", path+"/approve", decision, 200)
	refresh := func(state string) domainkit.SupplyOrder {
		t.Helper()
		for range 4 {
			current := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", path, nil, 200))
			if current.State == state && current.Provider != nil && current.Pending == nil {
				return current
			}
			res := b.call(b.owner, "POST", path+"/reconcile", obj{"version": current.Version})
			if res.status == 409 {
				time.Sleep(150 * time.Millisecond)
				continue
			}
			observed := dataOf[domainkit.SupplyOrder](t, mustStatus(t, res, 200))
			if observed.State == state && observed.Provider != nil && observed.Pending == nil {
				return observed
			}
		}
		t.Fatalf("hotel order did not reach %s", state)
		return domainkit.SupplyOrder{}
	}
	reserved := refresh("RESERVED")
	post("/managed-supply/"+reserved.Provider.ID.String()+"/dispatch", obj{"version": reserved.Provider.Version, "quantity": "2", "reference": "HOTEL-REPAIRS"}, 200)
	sent := refresh("DISPATCHED")
	if len(sent.Provider.Deliveries) != 1 {
		t.Fatal("expected one hotel delivery")
	}
	b.must(b.owner, "POST", path+"/approve", obj{"action": "ACCEPT", "version": sent.Version, "digest": sent.Provider.Deliveries[0].Digest}, 200)
	accepted := refresh("ACCEPTED")
	if accepted.Provider.Deliveries[0].Decision != "ACCEPT" || accepted.Terms.WholesaleBook == nil || *accepted.Terms.WholesaleBook != book.ID {
		t.Fatal("missing hotel delivery acceptance")
	}
	exerciseBusinessInvoice(t, p, b, seller, pending.ID, policyID, gross, nil)
}
