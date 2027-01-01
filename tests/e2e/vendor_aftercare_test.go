package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// aftercare is one shop, a customer of it, somebody the customer trusts, and
// the shop that takes over when the first one closes.
type aftercare struct {
	*providerJourney
	shop, next              solarCompany
	buyer, friend, stranger string
	friendID, buyerID       ids.ID
}

// TestVendorAftercareRealProcess is what happens around goods that were
// bought: somebody else collects them, the warranty is extended, given away,
// used and taken over by another shop, one paid line is called off, and the
// next deliveries are planned.
func TestVendorAftercareRealProcess(t *testing.T) {
	j := startProviderTest(t, []string{"VENDOR", "ARTISAN"}, "MIXED_GOODS_SERVICES", "VENDOR_GOODS")
	a := aftercare{providerJourney: j}
	a.buyer, a.buyerID = j.domainUser(platform.DomainMarketplace, "aftercare-buyer@example.test")
	a.friend, a.friendID = j.domainUser(platform.DomainMarketplace, "aftercare-friend@example.test")
	a.stranger, _ = j.domainUser(platform.DomainMarketplace, "aftercare-stranger@example.test")
	goods := j.solarRules("VENDOR")
	a.shop = j.solarCompany("DAWN", goods, j.solarRules("ARTISAN"))
	a.next = j.newProvider("successor-shop@example.test", []string{"VENDOR"}).solarCompany("WEST", goods, "")
	providerTestPolicy(t, j.crossEnv, "VENDOR_GOODS", "READY_STOCK", "GOODS", "GOODS")
	j.authorizePackage()
	a.shopWindow(goods)

	mine := a.purchase()
	a.preference(mine)
	a.callsAgreed(mine)
	given := a.collectedByFriend(mine)
	kept := a.purchase()
	keptWarranty := a.collected(kept, "ababababcdcdcdcd")
	a.extended(mine, given)
	invitation := a.givenAway(mine, given)
	a.visited(given, invitation)
	a.calledOff()
	a.planned()
	a.installationStopped()
	a.takenOver(kept, keptWarranty, given, invitation)
}

func (a aftercare) set(sql string, args ...any) {
	a.t.Helper()
	db, err := pgx.Connect(a.t.Context(), a.dbs[platform.ArtisanService])
	if err != nil {
		a.t.Fatal(err)
	}
	defer db.Close(a.t.Context())
	// Only clocks of the disposable fixture move.
	if tag, err := db.Exec(a.t.Context(), sql, args...); err != nil || tag.RowsAffected() == 0 {
		a.t.Fatal("fixture time", tag, err)
	}
}

