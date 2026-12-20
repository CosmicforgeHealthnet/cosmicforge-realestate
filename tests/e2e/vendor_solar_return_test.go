package e2e

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// Move only the disposable scheduling windows into the test interval.
// The owners still verify pickup, installation and the return independently.
func (c *solarPurchase) returnKit(v solarCompany, policy ids.ID) {
	t := c.t
	t.Helper()
	root := solarCheckout + "/" + c.id
	const vendor = providerPrefix + "/vendor/"
	db, e := pgx.Connect(t.Context(), c.dbs[platform.ArtisanService])
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close(t.Context())
	update := func(sql, id string) {
		t.Helper()
		tag, e := db.Exec(t.Context(), sql, id)
		if e != nil || tag.RowsAffected() != 1 {
			t.Fatalf("temporary fixture time adjustment: %s %v", tag, e)
		}
	}
	update("UPDATE vendor_pickup_windows SET starts_at=now()-interval '1 minute' WHERE id=$1", c.windows[v.sku])
	update("UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", c.booking)
	installer := providerPrefix + "/artisan/bookings/" + c.booking + "/visit/"
	customer := buyerPrefix + "/service-bookings/" + c.booking + "/visit/"
	c.request(v.owner, "POST", installer+"report-arrival", map[string]any{"version": 2, "observed_at": time.Now().UTC().Add(-time.Second)}, 200)
	visit := map[string]any{"version": 2, "code": "ab1234567890cd12"}
	c.request(c.buyer, "POST", customer+"authorize", visit, 200)
	visit["version"] = 3
	c.request(v.owner, "POST", installer+"check-in", visit, 409)
	var shipment string
	for _, code := range []string{"7654321076543210", "abcdefabcdef1234"} {
		order := c.request(c.buyer, "GET", root+"/orders", nil, 200)["orders"].([]any)[0].(map[string]any)
		line := order["lines"].([]any)[0].(map[string]any)
		version := int(order["version"].(float64))
		pick := map[string]any{"version": version, "line_id": line["id"], "window_id": c.windows[v.sku], "quantity": "1"}
		shipment = c.request(v.owner, "POST", vendor+"orders/"+c.orders[v.sku]+"/shipments", pick, 200)["shipment_id"].(string)
		url := vendor + "shipments/" + shipment
		c.request(v.owner, "POST", url+"/pack", map[string]int{"version": version + 1}, 200)
		c.request(v.owner, "POST", url+"/record-proof", map[string]any{"version": version + 2, "code": code}, 200)
		c.request(c.buyer, "POST", root+"/inspection", map[string]any{"shipment_id": shipment, "code": code, "outcome": "ACCEPTED"}, 200)
	}
	v.checkStock("4.000000", "0")
	// Stop the disposable collection interval after both actual handovers.
	update("UPDATE vendor_pickup_windows SET ends_at=now() WHERE id=$1", c.windows[v.sku])
	claim := map[string]any{"shipment_id": shipment, "quantity": "1", "batch": "SUN-1", "reason": "CHANGE_OF_MIND"}
	c.request(c.other, "POST", root+"/returns", claim, 404)
	rma := c.request(c.buyer, "POST", root+"/returns", claim, 200)["id"].(string)
	c.request(c.buyer, "POST", root+"/returns", claim, 409)
	item := vendor + "returns/" + rma
	c.request(v.owner, "POST", item+"/authorize", map[string]int{"version": 1}, 200)
	c.request(v.owner, "POST", item+"/receive", map[string]any{"version": 2, "quantity": "1", "batch": "SUN-1"}, 200)
	inspect := map[string]any{"version": 3, "findings": "Unopened panel", "disposition": "RESTOCK"}
	c.request(v.owner, "POST", item+"/inspect", inspect, 200)
	c.request(v.owner, "POST", item+"/inspect", inspect, 409)
	v.checkStock("5.000000", "0")
	c.request(v.owner, "POST", item+"/request-refund", map[string]any{"version": 4, "amount_minor": 101000}, 200)
	c.decideCase(c.openCase("FINANCIAL_REMEDY", "goods-return:"+rma), "APPROVED")
	strategy := "WALLET_CREDIT"
	if consolidatePropertyOperations() {
		strategy = "ORIGINAL_INSTRUMENT"
	}
	exerciseItemRefund(t, c.crossEnv, policy, rma, c.id, c.intent, c.reference, 101000, 6, strategy)
	t.Logf("J21 partial combined checkout refund confirmed using %s", strategy)
	update("UPDATE vendor_refund_requests SET reconcile_at=now() WHERE return_id=$1", rma)
	receipt := c.request(c.buyer, "GET", root+"/receipt", nil, 200)
	if receipt["amount_minor"] != 253000.0 || receipt["refunded_minor"] != 101000.0 || receipt["funding_confirmed"] != true || receipt["labour"].(map[string]any)["booking_id"] != c.booking {
		t.Fatal("incorrect partial refund", receipt)
	}
	c.checkAllocation(c.quote)
}

