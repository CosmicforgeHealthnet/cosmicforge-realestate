package e2e

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// The approved cabinet can also be made to measured dimensions. Use
// separate raw material stock so normal retail stock and holds stay untouched.
func exerciseFactoryPayment(t *testing.T, p *crossEnv, provider, buyer, other, product, sku, installation string, template map[string]any) {
	t.Helper()
	t.Log("Manufacturing quote, production and collection")
	providerTestPolicy(t, p, "VENDOR_MANUFACTURING", "MADE_TO_ORDER", "MANUFACTURING", "MANUFACTURING")
	owner := platform.VendorArtisanAPIPrefix + "/vendor"
	post := func(path string, in any, status int) map[string]any {
		t.Helper()
		return providerRoute(t, p, provider, "POST", owner+path, in, status)
	}
	warehouse := post("/warehouses", map[string]any{"workspace_id": template["workspace_id"], "name": "Cabinet workshop", "region": "NG-LA", "address": "Dedicated production bay"}, 201)["id"].(string)
	raw := maps.Clone(template)
	raw["title"], raw["description"] = "Oak cabinet panels", "Prefinished oak side panels for cabinets"
	raw["category_type_id"] = projectCabinetType
	raw["attributes"] = map[string]any{"brand": "Home furniture", "unit_of_sale": "PIECE", "condition": "NEW"}
	raw["listing_modes"] = []string{"READY_STOCK"}
	raw["variants"] = []map[string]any{{"sku": "FACTORY-RAW", "label": "Oak panel", "price_minor": 50000}}
	materials := post("/products", raw, 201)
	materialSKU := materials["variants"].([]any)[0].(map[string]any)["id"].(string)
	lot := post("/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": materialSKU, "batch": "RAW-201", "qty": "2", "unit": "PIECE", "owner_ref": "VENDOR"}, 201)["lot_id"].(string)
	const orders = "/api/v1/marketplace/custom-orders"
	brief := map[string]any{"product_id": product, "product_version": 1, "sku_id": sku, "quantity": "1", "unit": "PIECE", "brief": "One fitted oak display cabinet with glazed doors"}
	id := providerRoute(t, p, buyer, "POST", orders, brief, 201)["id"].(string)
	if mine, theirs := asText(providerRoute(t, p, buyer, "GET", orders, nil, 200)), asText(providerRoute(t, p, other, "GET", orders, nil, 200)); !strings.Contains(mine, id) || strings.Contains(theirs, id) {
		t.Fatalf("orders of the customer %s and of somebody else %s", mine, theirs)
	}
	customer := orders + "/" + id
	root := "/custom-orders/" + id
	prod := "/production-orders/" + id
	act := func(action string, body any, status int) map[string]any {
		t.Helper()
		return providerRoute(t, p, buyer, "POST", customer+"/"+action, body, status)
	}
	detail := func() map[string]any { t.Helper(); return providerRoute(t, p, buyer, "GET", customer, nil, 200) }
	version := func() int { t.Helper(); return int(detail()["version"].(float64)) }
	providerRoute(t, p, other, "GET", customer, nil, 404)
	design := map[string]any{"version": 1, "width_mm": 1600, "height_mm": 1000, "depth_mm": 660, "material": "White oak", "finish": "Smooth", "sample_reference": "OAK-01", "design": "Custom fitted cabinet"}
	digest := post(root+"/specifications", design, 200)["digest"]
	act("approve-design", map[string]any{"version": 2, "digest": digest}, 200)
	quote := map[string]any{"version": 3, "design_digest": digest, "total_minor": 240000, "deposit_minor": 50000, "currency": "NGN", "lead_days": 2, "terms": "No installation included", "valid_until": time.Now().UTC().Add(45 * time.Minute)}
	approved := post(root+"/quote", quote, 200)["digest"]
	act("accept", map[string]any{"version": 4, "digest": digest}, 409)
	act("accept", map[string]any{"version": 4, "digest": approved}, 200)
	pay := func(phase, state string, version int, base float64) string {
		t.Helper()
		post(root+"/earnings", map[string]int{"version": version}, 200)
		path := customer + "/" + phase
		terms := providerRoute(t, p, buyer, "GET", path, nil, 200)
		if terms["agreement_digest"] != approved || terms["deposit_minor"] != base || terms["amount_minor"] != base*101/100 || terms["fee_minor"] != base*2/100 {
			t.Fatal("incorrect installment", terms)
		}
		consent := map[string]any{"version": terms["version"], "amount_minor": base, "deposit_minor": base, "agreement_digest": approved, "terms_digest": terms["terms_digest"], "authorize_payment": true}
		act(phase, consent, 409)
		consent["amount_minor"] = terms["amount_minor"]
		var invoice string
		intent := fundProviderCharge(t, p, buyer, path, consent, func() {
			if phase == "balance" {
				invoice = issueProviderInvoice(t, p, provider, template["workspace_id"].(string), "MANUFACTURING", id, 242400)
				checkProviderInvoice(t, p, provider, invoice, "PARTIAL", 50500, 0, 191900)
				checkOutstandingInvoice(t, p, provider, template["workspace_id"].(string), invoice, id, 191900)
			}
		})
		eventually(t, 90*time.Second, "seller verifies "+phase, func() bool { return detail()["state"] == state })
		if invoice != "" {
			checkProviderInvoice(t, p, provider, invoice, "COLLECTED", 242400, 0, 0)
			checkOutstandingInvoice(t, p, provider, template["workspace_id"].(string), invoice, id, 0)
		}
		return intent
	}
	first := pay("deposit", "APPROVED", 5, 50000)
	plan := map[string]any{"order_id": id, "version": 8, "warehouse_id": warehouse, "batch": "CUSTOM-101", "starts_at": time.Now().UTC().Add(-time.Minute), "due_at": time.Now().UTC().Add(2 * time.Hour), "materials": []any{map[string]any{"lot_id": lot, "unit": "PIECE", "quantity": "2", "cost_minor": 100000}}, "route": []string{"Join panels and fit doors"}}
	post("/production-orders", plan, 200)
	post(prod+"/consume", map[string]any{"version": 9, "waste_by_lot": map[string]string{lot: "0"}}, 200)
	// The maker may propose another finish. Nothing changes until the
	// customer of this order accepts exactly that proposal.
	vary := func(finish string, accept bool) {
		t.Helper()
		before := detail()
		proposal := map[string]any{"version": version(), "specification_digest": before["specification_digest"], "finish": finish, "sample_reference": "OAK-02", "reason": "The approved lacquer is out of stock", "due_at": time.Now().UTC().Add(3 * time.Hour).Truncate(time.Second), "valid_until": time.Now().UTC().Add(time.Hour)}
		offered := post(root+"/variations", proposal, 200)["digest"]
		choice := map[string]any{"version": version(), "digest": offered, "accept": accept}
		providerRoute(t, p, other, "POST", customer+"/decide-variation", choice, 404)
		act("decide-variation", map[string]any{"version": version(), "digest": before["specification_digest"], "accept": true}, 409)
		act("decide-variation", choice, 200)
		act("decide-variation", choice, 409)
		want := before["finish"]
		if accept {
			want = finish
		}
		if d := detail(); d["finish"] != want || d["pending_variation"] != nil {
			t.Fatal("finish after the decision", d)
		}
	}
	vary("Matte", false)
	vary("Brushed", true)
	step := map[string]any{"version": version(), "step": 1, "labour_cost_minor": 5000, "equipment_cost_minor": 1000, "operator": "Operator One", "equipment": "Router", "note": "Fitted approved panels"}
	post(prod+"/steps", step, 200)
	check := func(outcome, report string) {
		t.Helper()
		post(prod+"/quality-check", map[string]any{"version": version(), "outcome": outcome, "report": report}, 200)
	}
	check("REJECT", "Rough cabinet edge")
	finish := map[string]any{"version": version(), "reason": "Factory finish", "serial": "CAB-101"}
	post(prod+"/complete", finish, 409)
	step["version"], step["note"] = version(), "Polished cabinet edge"
	post(prod+"/steps", step, 200)
	check("PASS", "Finish approved")
	// The customer inspects what passed, finds a defect, and gets it repaired.
	defect := map[string]any{"version": version(), "reason": "One door does not close flush"}
	providerRoute(t, p, other, "POST", customer+"/defects", defect, 404)
	if d := act("defects", defect, 200); d["state"] != "REWORK" {
		t.Fatal("reported defect", d)
	}
	act("defects", defect, 409)
	step["version"], step["note"] = version(), "Aligned the door"
	post(prod+"/steps", step, 200)
	check("PASS", "Doors close flush")
	act("inspect", map[string]any{"version": version(), "digest": detail()["digest"]}, 200)
	finish["version"] = version()
	post(prod+"/complete", finish, 200)
	post(prod+"/complete", finish, 409)
	proof := map[string]any{"version": version(), "tracking_reference": "dispatch-21", "valid_until": time.Now().UTC().Add(time.Hour), "code": "0e10e01100aaa777"}
	post(root+"/dispatch", proof, 409)
	if first == pay("balance", "PAID", version(), 190000) {
		t.Fatal("installments shared an intent")
	}
	proof["version"] = version()
	post(root+"/dispatch", proof, 200)
	act("receive", map[string]any{"version": version(), "code": "4444444444444444"}, 409)
	act("receive", map[string]any{"version": version(), "code": proof["code"]}, 200)
	act("receive", map[string]any{"version": version(), "code": proof["code"]}, 409)
	if d := detail(); d["state"] != "DELIVERED" || d["delivery"].(map[string]any)["warranty_until"] == nil || d["delivery"].(map[string]any)["serial"] != "CAB-101" {
		t.Fatal("missing delivery warranty", d)
	}
	if v := providerRoute(t, p, provider, "GET", owner+"/inventory/"+lot+"/reconciliation", nil, 200); v["balanced"] != true {
		t.Fatal("unbalanced material consumption", v)
	}
	act("installation", map[string]any{"version": version(), "booking_id": installation}, 200)
	act("installation", map[string]any{"version": version(), "booking_id": installation}, 409)
	// Claim, disputed repair and return stay with the order until the
	// customer says that they are settled.
	say := func(action, reason, state string) {
		t.Helper()
		body := map[string]any{"version": version(), "reason": reason}
		providerRoute(t, p, other, "POST", customer+"/"+action, body, 404)
		if d := act(action, body, 200); d["state"] != state {
			t.Fatal(action, d)
		}
		act(action, body, 409)
	}
	remedy := func(reason string) {
		t.Helper()
		post(root+"/remedy", map[string]any{"version": version(), "reason": reason}, 200)
	}
	say("claim", "The latch does not close", "WARRANTY_CLAIM")
	remedy("Replacement latch")
	say("dispute", "The wrong latch was supplied", "REMEDY_DISPUTED")
	remedy("Matching latch installed")
	say("resolve", "The repair is accepted", "DELIVERED")
	say("return", "The outer panel was damaged", "WARRANTY_CLAIM")
	remedy("Panel repaired on site")
	say("resolve", "The repair is accepted", "DELIVERED")
	// An order that nobody paid for can be cancelled by its customer.
	unwanted := providerRoute(t, p, buyer, "POST", orders, brief, 201)["id"].(string)
	stop := map[string]any{"version": 1, "reason": "No longer required"}
	providerRoute(t, p, other, "POST", orders+"/"+unwanted+"/cancel", stop, 404)
	if d := providerRoute(t, p, buyer, "POST", orders+"/"+unwanted+"/cancel", stop, 200); d["state"] != "CANCELLED" {
		t.Fatal("cancelled order", d)
	}
	providerRoute(t, p, buyer, "POST", orders+"/"+unwanted+"/cancel", stop, 409)
	t.Log("Custom cabinet delivered with a separate installation booking")
}