// shopWindow shows an accessory next to a product, and a storefront with a
// picture that staff approved.
func (a aftercare) shopWindow(policy string) {
	t, v := a.t, a.shop
	t.Helper()
	const vendor, public = providerPrefix + "/vendor/", buyerPrefix + "/catalogue/"
	image := a.workspaceDocument("rail.png", "IMAGE", "", "")
	proof := a.workspaceDocument("rail-safety.pdf", "CERTIFICATION", "", "")
	rail := a.request(a.owner, "POST", vendor+"products", map[string]any{
		"workspace_id": a.workspace, "category_type_id": kitType, "schema_version": 1, "title": "DAWN mounting rail", "description": "Rail for the solar kit", "currency": "NGN", "listing_modes": []string{"READY_STOCK"}, "media_ids": []string{image},
		"attributes": map[string]any{"brand": "DAWN", "unit_of_sale": "PIECE", "condition": "NEW", "certification_refs": []string{proof}},
		"variants":   []map[string]any{{"sku": "DAWN-RAIL", "label": "Rail", "price_minor": 5000}},
		"region":     "NG-LA", "delivery_terms": "Pickup only", "return_terms": "Return within 14 days", "return_window_days": 14, "warranty_terms": "Defects for 30 days", "warranty_days": 30, "warranty_issuer": "DAWN",
	}, 201)["id"].(string)
	path, first := vendor+"products/"+rail, map[string]int{"version": 1}
	a.request(a.owner, "POST", path+"/submit", first, 200)
	a.decideCase(a.openCase("MODERATION", "vendor-product:"+rail+":1:"+policy), "KEEP")
	a.request(a.owner, "POST", path+"/publish", first, 200)
	links := map[string]any{"product_version": 1, "revision": 0, "links": []any{map[string]any{"id": rail, "kind": "ACCESSORY", "version": 1}}}
	if r := a.asUser(a.owner, "PUT", vendor+"products/"+v.product+"/links", links, ids.New().String()); r.status != 200 {
		t.Fatalf("links %d %s", r.status, r.body)
	}
	related := a.request("", "GET", public+"products/"+v.product+"/related", nil, 200)
	if items := related["items"].([]any); related["product_id"] != v.product || len(items) != 1 || items[0].(map[string]any)["id"] != rail || items[0].(map[string]any)["kind"] != "ACCESSORY" {
		t.Fatal("related goods", related)
	}
	a.request("", "GET", public+"products/"+ids.New().String()+"/related", nil, 404)

	logo := ids.MustParse(a.workspaceDocument("logo.png", "PROFILE_IMAGE", "", ""))
	details := map[string]any{"name": "Dawn Solar", "description": "Independent local team", "terms": "Subject to written agreement", "hours": "Weekdays", "languages": []string{"English"}, "region": "NG-LA", "accessibility": "Level entrance", "team_size": 5, "logo_media_id": logo}
	front := a.request(a.owner, "POST", providerPrefix+"/storefronts", map[string]any{"workspace_id": a.workspace, "listing_id": v.product, "role": "VENDOR", "version": 0, "details": details}, 200)["id"].(string)
	picture := public + "storefronts/" + front + "/image?version=1&position=0"
	a.request("", "GET", picture, nil, 404)
	a.request(a.owner, "POST", providerPrefix+"/storefronts/"+front+"/submit", first, 200)
	a.decideCase(a.openCase("MODERATION", "storefront:"+front+":1"), "KEEP")
	a.request(a.owner, "POST", providerPrefix+"/storefronts/"+front+"/publish", first, 200)
	opensLink(t, a.request("", "GET", picture, nil, 200))
	a.request("", "GET", public+"storefronts/"+front+"/image?version=1&position=1", nil, 404)
}

// purchase is one paid kit, from the cart to the confirmed collection.
func (a aftercare) purchase() *solarPurchase {
	a.t.Helper()
	line := a.request(a.buyer, "POST", buyerPrefix+"/commerce-carts", map[string]any{"product_id": a.shop.product, "product_version": 1, "variant_id": a.shop.sku, "quantity": "1"}, 201)["id"]
	id := a.request(a.buyer, "POST", solarCheckout, map[string]any{"cart_line_ids": []any{line}}, 201)["id"].(string)
	q := a.request(a.buyer, "POST", solarCheckout+"/"+id+"/quote", map[string]int{"version": 1}, 200)["quote"].(map[string]any)
	c := &solarPurchase{providerJourney: a.providerJourney, buyer: a.buyer, other: a.stranger, id: id, digest: q["digest"].(string), version: 2, amount: 101000}
	c.holdKits(true)
	c.buy(a.shop)
	a.request(a.buyer, "DELETE", buyerPrefix+"/commerce-carts/"+line.(string), map[string]any{}, 200)
	return c
}

// order is the only order of a purchase and its only line, as the buyer sees them.
func (a aftercare) order(c *solarPurchase) (map[string]any, map[string]any) {
	a.t.Helper()
	o := a.request(a.buyer, "GET", solarCheckout+"/"+c.id+"/orders", nil, 200)["orders"].([]any)[0].(map[string]any)
	return o, o["lines"].([]any)[0].(map[string]any)
}

func (a aftercare) warranty(c *solarPurchase) map[string]any {
	a.t.Helper()
	o, _ := a.order(c)
	return o["shipments"].([]any)[0].(map[string]any)["warranty"].(map[string]any)
}

