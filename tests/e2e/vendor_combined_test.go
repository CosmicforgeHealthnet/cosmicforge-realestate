package e2e

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const solarCheckout = buyerPrefix + "/commerce-checkouts"

type solarPurchase struct {
	*providerJourney
	buyer, other, id, digest, booking, intent, reference, allocation, quote string
	version                                                                 int
	amount                                                                  float64
	windows, orders                                                         map[string]string
}

func (v solarCompany) checkStock(onHand, reserved string) {
	v.t.Helper()
	stock := v.request(v.owner, "GET", providerPrefix+"/vendor/inventory?workspace_id="+v.workspace, nil, 200)
	for _, item := range stock["items"].([]any) {
		lot := item.(map[string]any)
		if lot["lot_id"] == v.lot {
			if lot["on_hand"] != onHand || lot["checkout_reserved"] != reserved {
				v.t.Fatal("incorrect stock", lot)
			}
			return
		}
	}
	v.t.Fatal("missing kit inventory")
}

func (v solarCompany) exercisePackage(buyer, other string, policy ids.ID) solarPurchase {
	t := v.t
	t.Helper()
	root := providerPrefix + "/combined/packages"
	body := map[string]any{"workspace_id": v.workspace, "goods": map[string]any{"product_id": v.product, "product_version": 1, "variant_id": v.sku, "quantity": "2", "unit": "PIECE"}, "service_id": v.service, "service_version": 1, "name": "Solar pair with installation", "cancellation_terms": "Cancel together before payment. Return each unopened kit separately."}
	id := v.request(v.owner, "POST", root, body, 201)["id"].(string)
	v.request(v.owner, "POST", root+"/"+id+"/publish", map[string]int{"version": 1}, 200)
	slot := v.request(v.owner, "POST", providerPrefix+"/artisan/services/"+v.service+"/slots", map[string]any{"version": 1, "starts_at": time.Now().UTC().Add(4 * time.Hour), "time_zone": "Africa/Lagos", "region": "NG-LA"}, 201)["id"]
	const bundle = buyerPrefix + "/combined/"
	quote := func(token string) map[string]any {
		t.Helper()
		return v.request(token, "POST", bundle+"quotes", map[string]any{"package_id": id, "package_version": 1, "slot_id": slot, "property_type": "RESIDENTIAL"}, 201)
	}
	first, next := quote(other), quote(buyer)
	hold := func(token string, data map[string]any, status int) {
		t.Helper()
		v.request(token, "POST", bundle+"holds?checkout_id="+data["id"].(string), map[string]any{"version": 1, "quote_digest": data["quote"].(map[string]any)["digest"]}, status)
	}
	hold(other, first, 200)
	hold(buyer, next, 409)
	v.checkStock("6.000000", "2.000000")
	v.request(other, "POST", bundle+"cancel?checkout_id="+first["id"].(string), map[string]int{"version": 2}, 200)
	v.checkStock("6.000000", "0")
	// A definitive rejection is replayed for the same checkout even after
	// the winning buyer cancels. Ask for a fresh quote to try again.
	hold(buyer, next, 409)
	v.checkStock("6.000000", "0")
	next = quote(buyer)
	hold(buyer, next, 200)
	q := next["quote"].(map[string]any)
	booking := q["visit"].(map[string]any)["booking_id"].(string)
	c := solarPurchase{providerJourney: v.providerJourney, buyer: buyer, other: other, id: next["id"].(string), digest: q["digest"].(string), booking: booking, version: 2, amount: 253000}
	t.Log("J36 competing hold denied and replayed, cancellation freed slot and stock for fresh quote")
	c.buy(v)
	c.request(c.buyer, "POST", buyerPrefix+"/combined/transactions/"+c.id+"/release", map[string]any{"booking_id": c.booking, "report_digest": strings.Repeat("a", 64), "amount_minor": 48500, "authorize_release": true}, 409)
	t.Log("J36 paid package and reconciled goods, labour, fee and tax allocations")
	detail := "/combined/transactions/" + c.id
	v.request(other, "GET", buyerPrefix+detail, nil, 404)
	check := func(token, prefix, state string) {
		t.Helper()
		r := v.request(token, "GET", prefix+detail, nil, 200)
		if r["booking_id"] != booking || r["booking_state"] != "CONFIRMED" || r["visit_state"] == "COMPLETED" || r["order_id"] != c.orders[v.sku] || r["order_state"] != state || r["allocation_id"] != c.allocation || r["labour_minor"] != 50000.0 || r["labour_fee_minor"] != 1500.0 || r["labour_tax_minor"] != 1000.0 {
			t.Fatal("combined transaction mismatch", r)
		}
	}
	check(v.owner, providerPrefix, "PAID")
	check(buyer, buyerPrefix, "PAID")
	dashboard := providerPrefix + "/dashboard?workspace_id=" + v.workspace
	for view, amount := range map[string]float64{"ALL": 253000, "ARTISAN": 51000, "VENDOR": 202000} {
		v.request(v.owner, "PUT", providerPrefix+"/dashboard/preferences", map[string]any{"workspace_id": v.workspace, "view": view}, 200)
		stats := v.request(v.owner, "GET", dashboard, nil, 200)
		metrics := stats["metrics"].(map[string]any)
		if stats["source"] != "LIVE" || stats["view"] != view || metrics["as_of"] == nil || metrics["currency"] != "NGN" || metrics["unit"] != "minor" {
			t.Fatal("wrong role or missing reporting basis", stats)
		}
		money := metrics["financial"].(map[string]any)
		if money["gross_minor"] != amount || money["transactions"] != 1.0 || view == "ALL" && money["net_minor"] != 244500.0 {
			t.Fatal("duplicate fee or missing component", view, money)
		}
	}
	t.Log("J37 one transaction in each authorized role including combined totals")
	c.returnKit(v, policy)
	t.Log("J21 inspected and refunded one of two kits with separate installer earnings")
	check(buyer, buyerPrefix, "COLLECTED")
	c.finishInstallation(v)
	eventually(t, 90*time.Second, "goods refund reconciled separately from installer earnings", func() bool {
		stats := v.request(v.owner, "GET", dashboard+"&view=VENDOR&warehouse_id="+v.warehouse, nil, 200)
		metrics := stats["metrics"].(map[string]any)
		money := metrics["financial"].(map[string]any)
		stock := metrics["vendor"].(map[string]any)["inventory"].([]any)[0].(map[string]any)
		if metrics["artisan"] != nil || stock["sold"] != 1.0 || stock["closing"] != 5.0 {
			t.Fatal("branch or restock mismatch", metrics)
		}
		return money["gross_minor"] == 101000.0 && money["refunds_minor"] == 101000.0 && money["net_minor"] == nil
	})
	t.Log("J37 role switches, shared transaction, branch stock and restocked refund reconciled")
	t.Log("J36 one allocation, failed installation hold compensated, one kit returned while installation remains confirmed")
	return c
}

