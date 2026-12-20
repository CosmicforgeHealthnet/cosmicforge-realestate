package e2e

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A verified hotel orders repair materials at the supplier's latest public
// wholesale tier. It cannot inherit a Marketplace customer's private rates.
func exerciseHotelWholesale(t *testing.T, p *crossEnv, b *bizEnv, seller, workspace, category, product, sku, warehouse string, admins *policyAdminSet, goods map[string]any) {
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
	version := b.node(b.property).Version
	if consolidatePropertyOperations() {
		exerciseHotelRFQ(t, p, b, seller, workspace, category, product, sku, budget.ID, version, amount)
	}
	terms := obj{"source_version": version, "listing_id": product, "listing_version": 1, "variant_id": sku, "unit": "BAG", "quantity": "2", "amount_minor": amount, "goods_tax_minor": gross / 100, "currency": "NGN", "deadline": time.Now().UTC().Add(20 * time.Minute), "wholesale_price_book_id": book.ID}
	request := obj{"property_id": b.property, "budget_id": budget.ID, "budget_line_no": 1, "action": domainkit.ManagedPurchase, "terms": terms}
	const purchase = "/supply/purchase-requests"
	if consolidatePropertyOperations() {
		// The independent checker has finance:approve, not finance:write.
		b.must(b.approver, "POST", purchase, request, 403)
	}
	postOrder := func(path string, body obj, want int) domainkit.SupplyOrder {
		t.Helper()
		b.stepUp(b.owner)
		key := ids.New().String()
		issue := func() domainkit.SupplyOrder {
			t.Helper()
			r := send(t, "POST", p.gateway+"/api/v1/business"+path, b.owner.access, "", body, key)
			return dataOf[domainkit.SupplyOrder](t, mustStatus(t, r, want))
		}
		first := issue()
		if consolidatePropertyOperations() {
			if replay := issue(); replay.ID != first.ID || replay.Digest != first.Digest || replay.Version != first.Version || replay.State != first.State {
				t.Fatal("supply request changed on replay")
			}
		}
		return first
	}
	pending := postOrder(purchase, request, 201)
	var rival domainkit.SupplyOrder
	var rivalApproval ids.ID
	if consolidatePropertyOperations() {
		// Both proposals fit individually before either commits the line.
		rival = dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "POST", purchase, request, 201))
		if rival.ID == pending.ID || rival.State != "PENDING" {
			t.Fatal("missing independent competing proposal")
		}
		rivalApproval = approve("COMMERCIAL_EXPENSE_APPROVAL", obj{"supply_order_id": rival.ID, "digest": rival.Digest, "decision": "AUTHORIZE", "version": rival.Version})
	}
	path := "/supply/orders/" + pending.ID.String()
	decision := obj{"version": pending.Version, "action": "AUTHORIZE", "digest": pending.Digest}
	b.must(b.owner, "POST", path+"/approve", decision, 403)
	decision["approval_id"] = approve("COMMERCIAL_EXPENSE_APPROVAL", obj{"supply_order_id": pending.ID, "digest": pending.Digest, "decision": "AUTHORIZE", "version": pending.Version})
	approved := postOrder(path+"/approve", decision, 200)
	if consolidatePropertyOperations() {
		if approved.ID != pending.ID || approved.Digest != pending.Digest || approved.State != "AUTHORIZED" {
			t.Fatal("approval changed the source order")
		}
		other := "/supply/orders/" + rival.ID.String()
		declined := b.must(b.owner, "POST", other+"/approve", obj{"version": rival.Version, "action": "AUTHORIZE", "digest": rival.Digest, "approval_id": rivalApproval}, 409)
		if !strings.Contains(string(declined.body), "BUDGET_EXCEEDED") {
			t.Fatal("competing commitment was not blocked by the current budget")
		}
		blocked := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", other, nil, 200))
		if blocked.ID != rival.ID || blocked.State != "PENDING" || blocked.Version != rival.Version || blocked.Provider != nil || blocked.Pending != nil {
			t.Fatal("over-budget proposal advanced or reached a supplier")
		}
	}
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