// packed is a parcel at the counter, waiting for somebody who knows the code.
func (a aftercare) packed(c *solarPurchase, code string) string {
	a.t.Helper()
	a.set("UPDATE vendor_pickup_windows SET starts_at=now()-interval '1 minute' WHERE id=$1", c.windows[a.shop.sku])
	o, line := a.order(c)
	version := int(o["version"].(float64))
	parcel := a.request(a.owner, "POST", providerPrefix+"/vendor/orders/"+c.orders[a.shop.sku]+"/shipments", map[string]any{"version": version, "line_id": line["id"], "window_id": c.windows[a.shop.sku], "quantity": "1"}, 200)["shipment_id"].(string)
	url := providerPrefix + "/vendor/shipments/" + parcel
	a.request(a.owner, "POST", url+"/pack", map[string]int{"version": version + 1}, 200)
	a.request(a.owner, "POST", url+"/record-proof", map[string]any{"version": version + 2, "code": code}, 200)
	return parcel
}

func (a aftercare) collected(c *solarPurchase, code string) string {
	a.t.Helper()
	parcel := a.packed(c, code)
	a.request(a.buyer, "POST", solarCheckout+"/"+c.id+"/inspection", map[string]any{"shipment_id": parcel, "code": code, "outcome": "ACCEPTED"}, 200)
	return a.warranty(c)["id"].(string)
}

// preference is whether the shop may write about this order afterwards.
func (a aftercare) preference(c *solarPurchase) {
	t := a.t
	t.Helper()
	order := c.orders[a.shop.sku]
	path := solarCheckout + "/" + c.id + "/aftercare-preference"
	read := path + "?order_id=" + order
	a.request(a.stranger, "GET", read, nil, 404)
	if v := a.request(a.buyer, "GET", read, nil, 200); v["version"] != 0.0 {
		t.Fatal("a preference nobody gave", v)
	}
	yes := map[string]any{"order_id": order, "version": 0, "decision": "GRANT", "channel": "IN_APP", "expires_at": time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)}
	a.request(a.stranger, "POST", path, yes, 404)
	given := a.request(a.buyer, "POST", path, yes, 200)
	a.request(a.buyer, "POST", path, yes, 409)
	if v := a.request(a.buyer, "POST", path, map[string]any{"order_id": order, "version": given["version"], "decision": "REVOKE"}, 200); v["state"] != "REVOKED" {
		t.Fatal("the withdrawn preference", v)
	}
}

// collectedByFriend names a friend who collects, takes that back, and names
// them again. Only the current permit opens the parcel, and only once.
func (a aftercare) collectedByFriend(c *solarPurchase) string {
	t := a.t
	t.Helper()
	const code = "1212121234343434"
	root := solarCheckout + "/" + c.id
	parcel := a.packed(c, code)
	name := map[string]any{"shipment_id": parcel, "delegate_ref": a.friendID}
	a.request(a.stranger, "POST", root+"/delegate", name, 404)
	a.request(a.buyer, "POST", root+"/delegate", map[string]any{"shipment_id": parcel, "delegate_ref": ids.New()}, 409)
	old := a.request(a.buyer, "POST", root+"/delegate", name, 200)["id"].(string)
	back := map[string]any{"shipment_id": parcel, "revoke_id": old}
	a.request(a.stranger, "POST", root+"/revoke-delegate", back, 404)
	if v := a.request(a.buyer, "POST", root+"/revoke-delegate", back, 200); v["state"] != "REVOKED" {
		t.Fatal("revoked permit", v)
	}
	look := map[string]any{"shipment_id": parcel, "code": code, "outcome": "ACCEPTED"}
	a.request(a.friend, "POST", buyerPrefix+"/pickup-permits/"+old+"/inspection", look, 404)
	permit := buyerPrefix + "/pickup-permits/" + a.request(a.buyer, "POST", root+"/delegate", name, 200)["id"].(string) + "/inspection"
	a.request(a.stranger, "POST", permit, look, 404)
	if v := a.request(a.friend, "POST", permit, look, 200); v["state"] != "ACCEPTED" || v["shipment_id"] != parcel {
		t.Fatal("collection by the friend", v)
	}
	a.request(a.friend, "POST", permit, look, 404)
	return a.warranty(c)["id"].(string)
}