func (c *solarPurchase) finishInstallation(v solarCompany) {
	t := c.t
	t.Helper()
	worker := providerPrefix + "/artisan/bookings/" + c.booking + "/visit/"
	user := buyerPrefix + "/service-bookings"
	visit := user + "/" + c.booking + "/visit/"
	read := func() map[string]any {
		t.Helper()
		for _, row := range c.request(c.buyer, "GET", user, nil, 200)["items"].([]any) {
			b := row.(map[string]any)
			if b["id"] == c.booking {
				return b
			}
		}
		t.Fatal("missing installer booking")
		return nil
	}
	c.request(v.owner, "POST", worker+"check-in", map[string]any{"version": 3, "code": "ab1234567890cd12"}, 200)
	before := v.workspaceUpload("roof.png", "SERVICE_BEFORE", "", "", c.booking)
	c.request(v.owner, "POST", worker+"start", map[string]any{"version": 4, "media_ids": []string{before}, "detail": "Checked roof before mounting the retained kit"}, 200)
	after := v.workspaceUpload("panel.png", "SERVICE_AFTER", "", "", c.booking)
	c.request(v.owner, "POST", worker+"submit", map[string]any{"version": 5, "media_ids": []string{after}, "detail": "Commissioned the retained kit"}, 200)
	report := read()["visit"].(map[string]any)["report_digest"].(string)
	c.request(c.buyer, "POST", visit+"accept", map[string]any{"version": 6, "digest": report, "detail": "Inspected the installed panels"}, 200)
	warranty := read()["warranty"].(map[string]any)["id"].(string)
	claim := map[string]any{"warranty_id": warranty, "action": "submit", "detail": "Loose mounting rail"}
	claimPath := user + "/" + c.booking + "/claims"
	c.request(c.other, "POST", claimPath, claim, 404)
	id := c.request(c.buyer, "POST", claimPath, claim, 200)["id"].(string)
	// A dual-grant owner cannot resolve a workmanship claim as merchandise.
	c.request(v.owner, "POST", providerPrefix+"/vendor/claims/"+id+"/inspect", map[string]any{"version": 1, "detail": "Wrong role"}, 404)
	providerClaim := providerPrefix + "/artisan/claims/" + id
	c.request(v.owner, "POST", providerClaim+"/diagnose", map[string]any{"version": 1, "detail": "Loose bracket"}, 200)
	c.request(v.owner, "POST", providerClaim+"/resolve", map[string]any{"version": 2, "detail": "Realigned and secured bracket", "remedy": "REWORK"}, 200)
	c.request(c.buyer, "POST", claimPath, map[string]any{"warranty_id": warranty, "action": "accept", "claim_id": id, "version": 3, "detail": "Installer rework agreed"}, 200)
	v.checkStock("5.000000", "0")
}
