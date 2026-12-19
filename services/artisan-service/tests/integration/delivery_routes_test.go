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

func TestVendorDeliveryRoute(t *testing.T) { exerciseCommerce(t, exerciseDeliveryRoute) }

func exerciseDeliveryRoute(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
	type body = map[string]any
	ctx := t.Context()
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post := func(path string, data body, code int) body {
		t.Helper()
		return expect(k.Actor(owner, "POST", path, ids.New().String(), data), code)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	session, foreign := ids.New(), ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now()),($3,$4,now(),now(),now()+interval '1 hour',now())", session, owner, foreign, other)
	start := time.Now().UTC().Add(time.Hour)
	window := ids.MustParse(post("/vendor/pickup-windows", body{"warehouse_id": warehouse, "public_point": "Loading dock", "starts_at": start, "ends_at": start.Add(time.Hour), "capacity": 4}, 201)["id"].(string))
	line.Quantity = "1"
	var destinations []ids.ID
	var shipments []ids.ID
	var buyers []ids.ID
	var jobs []string
	var orders []domainkit.CommerceHoldRequest
	for range 3 {
		buyer, checkout := ids.New(), ids.New()
		call := func(path string, data any, status int) body {
			t.Helper()
			return expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/commerce/"+path, ids.New().String(), data), status)
		}
		q := call("quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: checkout, Lines: []domainkit.CommerceLine{line}, Currency: "NGN", Delivery: "UNSELECTED"}, 200)
		buy := domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: checkout, Quote: ids.MustParse(q["id"].(string)), Digest: q["digest"].(string)}
		call("commitments/hold", buy, 200)
		addresses := domainkit.CheckoutAddresses{Payer: ids.New(), Recipient: ids.New(), Region: "NG-AB"}
		selection := domainkit.PickupRequest{CommerceHoldRequest: buy, Windows: []ids.ID{window}, Addresses: &addresses}
		call("commitments/pickup", selection, 409)
		addresses.Region = "NG-LA"
		chosen := call("commitments/pickup", selection, 200)
		if chosen["addresses"].(body)["recipient_address_ref"] != addresses.Recipient.String() {
			t.Fatal("missing destination")
		}
		destinations = append(destinations, addresses.Recipient)
		wrong := addresses
		wrong.Payer = ids.New()
		selection.Addresses = &wrong
		call("commitments/pickup", selection, 409)
		req := domainkit.SellerOrderRequest{CommerceHoldRequest: buy, Acceptance: ids.New(), Terms: strings.Repeat("c", 64), Expires: time.Now().Add(5 * time.Minute), Policy: ids.New(), Version: "fixture", Lines: []domainkit.CommerceAmount{{Variant: line.Variant, Goods: 100}}}
		call("commitments/orders", req, 409)
		req.Addresses = &addresses
		o := call("commitments/orders", req, 200)["orders"].([]any)[0].(body)
		summary := k.Actor(owner, "GET", "/vendor/orders/"+o["id"].(string), "", nil)
		if expect(summary, 200)["delivery_region"] != addresses.Region || strings.Contains(string(summary.Raw), addresses.Payer.String()) || strings.Contains(string(summary.Raw), addresses.Recipient.String()) {
			t.Fatal("seller destination disclosure", string(summary.Raw))
		}
		// Verified-payment state fixture. No collection or receipt is simulated
		// by any of the route, dispatch or proof commands under test.
		exec("UPDATE vendor_checkout_holds SET state='PAID' WHERE quote_id=$1", buy.Quote)
		exec("UPDATE vendor_seller_orders SET state='PAID' WHERE id=$1", o["id"])
		picked := post("/vendor/orders/"+o["id"].(string)+"/shipments", body{"version": 1, "line_id": o["lines"].([]any)[0].(body)["id"], "window_id": window, "quantity": "1"}, 200)
		id := ids.MustParse(picked["shipment_id"].(string))
		job := "/vendor/shipments/" + id.String()
		post(job+"/pack", body{"version": 2}, 200)
		post(job+"/record-proof", body{"version": 3, "code": strings.Repeat("a", 16)}, 409)
		call("commitments/delegate", domainkit.PickupAuthorization{CommerceHoldRequest: buy, PickupAuthority: domainkit.PickupAuthority{Shipment: id, Delegate: ids.New()}}, 404)
		jobs = append(jobs, job)
		buyers = append(buyers, buyer)
		orders = append(orders, buy)
		shipments = append(shipments, id)
	}
	exec("UPDATE vendor_pickup_windows SET starts_at=now()-interval '2 minutes' WHERE id=$1", window)
	for n, id := range shipments {
		in := domainkit.BuyerDelivery{CommerceHoldRequest: orders[n], DeliverySelection: domainkit.DeliverySelection{Mode: "VENDOR", Destination: ids.New(), Shipment: id, Region: "NG-LA"}}
		in.Site = &domainkit.SiteDelivery{DeliveryAppointment: domainkit.DeliveryAppointment{Start: time.Now().UTC().Add(-time.Minute), End: time.Now().UTC().Add(45 * time.Minute), Loading: "VENDOR", Unloading: "RECIPIENT", Payer: "CUSTOMER"}, Instructions: "Meet guard at service gate", Consent: true}
		deliver := func() domaintest.Response {
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyers[n]}, "POST", "/vendor-artisan/commerce/commitments/delivery", ids.New().String(), in)
		}
		expect(deliver(), 404)
		in.Destination = destinations[n]
		in.Region = "NG-AB"
		expect(deliver(), 404)
		in.Region = "NG-LA"
		expect(deliver(), 400)
		in.Site.Payer = "VENDOR"
		expect(deliver(), 201)
		quote := post(jobs[n]+"/quote", body{"weight_grams": 50000, "length_mm": 400, "width_mm": 300, "height_mm": 100, "vehicle": "VAN", "handling": "Carry under cover", "restricted": false, "fee_minor": 2500 + n}, 200)
		if quote["fee_payer"] != "VENDOR" {
			t.Fatal(quote)
		}
		post(jobs[n]+"/book", body{"version": 1, "fee_minor": 2500 + n}, 200)
	}
	const path = "/vendor/delivery-routes"
	seed := body{"shipment_ids": shipments}
	create := func(key string, list []ids.ID, want int) body {
		t.Helper()
		return expect(k.ActorSession(owner, session, "POST", path, key, body{"shipment_ids": list}), want)
	}
	expect(k.Actor(owner, "POST", path, ids.New().String(), seed), 403)
	expect(k.ActorSession(other, foreign, "POST", path, ids.New().String(), seed), 409)
	create(ids.New().String(), shipments[:1], 400)
	create(ids.New().String(), []ids.ID{shipments[0], shipments[0]}, 409)
	create(ids.New().String(), []ids.ID{shipments[0], ids.New()}, 409)
	key := ids.New().String()
	route := create(key, shipments, 201)["id"].(string)
	if create(key, shipments, 201)["id"] != route {
		t.Fatal("unstable route")
	}
	create(ids.New().String(), shipments, 409)
	read := path + "/" + route
	expect(k.ActorSession(other, foreign, "GET", read, "", nil), 404)
	expect(k.Actor(owner, "GET", read, "", nil), 403)
	post(jobs[1]+"/dispatch", body{"version": 2}, 409)
	for _, job := range jobs {
		post(job+"/dispatch", body{"version": 2}, 200)
	}
	post(jobs[1]+"/delivered", body{"version": 3, "proof_ref": ids.New()}, 409)
	post(jobs[0]+"/delivered", body{"version": 3, "proof_ref": ids.New()}, 200)
	post(jobs[2]+"/delivered", body{"version": 3, "proof_ref": ids.New()}, 409)
	post(jobs[1]+"/fail", body{"version": 3, "reason": "Gate locked"}, 200)
	post(jobs[2]+"/delivered", body{"version": 3, "proof_ref": ids.New()}, 200)
	res := k.ActorSession(owner, session, "GET", read, "", nil)
	list := expect(res, 200)["stops"].([]any)
	if len(list) != 3 || strings.Contains(string(res.Raw), "Meet guard") || strings.Contains(string(res.Raw), "destination_ref") || strings.Contains(string(res.Raw), "proof_ref") {
		t.Fatal("private route disclosure", string(res.Raw))
	}
	for n, state := range []string{"DELIVERED", "FAILED", "DELIVERED"} {
		stop := list[n].(body)
		if stop["state"] != state || stop["shipment_id"] != shipments[n].String() || stop["fee_minor"] != float64(2500+n) || strings.Contains(string(res.Raw), buyers[n].String()) {
			t.Fatal("incorrect route progress", stop)
		}
		var untouched bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT state='PACKED' AND NOT EXISTS(SELECT FROM vendor_stock_movements WHERE shipment_id=$1) AND NOT EXISTS(SELECT FROM vendor_delivery_instructions WHERE shipment_id=$1) FROM vendor_shipments WHERE id=$1`, shipments[n]).Scan(&untouched); err != nil || !untouched {
			t.Fatal("proof modified custody or retained private notes", err)
		}
	}
	exerciseReturnedDelivery(t, k, owner, other, session, foreign, warehouse, shipments[0], destinations[0], orders[0])
	exerciseWarrantyTransfer(t, k, owner, session, other, foreign, shipments[2], orders[2])
	if _, err := k.RT.Pool.Exec(ctx, "DELETE FROM vendor_delivery_stops WHERE route_id=$1", route); err == nil {
		t.Fatal("mutable stop order")
	}
}