// extended refuses one offer of the shop and accepts the next one.
func (a aftercare) extended(c *solarPurchase, warranty string) {
	t := a.t
	t.Helper()
	path := solarCheckout + "/" + c.id + "/warranty-extensions"
	a.stepUp()
	offer := func() map[string]any {
		t.Helper()
		v := a.request(a.owner, "POST", providerPrefix+"/vendor/warranties/"+warranty+"/extensions", map[string]any{"version": 1, "days": 45, "scope": "PRODUCT"}, 201)
		return map[string]any{"warranty_id": warranty, "extension_id": v["id"], "terms_digest": v["terms_digest"], "decision": "ACCEPT"}
	}
	first := offer()
	end := a.warranty(c)["ends_at"]
	a.request(a.stranger, "POST", path, first, 404)
	first["decision"] = "DECLINE"
	a.request(a.buyer, "POST", path, first, 200)
	if a.warranty(c)["ends_at"] != end {
		t.Fatal("a declined offer changed the warranty")
	}
	second := offer()
	a.request(a.buyer, "POST", path, second, 200)
	a.request(a.buyer, "POST", path, second, 404)
	if v := a.warranty(c); v["ends_at"] == end || v["original_ends_at"] != end || v["version"] != 2.0 {
		t.Fatal("extended warranty", v)
	}
}

// givenAway moves the warranty to the friend, who sees no order of the buyer.
func (a aftercare) givenAway(c *solarPurchase, warranty string) string {
	t := a.t
	t.Helper()
	path, record := solarCheckout+"/"+c.id+"/warranty-invitations", buyerPrefix+"/product-warranties/"+warranty
	invite := map[string]any{"warranty_id": warranty, "recipient_account_id": a.friendID, "version": 2}
	a.request(a.stranger, "POST", path, invite, 404)
	a.request(a.friend, "GET", record, nil, 404)
	offer := a.request(a.buyer, "POST", path, invite, 201)
	a.request(a.buyer, "POST", path, invite, 409)
	if v := a.request(a.friend, "GET", record, nil, 200); v["access"] != "INVITED" {
		t.Fatal("invited reader", v)
	}
	answer := func(offer map[string]any, decision string) map[string]any {
		return map[string]any{"invitation_id": offer["invitation_id"], "terms_digest": offer["terms_digest"], "decision": decision}
	}
	a.request(a.buyer, "POST", record+"/transfer", answer(offer, "ACCEPT"), 404)
	a.request(a.buyer, "POST", record+"/transfer", answer(offer, "REVOKE"), 200)
	a.request(a.friend, "GET", record, nil, 404)
	offer = a.request(a.buyer, "POST", path, invite, 201)
	a.request(a.stranger, "POST", record+"/transfer", answer(offer, "ACCEPT"), 404)
	a.request(a.friend, "POST", record+"/transfer", answer(offer, "ACCEPT"), 200)
	a.request(a.friend, "POST", record+"/transfer", answer(offer, "ACCEPT"), 404)
	a.request(a.buyer, "GET", record, nil, 404)
	if v := a.request(a.friend, "GET", record, nil, 200); v["access"] != "BENEFICIARY" || v["order_id"] != nil {
		t.Fatal("the new holder", v)
	}
	return offer["invitation_id"].(string)
}