func (c *solarPurchase) releaseInstallation(unsettled *solarPurchase) {
	t := c.t
	t.Helper()
	root := buyerPrefix + "/combined/transactions/" + c.id
	details := c.request(c.buyer, "GET", root, nil, 200)
	digest, ok := details["accepted_report_digest"].(string)
	if !ok || len(digest) != 64 {
		t.Fatal("missing accepted installation report", details)
	}
	in := map[string]any{"booking_id": c.booking, "report_digest": digest, "amount_minor": 50000, "authorize_release": true}
	c.request(c.buyer, "POST", root+"/release", in, 409)
	in["amount_minor"] = 48500
	c.request(c.other, "POST", root+"/release", in, 404)
	// The second checkout is verified but not yet reconciled. The same
	// settlement pool must cover all customer and beneficiary liabilities.
	denied := send(t, "POST", c.gateway+root+"/release", c.buyer, "", in, ids.New().String())
	var result struct{ Error struct{ Code string } }
	if denied.status != 409 || json.Unmarshal(denied.body, &result) != nil || result.Error.Code != "UNFUNDED_RELEASE" {
		t.Fatalf("uncovered pool did not block release: %d %s", denied.status, denied.body)
	}
	unsettled.paymentCommand("transaction-funding", map[string]any{"intent_id": unsettled.intent, "settlement_ref": unsettled.paystack.settle(unsettled.reference), "cash_evidence_ref": "test-bank-goods", "approvers": []string{"finance-a", "finance-b"}})
	for range 2 {
		r := c.request(c.buyer, "POST", root+"/release", in, 200)
		if r["booking_id"] != c.booking || r["released_minor"] != 48500.0 {
			t.Fatal("wrong installation release", r)
		}
	}
	allocation := c.checked(c.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/allocations/"+c.allocation, nil, ""), 200)
	labour := 0
	for _, row := range allocation["lines"].([]any) {
		l := row.(map[string]any)
		if l["kind"] != "BENEFICIARY" {
			continue
		}
		if l["authority_id"] == c.booking {
			labour++
			if l["released_minor"] != 48500.0 {
				t.Fatal("incorrect installer release", l)
			}
		} else if l["released_minor"] != 0.0 {
			t.Fatal("installer release affected merchandise", l)
		}
	}
	if labour != 1 {
		t.Fatal("missing installer line")
	}
	t.Log("J36 buyer released only accepted installer earnings once after partial goods refund")
}

func (v solarCompany) exerciseSellers(second solarCompany, buyer, other string) solarPurchase {
	t := v.t
	t.Helper()
	dashboard := providerPrefix + "/dashboard?workspace_id=" + second.workspace
	second.request(second.owner, "GET", dashboard+"&view=ALL", nil, 403)
	second.request(second.owner, "GET", dashboard+"&view=ARTISAN", nil, 403)
	second.request(second.owner, "GET", dashboard+"&view=VENDOR&warehouse_id="+v.warehouse, nil, 403)
	v.request(v.owner, "GET", dashboard+"&view=VENDOR", nil, 403)
	cart := func(token string, seller solarCompany) string {
		t.Helper()
		row := v.request(token, "POST", buyerPrefix+"/commerce-carts", map[string]any{"product_id": seller.product, "product_version": 1, "variant_id": seller.sku, "quantity": "1"}, 201)
		return row["id"].(string)
	}
	quote := func(token string, lines []string) solarPurchase {
		t.Helper()
		id := v.request(token, "POST", solarCheckout, map[string]any{"cart_line_ids": lines}, 201)["id"].(string)
		q := v.request(token, "POST", solarCheckout+"/"+id+"/quote", map[string]int{"version": 1}, 200)["quote"].(map[string]any)
		return solarPurchase{providerJourney: v.providerJourney, buyer: token, id: id, digest: q["digest"].(string), version: 2}
	}
	lines := []string{cart(buyer, v), cart(buyer, second)}
	// Freeze both prices while the serialized kit is available, then exhaust
	// only the second seller. A partial hold on the first must roll back.
	refused := quote(buyer, lines)
	competing := quote(other, []string{cart(other, second)})
	competing.holdKits(true)
	refused.holdKits(false)
	v.checkStock("5.000000", "0")
	second.checkStock("1.000000", "1.000000")
	v.request(other, "POST", solarCheckout+"/"+competing.id+"/cancel", map[string]int{"version": competing.version}, 200)
	refused.holdKits(false)
	v.checkStock("5.000000", "0")
	second.checkStock("1.000000", "0")
	t.Log("J19 second seller reserved after quote, rejected hold left the first untouched and replayed after release")
	var c solarPurchase
	for _, cancel := range []bool{true, false} {
		c = quote(buyer, lines)
		c.holdKits(true)
		root := solarCheckout + "/" + c.id
		v.checkStock("5.000000", "1.000000")
		second.checkStock("1.000000", "1.000000")
		if cancel {
			v.request(buyer, "POST", root+"/cancel", map[string]int{"version": 3}, 200)
			v.checkStock("5.000000", "0")
			second.checkStock("1.000000", "0")
			continue
		}
		c.other, c.amount = other, 202000
		c.buy(v, second)
		c.exerciseDelivery(second, v)
	}
	t.Log("J19 both reservations released, then two confirmed seller orders from one payment")
	return c
}

func (c *solarPurchase) holdKits(available bool) {
	c.t.Helper()
	root := solarCheckout + "/" + c.id
	r := send(c.t, "POST", c.gateway+root+"/hold", c.buyer, "", map[string]any{"version": c.version, "quote_digest": c.digest}, ids.New().String())
	if available {
		held := c.checked(r, 200)
		if held["state"] != "HELD" || held["hold_ref"] == nil || held["version"] != 3.0 {
			c.t.Fatal("missing reservation", held)
		}
		c.version++
		return
	}
	var reply struct{ Error struct{ Code string } }
	if r.status != 409 || json.Unmarshal(r.body, &reply) != nil || reply.Error.Code != "INSUFFICIENT_STOCK" {
		c.t.Fatalf("expected second seller stock refusal, got %d %s", r.status, r.body)
	}
	after := c.request(c.buyer, "GET", root, nil, 200)
	if after["state"] != "QUOTED" || after["hold_ref"] != nil || after["pending_action"] != nil || after["version"] != 2.0 {
		c.t.Fatal("failed hold leaked into checkout", after)
	}
}

func (c *solarPurchase) buy(companies ...solarCompany) {
	t := c.t
	t.Helper()
	root := solarCheckout + "/" + c.id
	c.windows, c.orders = map[string]string{}, map[string]string{}
	var windows []string
	start := time.Now().Add(time.Hour)
	if c.booking == "" {
		start = start.Add(2 * time.Hour)
	}
	for _, v := range companies {
		// A shop has one calendar: after an earlier sale the next free hour is used.
		var id string
		for at := start; id == ""; at = at.Add(time.Hour) {
			r := send(t, "POST", v.gateway+providerPrefix+"/vendor/pickup-windows", v.owner, "", map[string]any{"warehouse_id": v.warehouse, "public_point": "Solar counter", "starts_at": at, "ends_at": at.Add(time.Hour), "capacity": 1}, ids.New().String())
			if r.status != 409 || !strings.Contains(string(r.body), "PICKUP_OVERLAP") || at.Sub(start) > 12*time.Hour {
				id = v.checked(r, 201)["id"].(string)
			}
		}
		windows = append(windows, id)
		c.windows[v.sku] = id
	}
	post := func(path string, data map[string]any, want int) map[string]any {
		t.Helper()
		return c.request(c.buyer, "POST", root+path, data, want)
	}
	post("/pickup", map[string]any{"version": c.version, "quote_digest": c.digest, "window_ids": windows}, 200)
	terms := c.request(c.buyer, "GET", root+"/terms", nil, 200)
	if terms["amount_minor"] != c.amount {
		t.Fatal("wrong total", terms)
	}
	confirm := root + "/accept"
	if c.booking != "" {
		confirm = buyerPrefix + "/combined/confirm?checkout_id=" + c.id
	}
	accepted := c.request(c.buyer, "POST", confirm, map[string]any{"version": c.version, "digest": terms["digest"], "collect_in_person": true}, 200)
	payment := map[string]any{"acceptance_id": accepted["acceptance_id"], "digest": accepted["digest"]}
	orders := post("/orders", payment, 200)["orders"].([]any)
	if len(orders) != len(companies) {
		t.Fatalf("expected %d independent orders, got %d", len(companies), len(orders))
	}
	payment["amount_minor"] = c.amount
	for _, row := range orders {
		item := row.(map[string]any)
		sku := item["lines"].([]any)[0].(map[string]any)["product"].(map[string]any)["variant_id"].(string)
		c.orders[sku] = item["id"].(string)
	}
	for i, v := range companies {
		path := providerPrefix + "/vendor/orders/" + c.orders[v.sku]
		if i > 0 {
			post("/prepare-payment", payment, 409)
			v.request(companies[0].owner, "GET", path, nil, 404)
		}
		v.request(v.owner, "POST", path+"/confirm", map[string]int{"version": 1}, 200)
		v.request(v.owner, "POST", path+"/earnings", map[string]int{"version": 2}, 200)
	}
	post("/pay", payment, 400)
	payment["authorize_payment"] = true
	charge := post("/pay", payment, 200)
	c.intent = charge["intent_id"].(string)
	if post("/pay", payment, 200)["intent_id"] != c.intent {
		t.Fatal("duplicate charge")
	}
	c.reference = strings.TrimPrefix(charge["checkout_url"].(string), "https://checkout.paystack.test/")
	if !c.paystack.pay(c.reference, "success") {
		t.Fatal("unknown checkout")
	}
	if r := c.paystack.webhook(t, c.gateway, c.providerAccount, "charge.success", c.reference); r.status >= 300 {
		t.Fatal(string(r.body))
	}
	eventually(t, 90*time.Second, "buyer and each seller agree on the allocation", func() bool {
		if c.request(c.buyer, "GET", root+"/payment", nil, 200)["state"] != "PAID" {
			return false
		}
		actual := c.request(c.buyer, "GET", root+"/orders", nil, 200)["orders"].([]any)
		for _, o := range actual {
			if o.(map[string]any)["state"] != "PAID" {
				return false
			}
		}
		return len(actual) == len(companies)
	})
	c.quote = accepted["acceptance_id"].(string)
	c.checkAllocation(c.quote)
}

func (c *solarPurchase) checkAllocation(quote string) {
	t := c.t
	t.Helper()
	status := c.checked(c.signedCall(platform.ArtisanService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/goods-commitments/"+quote, nil, ""), 200)
	c.allocation = status["allocation_id"].(string)
	a := c.checked(c.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/allocations/"+c.allocation, nil, ""), 200)
	if a["intent_id"] != c.intent || a["quote_id"] != quote {
		t.Fatal("wrong collection", a)
	}
	expected := map[string]float64{}
	beneficiaries := map[string]string{}
	for sku, order := range c.orders {
		units := 1.0
		if c.booking != "" {
			units = 2
		}
		expected[sku+":BENEFICIARY"] = 98000 * units
		expected[sku+":PLATFORM"] = 2000 * units
		expected["tax-"+sku+":TAX"] = 1000 * units
		beneficiaries[sku] = order
	}
	if c.booking != "" {
		labour := "labour-" + c.booking
		expected[labour+":BENEFICIARY"] = 48500
		expected[labour+":PLATFORM"] = 1500
		expected["tax-"+labour+":TAX"] = 1000
		beneficiaries[labour] = c.booking
	}
	var total float64
	for _, raw := range a["lines"].([]any) {
		line := raw.(map[string]any)
		ref, kind := line["component_ref"].(string), line["kind"].(string)
		key := ref + ":" + kind
		amount := line["amount_minor"].(float64)
		if amount <= 0 || expected[key] != amount || kind == "BENEFICIARY" && line["authority_id"] != beneficiaries[ref] {
			t.Fatal("incorrect or duplicate allocation", line)
		}
		if c.booking != "" && kind == "BENEFICIARY" {
			// Neither seller nor installer can release before the buyer's
			// acceptance. This also probes the real Payment policy boundary.
			body := map[string]any{"line_id": line["line_id"], "amount_minor": amount, "policy_version": "solar-v1", "evidence_ids": []string{}}
			r := c.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/allocation-releases", body, ids.New().String())
			var result struct{ Error struct{ Code string } }
			if r.status != 403 || json.Unmarshal(r.body, &result) != nil || result.Error.Code != "REQUIRED_RELEASE_EVIDENCE_MISSING" {
				t.Fatalf("missing proof on %s: %d %s", ref, r.status, r.body)
			}
		}
		total += amount
		delete(expected, key)
	}
	if len(expected) != 0 || total != c.amount {
		t.Fatal("incomplete allocation", expected, total)
	}
}