// The private tender exercises the original Business-to-supplier channel.
// Quoting never consumes a budget or locks stock for the wholesale order.
func exerciseHotelRFQ(t *testing.T, p *crossEnv, b *bizEnv, seller, workspace, category, product, sku string, budget ids.ID, sourceVersion, ceiling int64) {
	t.Helper()
	type obj = map[string]any
	type tender struct {
		Grant    domainkit.SupplyRFQ        `json:"grant"`
		Supplier *domainkit.SupplyRFQStatus `json:"supplier"`
		Version  int64                      `json:"version"`
		State    string                     `json:"state"`
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	invited := ids.MustParse(workspace)
	request := domainkit.SupplyRFQ{
		Property: b.property, SourceVersion: sourceVersion, Budget: budget, Line: 1, Region: "NG-LA", Ceiling: ceiling, Deadline: now.Add(10 * time.Minute),
		Sellers: []ids.ID{invited},
		Lines:   []domainkit.SupplyRFQLine{{Type: ids.MustParse(category), Specification: "Approved Portland cement", Unit: "BAG", Quantity: "2", Grades: []string{"42.5"}, Due: now.Add(45 * time.Minute)}},
	}
	proposed := dataOf[tender](t, b.must(b.owner, "POST", "/supply/rfqs", request, 201))
	g := proposed.Grant
	if proposed.State != "PROPOSED" || !g.Valid(now) || g.Organisation != b.owner.org || g.Property != b.property || g.Budget != budget || g.Ceiling != ceiling || len(g.Lines) != 1 || len(g.Sellers) != 1 || g.Sellers[0] != invited {
		t.Fatal("wrong corporate tender or purchasing authority")
	}
	path := "/supply/rfqs/" + g.ID.String()
	decision := obj{"version": proposed.Version, "digest": g.Digest}
	b.must(b.owner, "POST", path+"/approve", decision, 403)
	approval := b.approval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", "", &ceiling, "NGN", obj{"supply_rfq_id": g.ID, "digest": g.Digest, "decision": "PUBLISH", "version": proposed.Version}, "COMPANY", b.owner.org)
	decision["approval_id"] = approval
	b.must(b.owner, "POST", path+"/approve", decision, 200)
	observe := func(offers int) domainkit.SupplyRFQStatus {
		t.Helper()
		var status domainkit.SupplyRFQStatus
		eventually(t, 20*time.Second, "signed Business RFQ readback", func() bool {
			current := dataOf[tender](t, b.must(b.owner, "GET", path, nil, 200))
			if current.Grant.Digest != g.Digest || current.Grant.Approval != approval {
				t.Fatal("tender approval or digest changed")
			}
			if v := current.Supplier; v != nil && len(v.Offers) == offers {
				if current.State != "PUBLISHED" || v.State != "OPEN" || v.Request != g.ID || v.Digest != g.Digest || v.Committed != 0 {
					t.Fatal("unexpected corporate tender state or spend")
				}
				status = *v
				return true
			}
			// The recovery worker can commit the same projection first.
			r := b.call(b.owner, "POST", path+"/reconcile", obj{"version": current.Version})
			if r.status != 409 {
				mustStatus(t, r, 200)
			}
			return false
		})
		return status
	}
	observe(0)
	const tenders = platform.VendorArtisanAPIPrefix + "/vendor/procurement/rfqs"
	offer := obj{"basis": "STOCK", "product_id": product, "product_version": 1, "sku_id": sku, "quantity": "2", "unit_minor": 810000, "tax_per_unit_minor": 8100, "shipping_per_unit_minor": 0, "brand": "Test Cement", "grade": "42.5", "lead_days": 0, "warranty": "Manufacturer terms apply", "terms": "Pickup only", "expires_at": now.Add(30 * time.Minute)}
	bid := obj{"line_id": g.Lines[0].ID, "expected_version": 0, "seller_id": ids.New(), "offer": offer}
	target := tenders + "/" + g.ID.String() + "/bids"
	mustStatus(t, p.as(seller, "POST", target, bid), 404)
	bid["seller_id"] = invited
	var accepted struct{ ID ids.ID }
	mustStatus(t, p.as(seller, "POST", target, bid), 201).data(t, &accepted)
	v := observe(1).Offers[0]
	if v.Award.Bid != accepted.ID || v.Seller != invited || v.Award.Digest != v.ComputeDigest() || v.Award.Line != g.Lines[0].ID || v.Product.String() != product || v.Variant.String() != sku || v.Price != 810000 || v.Tax != 8100 || v.Shipping != 0 || v.Quantity != "2" {
		t.Fatal("Business received an unrelated quote or altered price")
	}
}