// visited is a fault that the new holder reports and the shop repairs at home.
func (a aftercare) visited(warranty, invitation string) {
	t := a.t
	t.Helper()
	record := buyerPrefix + "/product-warranties/" + warranty
	claim := map[string]any{"warranty_id": warranty, "invitation_id": invitation, "action": "submit", "detail": "The inverter hums at night", "batch": "SUN-1"}
	a.request(a.buyer, "POST", record+"/claims", claim, 404)
	id := a.request(a.friend, "POST", record+"/claims", claim, 200)["id"].(string)
	work := providerPrefix + "/vendor/claims/" + id
	a.request(a.owner, "POST", work+"/inspect", map[string]any{"version": 1, "detail": "Loose fan confirmed"}, 200)
	a.request(a.owner, "POST", work+"/resolve", map[string]any{"version": 2, "remedy": "REVISIT", "detail": "Replace the fan on site"}, 200)
	offer := map[string]any{"action": "OFFER", "claim_version": 3, "starts_at": time.Now().UTC().Add(-time.Minute), "ends_at": time.Now().UTC().Add(time.Hour)}
	visit := a.request(a.owner, "POST", work+"/visits", offer, 200)["id"]
	yes := map[string]any{"visit_id": visit, "claim_id": id, "claim_version": 3, "decision": "ACCEPT"}
	a.request(a.buyer, "POST", record+"/visits", yes, 404)
	a.request(a.friend, "POST", record+"/visits", yes, 200)
	a.request(a.friend, "POST", record+"/visits", yes, 409)
	done := map[string]any{"warranty_id": warranty, "invitation_id": invitation, "action": "accept", "claim_id": id, "version": 3, "detail": "It is quiet now"}
	a.request(a.friend, "POST", record+"/claims", done, 409)
	a.request(a.owner, "POST", work+"/visits", map[string]any{"action": "COMPLETE", "claim_version": 3, "visit_id": visit, "proof_ref": ids.New()}, 200)
	if v := a.request(a.friend, "POST", record+"/claims", done, 200); v["state"] != "ACCEPTED" {
		t.Fatal("accepted repair", v)
	}
}

// calledOff is a paid line that nobody packed yet. Asking does not move money:
// the shop decides, and here it declines.
func (a aftercare) calledOff() {
	t := a.t
	t.Helper()
	c := a.purchase()
	o, line := a.order(c)
	path := solarCheckout + "/" + c.id + "/line-cancellations"
	in := map[string]any{"order_id": o["id"], "line_id": line["id"], "order_version": o["version"], "reason": "NO_LONGER_NEEDED", "amount_minor": 1}
	a.request(a.buyer, "POST", path, in, 409)
	in["amount_minor"] = 101000
	a.request(a.stranger, "POST", path, in, 404)
	asked := a.request(a.buyer, "POST", path, in, 200)
	if asked["state"] != "REQUESTED" || asked["refunded_minor"] != 0.0 {
		t.Fatal("requested cancellation", asked)
	}
	a.request(a.buyer, "POST", path, in, 409)
	now, _ := a.order(c)
	a.request(a.owner, "POST", providerPrefix+"/vendor/orders/"+c.orders[a.shop.sku]+"/line-cancellations", map[string]any{"cancellation_id": asked["id"], "order_version": now["version"], "amount_minor": 101000, "decision": "DECLINE", "reason": "FULFILMENT_REQUIRED"}, 200)
	a.collected(c, "5656565678787878")
}

