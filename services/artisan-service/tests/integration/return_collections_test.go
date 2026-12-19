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

func exerciseReturnedDelivery(t *testing.T, k *domaintest.Kit, owner, other, session, foreign, warehouse, shipment, destination ids.ID, buy domainkit.CommerceHoldRequest) {
	ctx := t.Context()
	type body = map[string]any
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post := func(path string, data body, code int) body {
		t.Helper()
		return expect(k.ActorSession(owner, session, "POST", path, ids.New().String(), data), code)
	}
	call := func(path string, data any, status int) body {
		t.Helper()
		return expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buy.Buyer}, "POST", "/vendor-artisan/commerce/"+path, ids.New().String(), data), status)
	}
	code := strings.Repeat("a", 16)
	post("/vendor/shipments/"+shipment.String()+"/record-proof", body{"version": 3, "code": code}, 200)
	call("commitments/inspection", domainkit.BuyerInspection{CommerceHoldRequest: buy, PickupInspection: domainkit.PickupInspection{Shipment: shipment, Code: code, Outcome: "ACCEPTED"}}, 200)
	var batch string
	var lot, workspace, category ids.ID
	var amount int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT l.id,l.workspace_id,p.category_type_id,l.batch,(SELECT sum(qty) FROM vendor_stock_movements WHERE lot_id=l.id AND action='RECEIVE')::int
 FROM vendor_stock_movements m JOIN vendor_stock_lots l ON l.id=m.lot_id JOIN vendor_product_skus s ON s.variant_id=l.sku_id
 JOIN vendor_products p ON p.id=s.product_id WHERE shipment_id=$1 AND m.action='HANDOVER'`, shipment).Scan(&lot, &workspace, &category, &batch, &amount); err != nil {
		t.Fatal(err)
	}
	// Original supplier fixture. The GRN predates stock intake and the matched
	// invoice covers the exact original received quantity in this warehouse.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	rfq, line, bid, po, grn := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO vendor_rfqs(id,workspace_id,warehouse_id,created_by,access,deadline,currency,budget,committed,state)
 VALUES($1,$2,$3,$4,'DIRECT',now()+interval '1 day','NGN',1000,100,'AWARDED')`, rfq, workspace, warehouse, owner)
	exec(`INSERT INTO vendor_rfq_lines(id,rfq_id,type_id,specification,allowed_brands,allowed_grades,qty,awarded,unit,due_at)
 VALUES($1,$2,$3,'Bagged stock','{}','{}',$4,$4,'BAG',now()+interval '2 days')`, line, rfq, category, amount)
	exec(`INSERT INTO vendor_supplier_bids(id,rfq_id,line_id,seller_id,submitted_by,version,state)
 SELECT $1,$2,$3,id,$4,1,'AWARDED' FROM provider_workspaces WHERE created_by=$4`, bid, rfq, line, other)
	exec(`INSERT INTO vendor_bid_versions(bid_id,version,terms,expires_at) VALUES($1,1,'{}',now()+interval '1 day')`, bid)
	exec(`INSERT INTO vendor_purchase_orders(id,bid_id,bid_version,approved_by,qty,accepted,amount_minor,due_at,state,reason)
 VALUES($1,$2,1,$3,$4,$4,100,now()+interval '1 day','MATCHED','Matched purchase')`, po, bid, owner, amount)
	exec(`INSERT INTO vendor_goods_receipts(id,order_id,reference,action,accepted,rejected,note,recorded_by,created_at)
 VALUES($1,$2,'GRN-1','RECEIVE',$3,0,'Counted',$4,now()-interval '1 hour')`, grn, po, amount, owner)
	exec(`INSERT INTO vendor_invoice_matches(order_id,workspace_id,reference,qty,amount_minor,matched_by)
 VALUES($1,$2,'BILL-1',$3,100,$4)`, po, workspace, amount, owner)

	var warranty ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM vendor_product_warranties WHERE shipment_id=$1", shipment).Scan(&warranty); e != nil {
		t.Fatal(e)
	}
	exerciseExtension(t, k, buy, owner, session, warranty, other, foreign, po, grn)
	c := &domainkit.ReturnCollection{Start: time.Now().UTC().Add(-time.Minute), End: time.Now().UTC().Add(time.Hour), Pickup: destination, Code: strings.Repeat("e", 16)}
	claim := domainkit.BuyerReturn{CommerceHoldRequest: buy, ReturnRequest: domainkit.ReturnRequest{Shipment: shipment, Quantity: "1", Batch: batch, Reason: "DEFECTIVE", Collection: c}}
	call("returns", claim, 409)
	c.Consent = true
	c.Pickup = ids.New()
	call("returns", claim, 409)
	c.Pickup = destination
	rid := call("returns", claim, 200)["id"].(string)
	root := "/vendor/returns/" + rid
	view := func() body {
		t.Helper()
		res := k.Actor(owner, "GET", root, "", nil)
		if strings.Contains(string(res.Raw), destination.String()) || strings.Contains(string(res.Raw), c.Code) {
			t.Fatal("collection secret in history")
		}
		return expect(res, 200)
	}
	if view()["collection"].(body)["state"] != "REQUESTED" {
		t.Fatal("missing collection request")
	}
	expect(k.ActorSession(owner, session, "GET", root+"/collection", "", nil), 404)
	post(root+"/authorize", body{"version": 1}, 409)
	post(root+"/authorize", body{"version": 1, "collection_action": "BOOK"}, 200)
	expect(k.Actor(owner, "GET", root+"/collection", "", nil), 403)
	expect(k.ActorSession(other, foreign, "GET", root+"/collection", "", nil), 404)
	if expect(k.ActorSession(owner, session, "GET", root+"/collection", "", nil), 200)["pickup_ref"] != destination.String() {
		t.Fatal("wrong pickup")
	}
	receive := body{"version": 2, "quantity": "1", "batch": batch}
	post(root+"/receive", receive, 409)
	receive["collection_proof_ref"] = ids.New()
	receive["collection_code"] = strings.Repeat("b", 16)
	post(root+"/receive", receive, 409)
	receive["collection_code"] = c.Code
	receive["quantity"] = "2"
	post(root+"/receive", receive, 409)
	receive["quantity"] = "1"
	post(root+"/receive", receive, 200)
	expect(k.ActorSession(owner, session, "GET", root+"/collection", "", nil), 404)
	if view()["collection"].(body)["state"] != "COLLECTED" {
		t.Fatal("missing collection proof")
	}
	post(root+"/inspect", body{"version": 3, "findings": "Torn seam confirmed", "disposition": "QUARANTINE"}, 200)

	request := body{"receipt_id": grn, "lot_id": ids.New(), "version": 4}
	post(root+"/supplier-claim", request, 409)
	request["lot_id"] = lot
	result := post(root+"/supplier-claim", request, 201)
	post(root+"/supplier-claim", request, 409)
	read := "/vendor/procurement/purchase-orders/" + po.String() + "/return-claims"
	vendorRead := k.Actor(other, "GET", read, "", nil)
	expect(vendorRead, 200)
	if len(vendorRead.Items()) != 1 || strings.Contains(string(vendorRead.Raw), rid) || strings.Contains(string(vendorRead.Raw), buy.Buyer.String()) || strings.Contains(string(vendorRead.Raw), destination.String()) {
		t.Fatal("unsafe supplier disclosure", string(vendorRead.Raw))
	}
	answer := "/vendor/supplier-claims/" + result["id"].(string) + "/respond"
	reply := body{"outcome": "ACCEPTED", "evidence_ref": ids.New()}
	post(answer, reply, 409)
	expect(k.ActorSession(other, foreign, "POST", answer, ids.New().String(), reply), 200)
	expect(k.ActorSession(other, foreign, "POST", answer, ids.New().String(), reply), 409)
	final := view()
	if final["supplier_claim"].(body)["state"] != "ACCEPTED" || final["state"] != "INSPECTED" || final["version"] != 4.0 {
		t.Fatal("supplier response changed customer remedy", final)
	}
}