// planned is a repeated order. Every delivery becomes a checkout of its own
// that the customer releases; nothing is charged by the plan.
func (a aftercare) planned() {
	t := a.t
	t.Helper()
	const path = buyerPrefix + "/goods-schedules"
	line := domainkit.CommerceLine{Product: ids.MustParse(a.shop.product), Revision: 1, Variant: ids.MustParse(a.shop.sku), Quantity: "1", Unit: "PIECE"}
	plan := map[string]any{"model": "RECURRING", "line": line, "starts_at": time.Now().UTC().Add(-time.Minute), "interval_days": 7, "occurrences": 3}
	id := a.request(a.buyer, "POST", path, plan, 201)["id"].(string)
	one := path + "/" + id
	a.request(a.stranger, "GET", one, nil, 404)
	offer := a.request(a.owner, "POST", providerPrefix+"/vendor/goods-schedules/"+id+"/offer", map[string]any{"line": line, "goods_ceiling_minor": 120000, "expires_at": time.Now().UTC().Add(time.Hour)}, 201)
	if v := a.request(a.buyer, "GET", one, nil, 200); v["state"] != "OFFERED" || v["terms_digest"] != offer["terms_digest"] {
		t.Fatal("offered plan", v)
	}
	yes := map[string]any{"action": "ACCEPT", "terms_digest": offer["terms_digest"]}
	a.request(a.stranger, "POST", one+"/actions", yes, 404)
	a.request(a.buyer, "POST", one+"/actions", yes, 200)
	a.request(a.buyer, "POST", one+"/actions", map[string]any{"action": "RELEASE", "terms_digest": offer["terms_digest"], "occurrence": 2}, 409)
	first := a.request(a.buyer, "POST", one+"/actions", map[string]any{"action": "RELEASE", "terms_digest": offer["terms_digest"], "occurrence": 1}, 200)
	checkout, _ := first["checkout_id"].(string)
	a.request(a.buyer, "GET", solarCheckout+"/"+checkout, nil, 200)
	a.request(a.buyer, "POST", one+"/actions", map[string]any{"action": "CANCEL", "terms_digest": offer["terms_digest"]}, 200)
	if v := a.request(a.buyer, "GET", one, nil, 200); v["state"] != "CANCELLED" {
		t.Fatal("cancelled plan", v)
	}
	if n := len(a.request(a.buyer, "GET", path, nil, 200)["items"].([]any)); n != 1 {
		t.Fatalf("%d plans", n)
	}
}

// installationStopped is a paid package whose installer lost the approval
// before the visit. The customer asks for the labour part back; the payment
// service decides, so nothing is refunded here yet.
func (a aftercare) installationStopped() {
	t, v := a.t, a.shop
	t.Helper()
	root := providerPrefix + "/combined/packages"
	id := a.request(a.owner, "POST", root, map[string]any{"workspace_id": a.workspace, "goods": map[string]any{"product_id": v.product, "product_version": 1, "variant_id": v.sku, "quantity": "2", "unit": "PIECE"}, "service_id": v.service, "service_version": 1, "name": "Pair with installation", "cancellation_terms": "Cancel together before payment."}, 201)["id"].(string)
	a.request(a.owner, "POST", root+"/"+id+"/publish", map[string]int{"version": 1}, 200)
	a.lists(buyerPrefix+"/combined/packages", id, a.buyer)
	// After earlier sales the next free hour of collection is some hours away;
	// the visit follows it.
	slot := a.request(a.owner, "POST", providerPrefix+"/artisan/services/"+v.service+"/slots", map[string]any{"version": 1, "starts_at": time.Now().UTC().Add(16 * time.Hour), "time_zone": "Africa/Lagos", "region": "NG-LA"}, 201)["id"]
	made := a.request(a.buyer, "POST", buyerPrefix+"/combined/quotes", map[string]any{"package_id": id, "package_version": 1, "slot_id": slot, "property_type": "RESIDENTIAL"}, 201)
	q := made["quote"].(map[string]any)
	c := &solarPurchase{providerJourney: a.providerJourney, buyer: a.buyer, other: a.stranger, id: made["id"].(string), digest: q["digest"].(string), booking: q["visit"].(map[string]any)["booking_id"].(string), version: 2, amount: 253000}
	a.request(a.buyer, "POST", buyerPrefix+"/combined/holds?checkout_id="+c.id, map[string]any{"version": 1, "quote_digest": c.digest}, 200)
	c.buy(v)
	path := buyerPrefix + "/combined/transactions/" + c.id + "/installation-review"
	ask := map[string]any{"booking_id": c.booking, "amount_minor": 51000, "request_refund": true}
	a.request(a.buyer, "POST", path, ask, 409) // the installer is approved
	a.set("UPDATE provider_eligibility_reviews r SET expires_at=now() FROM provider_category_verification_cases c WHERE c.id=r.category_case_id AND c.workspace_id=$1 AND c.provider_role='ARTISAN'", a.workspace)
	a.request(a.stranger, "POST", path, ask, 404)
	a.request(a.buyer, "POST", path, map[string]any{"booking_id": c.booking, "amount_minor": 50000, "request_refund": true}, 409)
	if v := a.request(a.buyer, "POST", path, ask, 202); v["state"] != "PENDING_PAYMENT" || v["amount_minor"] != 51000.0 {
		t.Fatal("installation review", v)
	}
	a.request(a.buyer, "POST", path, map[string]any{"booking_id": c.booking, "amount_minor": 51000, "request_refund": false}, 409)
}

// takenOver closes the shop. Its warranties move to another shop, each only
// with the consent of whoever holds it now.
func (a aftercare) takenOver(c *solarPurchase, kept, given, invitation string) {
	t := a.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + a.workspace
	a.stepUp()
	a.next.stepUp()
	version := a.request(a.owner, "GET", workspace, nil, 200)["version"]
	request := a.request(a.owner, "POST", workspace+"/closure-requests", map[string]any{"version": version, "detail": "Closing this shop"}, 202)["id"].(string)
	a.decideCase(a.openCase("PRIVACY_REQUEST", "provider-privacy:"+request), "APPROVED")
	closing := providerPrefix + "/privacy/requests/" + request
	eventually(t, 2*time.Minute, "the open commitments of the shop", func() bool { return a.request(a.owner, "GET", closing, nil, 200)["state"] == "BLOCKED" })
	hand := func(warranty string) {
		t.Helper()
		id := a.request(a.owner, "POST", closing+"/handovers", map[string]any{"resource_id": warranty, "kind": "WARRANTY", "successor_workspace_id": a.next.workspace}, 201)["id"].(string)
		for _, x := range a.request(a.next.owner, "GET", providerPrefix+"/privacy/handovers", nil, 200)["items"].([]any) {
			if h := x.(map[string]any); h["id"] == id {
				a.request(a.next.owner, "POST", providerPrefix+"/privacy/handovers/"+id+"/decide", map[string]any{"accept": true, "terms_digest": h["warranty"].(map[string]any)["terms_digest"]}, 200)
				return
			}
		}
		t.Fatal("the successor sees no handover")
	}
	consent := func(warranty string, v map[string]any) map[string]any {
		t.Helper()
		p, ok := v["handover"].(map[string]any)
		if !ok {
			t.Fatal("no proposal for the holder", v)
		}
		return map[string]any{"handover_id": p["handover_id"], "warranty_id": warranty, "terms_digest": p["terms_digest"], "accept": true}
	}
	hand(kept)
	before := a.warranty(c)
	yes := consent(kept, before)
	path := solarCheckout + "/" + c.id + "/warranty-handover"
	a.request(a.stranger, "POST", path, yes, 404)
	a.request(a.buyer, "POST", path, yes, 200)
	a.request(a.buyer, "POST", path, yes, 404)
	if after := a.warranty(c); after["ends_at"] != before["ends_at"] || after["servicing_name"] == before["servicing_name"] {
		t.Fatal("warranty after the handover", after)
	}
	hand(given)
	record := buyerPrefix + "/product-warranties/" + given
	yes = consent(given, a.request(a.friend, "GET", record, nil, 200))
	yes["invitation_id"] = invitation
	a.request(a.buyer, "POST", record+"/handover", yes, 404)
	a.request(a.friend, "POST", record+"/handover", yes, 200)
	a.request(a.friend, "POST", record+"/handover", yes, 404)
}

// callsAgreed is how a buyer and a seller permit calls about one order. CF Meet
// is a labelled double that holds to its published contract; everything else is real.
// Both must agree, either can take it back, also while CF Meet is away.
func (a aftercare) callsAgreed(c *solarPurchase) {
	t := a.t
	t.Helper()
	conversation, acting := ids.New().String(), ids.New()
	var away atomic.Bool
	meet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-meet" || r.Header.Get("CF-Acting-Principal") != acting.String() {
			t.Errorf("unsigned CF Meet request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/conversations", "GET /v1/conversations/" + conversation:
			_ = json.NewEncoder(w).Encode(map[string]any{"conversationId": conversation, "lifecycleState": "ACTIVE"})
		case "POST /v1/conversations/" + conversation + "/members":
			var member struct {
				Principal string `json:"principalId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&member)
			_ = json.NewEncoder(w).Encode(map[string]any{"principalId": member.Principal, "state": "ACTIVE"})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(meet.Close)
	db, err := pgx.Connect(t.Context(), a.dbs[platform.ArtisanService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(t.Context())
	var seller ids.ID
	if err = db.QueryRow(t.Context(), "SELECT created_by FROM provider_workspaces WHERE id=$1", a.workspace).Scan(&seller); err != nil {
		t.Fatal(err)
	}
	principals, _ := json.Marshal(map[string]ids.ID{"marketplace:" + a.buyerID.String(): ids.New(), "artisan:" + seller.String(): ids.New()})
	for _, env := range []map[string]string{a.env[platform.ArtisanService], a.apiEnv[platform.ArtisanService]} {
		env["PROVIDER_CFMEET_API_BASE_URL"] = meet.URL
		env["PROVIDER_CFMEET_API_CREDENTIAL"] = "test-meet"
		env["PROVIDER_CFMEET_ACTING_PRINCIPAL_ID"] = acting.String()
		env["PROVIDER_CFMEET_PRINCIPALS"] = string(principals)
	}
	a.restartWorker(platform.ArtisanService)
	a.startAPI(platform.ArtisanService)

	const buyer, vendor = buyerPrefix + "/communications/contexts", providerPrefix + "/communications/contexts"
	about := map[string]any{"resource_type": "ORDER", "resource_id": c.orders[a.shop.sku]}
	a.request(a.stranger, "POST", buyer, about, 404)
	mine := a.request(a.buyer, "POST", buyer, about, 202)
	theirs := a.request(a.owner, "POST", vendor, about, 202)
	path := "/" + mine["id"].(string)
	agree := func(version int, yes bool) map[string]any {
		return map[string]any{"grant_id": mine["grant_id"], "peer_grant_id": theirs["grant_id"], "consent_version": version, "voice": yes, "video": false, "direct_exchange": false}
	}
	voice := func(want bool) {
		t.Helper()
		v := a.request(a.buyer, "GET", buyer+path, nil, 200)
		if v["voice_permitted"] != want || v["video_permitted"] != false || v["contact_mode"] != "MASKED" {
			t.Fatal("calls that were not agreed by both", v)
		}
	}
	eventually(t, 90*time.Second, "both sides admitted to the conversation", func() bool {
		v := a.request(a.buyer, "GET", buyer+path, nil, 200)
		return v["state"] == "ACTIVE" && v["peer_grant_id"] == theirs["grant_id"]
	})
	a.request(a.stranger, "POST", buyer+path+"/consent", agree(0, true), 404)
	if v := a.request(a.buyer, "POST", buyer+path+"/consent", agree(0, true), 202); v["consent_version"] != 1.0 {
		t.Fatal("consent", v)
	}
	a.request(a.buyer, "POST", buyer+path+"/consent", agree(0, true), 409)
	voice(false) // one yes is not enough
	a.request(a.owner, "POST", vendor+path+"/consent", map[string]any{"grant_id": theirs["grant_id"], "peer_grant_id": mine["grant_id"], "consent_version": 0, "voice": true, "video": true, "direct_exchange": false}, 202)
	voice(true)
	away.Store(true)
	a.request(a.buyer, "POST", buyer+path+"/consent", agree(1, true), 503)
	a.request(a.buyer, "POST", buyer+path+"/consent", agree(1, false), 202)
	away.Store(false)
	voice(false)
}
