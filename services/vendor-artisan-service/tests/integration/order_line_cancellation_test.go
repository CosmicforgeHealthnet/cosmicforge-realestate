package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestPaidOrderDispute(t *testing.T) {
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		exercisePaidLineCancellation(t, k, owner, other, warehouse, line, "DISPUTE")
	})
}

func TestPaidLineCancellation(t *testing.T) {
	for _, decision := range []string{"REFER", "DECLINE"} {
		t.Run(decision, func(t *testing.T) {
			exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
				exercisePaidLineCancellation(t, k, owner, other, warehouse, line, decision)
			})
		})
	}
}

func exercisePaidLineCancellation(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine, outcome string) {
	type body = map[string]any
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	check := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if e := k.RT.Pool.QueryRow(ctx, sql, args...).Scan(&ok); e != nil || !ok {
			t.Fatal(sql, e)
		}
	}
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	// Existing verified payment with two differently priced lines at one seller.
	buy := domainkit.CommerceHoldRequest{Buyer: ids.New(), Checkout: ids.New(), Quote: ids.New(), Digest: strings.Repeat("a", 64)}
	order, first, second, sku, hold, slot := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	acceptance, intent, allocation := ids.New(), ids.New(), ids.New()
	terms := strings.Repeat("d", 64)
	var workspace ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT workspace_id FROM vendor_warehouses WHERE id=$1", warehouse).Scan(&workspace); e != nil {
		t.Fatal(e)
	}
	exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'SPECIAL',$3)`, workspace, line.Product, sku)
	exec(`INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand)
 VALUES($1,$2,$3,$4,'new','BAG','VENDOR',1),($5,$2,$3,$4,'reserve','BAG','VENDOR',1)`, ids.New(), workspace, warehouse, sku, ids.New())
	exec(`INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at)
 VALUES($1,$2,$3,$4,'{}',now()+interval '1 hour')`, buy.Quote, buy.Buyer, buy.Checkout, buy.Digest)
	exec("INSERT INTO vendor_checkout_holds(quote_id,id,state) VALUES($1,$2,'PAID')", buy.Quote, hold)
	exec(`INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 VALUES($1,$2,$3,$4,$5,$6,'1','[]',now()+interval '1 hour','PAID')`, order, hold, workspace, acceptance, terms, ids.New())
	exec(`INSERT INTO vendor_payment_operations(hold_id,quote_ref,terms_digest,amount_minor,expires_at,intent_ref,allocation_ref,payment_state,reconcile_at)
 VALUES($1,$2,$3,330,now()+interval '1 hour',$4,$5,'VERIFIED_SUCCESS',NULL)`, hold, acceptance, terms, intent, allocation)
	exec(`INSERT INTO vendor_pickup_windows(id,warehouse_id,public_point,starts_at,ends_at,capacity,created_by) VALUES($1,$2,'Counter',now()-interval '1 minute',now()+interval '1 hour',2,$3)`, slot, warehouse, owner)
	exec("INSERT INTO vendor_pickup_reservations(hold_id,warehouse_id,window_id) VALUES($1,$2,$3)", hold, warehouse, slot)
	for _, x := range []struct {
		id, sku ids.ID
		qty     string
		gross   int
	}{{first, line.Variant, "1", 100}, {second, sku, "2", 200}} {
		exec(`INSERT INTO vendor_order_lines(id,order_id,sku_id,snapshot,tax_minor,fee_minor) VALUES($1,$2,$3,$4,$5,$6)`, x.id, order, x.sku,
			body{"product_id": line.Product, "product_version": 1, "variant_id": x.sku, "quantity": x.qty, "unit": "BAG", "subtotal_minor": x.gross}, x.gross/10, x.gross/20)
	}
	for _, batch := range []string{"a", "new", "reserve"} {
		if batch != "a" {
			exec(`INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id) SELECT $1,id,'RECEIVE',1,$2 FROM vendor_stock_lots WHERE sku_id=$3 AND batch=$4`, ids.New(), owner, sku, batch)
		}
		exec(`WITH held AS (INSERT INTO vendor_stock_reservations(id,lot_id,qty,expires_at,state,commerce_hold)
   SELECT $1,id,1,'infinity','HELD',$2 FROM vendor_stock_lots WHERE warehouse_id=$3 AND batch=$4 RETURNING *)
   INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,commerce_hold) SELECT $5,lot_id,id,'HOLD',qty,commerce_hold FROM held`, ids.New(), hold, warehouse, batch, ids.New())
	}
	root := "/vendor/orders/" + order.String()
	seller := func(path string, data body) domaintest.Response {
		return k.Actor(owner, "POST", path, ids.New().String(), data)
	}
	customer := func(actor ids.ID, path, key string, data any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "POST", "/vendor-artisan/commerce/"+path, key, data)
	}
	pick := body{"version": 1, "line_id": first, "window_id": slot, "quantity": "1"}
	shipped := expect(seller(root+"/shipments", pick), 200)["shipment_id"].(string)
	url := "/vendor/shipments/" + shipped
	expect(seller(url+"/pack", body{"version": 2}), 200)
	code := strings.Repeat("b", 16)
	expect(seller(url+"/record-proof", body{"version": 3, "code": code}), 200)
	report := domainkit.BuyerInspection{CommerceHoldRequest: buy, PickupInspection: domainkit.PickupInspection{Shipment: ids.MustParse(shipped), Code: code, Outcome: "ACCEPTED"}}
	expect(customer(buy.Buyer, "commitments/inspection", ids.New().String(), report), 200)
	check("SELECT state='PARTIAL' AND version=5 FROM vendor_seller_orders WHERE id=$1", order)
	if outcome == "DISPUTE" {
		exec("INSERT INTO provider_metric_projections(workspace_id,next_build) VALUES($1,now()+interval '1 hour') ON CONFLICT DO NOTHING", workspace)
		forecast := expect(k.Actor(owner, "POST", "/analytics/recommendations", ids.New().String(), body{"workspace_id": workspace, "view": "VENDOR", "warehouse_id": warehouse}), 200)
		predicted := false
		for _, item := range forecast["items"].([]any) {
			row := item.(body)
			if row["action"] != "FORECAST_STOCK" {
				continue
			}
			ev := row["evidence"].(body)
			if ev["sku_id"] == line.Variant.String() && ev["sample_units"] == 1.0 && ev["horizon_days"] == 7.0 && ev["expected_demand"] == 0.233 && ev["projected_shortfall"] == 0.0 {
				predicted = true
			}
		}
		if !predicted {
			t.Fatal("missing one-sale forecast", forecast)
		}
		note := body{"order_version": 5, "note": "Internal loading ramp 7"}
		notes := root + "/notes"
		expect(k.Actor(other, "POST", notes, ids.New().String(), note), 404)
		expect(k.Actor(other, "GET", notes, "", nil), 404)
		key := ids.New().String()
		for range 2 {
			expect(k.Actor(owner, "POST", notes, key, note), 201)
		}
		list := k.Actor(owner, "GET", notes, "", nil)
		expect(list, 200)
		if len(list.Items()) != 1 || list.Items()[0].(body)["note"] != note["note"] {
			t.Fatal(string(list.Raw))
		}
		in := domainkit.BuyerOrderDispute{CommerceHoldRequest: buy, OrderDisputeInput: domainkit.OrderDisputeInput{Action: "OPEN", Order: order, Line: first, Version: 5, Reason: "DELIVERY", Detail: "Obscured parcel label"}}
		submit := func(key string, want int) body { return expect(customer(buy.Buyer, "order-disputes", key, in), want) }
		expect(customer(ids.New(), "order-disputes", ids.New().String(), in), 404)
		in.Checkout = ids.New()
		submit(ids.New().String(), 404)
		in.Checkout = buy.Checkout
		in.Line = ids.New()
		submit(ids.New().String(), 404)
		in.Line = first
		in.Version = 4
		submit(ids.New().String(), 409)
		in.Version = 5
		key = ids.New().String()
		opened := submit(key, 200)
		dispute := ids.MustParse(opened["id"].(string))
		check("SELECT EXISTS(SELECT FROM provider_metric_invalidations i JOIN outbox_events e USING(event_id) WHERE i.workspace_id=$1 AND e.aggregate_id=$2 AND e.event_type='artisan.seller_order.updated.v1')", workspace, order)
		if opened["state"] != "PENDING" || submit(key, 200)["id"] != dispute.String() {
			t.Fatal(opened)
		}
		in.Version = 6
		submit(ids.New().String(), 409)
		expect(seller(notes, note), 409)
		in.Action, in.Case, in.CaseVersion, in.Reason = "ACKNOWLEDGE", &dispute, 1, ""
		submit(ids.New().String(), 409)
		check("SELECT EXISTS(SELECT FROM provider_open_commitments WHERE workspace_id=$1 AND kind='ORDER_DISPUTE' AND resource_id=$2)", workspace, dispute)
		check("SELECT EXISTS(SELECT FROM provider_communication_resources WHERE workspace_id=$1 AND kind='DISPUTE' AND resource_id=$2 AND buyer_ref=$3)", workspace, dispute, buy.Buyer)
		meet := func(actor ids.ID, tail string, data any) domaintest.Response {
			method := "GET"
			if data != nil {
				method = "POST"
			}
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, method, "/vendor-artisan/communications/contexts"+tail, ids.New().String(), data)
		}
		contextPath := func(kind string, resource ids.ID) string {
			c := body{"resource_id": resource, "resource_type": kind}
			expect(meet(ids.New(), "", c), 404)
			d := expect(meet(buy.Buyer, "", c), 202)
			path := "/" + d["id"].(string)
			expect(meet(ids.New(), path, nil), 404)
			page := expect(meet(buy.Buyer, path, nil), 200)
			if page["contact_mode"] != "MASKED" || page["resource_type"] != kind || page["resource_id"] != resource.String() {
				t.Fatal(page)
			}
			return path
		}
		orderRoom := contextPath("ORDER", order)
		disputeRoom := contextPath("DISPUTE", dispute)
		if orderRoom == disputeRoom {
			t.Fatal("order and dispute shared access")
		}
		read := k.Actor(owner, "GET", root, "", nil)
		expect(read, 200)
		if !strings.Contains(string(read.Raw), dispute.String()) || strings.Contains(string(read.Raw), in.Detail) || strings.Contains(string(read.Raw), note["note"].(string)) {
			t.Fatal("incorrect seller disclosure", string(read.Raw))
		}
		check("SELECT NOT EXISTS(SELECT FROM vendor_order_dispute_status WHERE line_id=$1)", second)
		admin, appeal, maker, checker := ids.New(), ids.New(), ids.New(), ids.New()
		ref := "vendor-dispute:" + dispute.String()
		var digest, grounds, mode atomic.Value
		remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned review")
			}
			var d body
			path := r.URL.Path
			if r.Method == "POST" {
				if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
					t.Error(err)
					return
				}
				switch path {
				case "/internal/v1/cases":
					a := d["attributes"].(body)
					if d["kind"] != "ORDER_DISPUTE" || d["amount_minor"] != nil || d["source_reference"] != ref || a["order_id"] != order.String() || a["line_id"] != first.String() || r.Header.Get("Idempotency-Key") != ref {
						t.Error("invalid order case", d)
					}
					digest.Store(a["digest"].(string))
				case "/internal/v1/cases/" + admin.String() + "/appeals":
					if d["appellant_reference"] != ref || r.Header.Get("Idempotency-Key") != "appeal:"+admin.String() {
						t.Error("wrong appeal", d)
					}
					grounds.Store(d["digest"].(string))
				default:
					t.Error("wrong admin route", path)
				}
			} else if path == "/internal/v1/cases/by-source" {
				a := body{"digest": digest.Load(), "line_id": first, "order_id": order}
				d = body{"id": admin, "kind": "ORDER_DISPUTE", "source_service": string(platform.ArtisanService), "source_reference": ref, "state": "DECIDED", "outcome": "REJECTED", "proposed_by": maker, "decided_by": checker, "version": 4, "attributes": a}
				if r.URL.Query().Get("kind") == "APPEAL" {
					d["kind"], d["id"], d["outcome"], d["parent_case_id"], d["source_reference"] = "APPEAL", appeal, "OVERTURNED", admin, "appeal:"+admin.String()
					d["attributes"] = body{"digest": grounds.Load(), "appellant_reference": ref}
				}
				if r.URL.Query().Get("reference") != d["source_reference"] {
					t.Error("wrong case reference")
				}
				switch mode.Load() {
				case "open":
					d["state"] = "OPEN"
				case "same":
					d["decided_by"] = maker
				case "line":
					a["line_id"] = second
				case "spoof":
					a["digest"] = strings.Repeat("x", 64)
				case "case":
					d["id"] = ids.New()
				case "parent":
					d["parent_case_id"] = ids.New()
				}
			} else {
				t.Error("unexpected route", path)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body{"data": d})
		}))
		defer remote.Close()
		t.Setenv("ADMIN_SERVICE_URL", remote.URL)
		k.RT.Cfg.Loader = config.New()
		worker := usecases.New(k.RT)
		sweep := func(as string, fail bool) {
			t.Helper()
			mode.Store(as)
			exec("UPDATE vendor_order_disputes SET next_check=now() WHERE id=$1", dispute)
			if e := worker.Sweep(ctx); (e != nil) != fail {
				t.Fatalf("%s error=%v", as, e)
			}
		}
		sweep("open", false)
		for _, m := range []string{"same", "line", "spoof", "case"} {
			sweep(m, true)
		}
		check("SELECT state='PENDING' AND version=1 AND admin_case=$2 FROM vendor_order_disputes WHERE id=$1", dispute, admin)
		sweep("valid", false)
		check("SELECT state='REJECTED' AND version=2 FROM vendor_order_disputes WHERE id=$1", dispute)
		in.Action, in.Version, in.CaseVersion, in.Detail = "APPEAL", 7, 2, "Photo shows the delivery label"
		submit(ids.New().String(), 200)
		sweep("parent", true)
		sweep("valid", false)
		check("SELECT state='UPHELD' AND version=4 AND appeal_case=$2 AND appeal_outcome='OVERTURNED' FROM vendor_order_disputes WHERE id=$1", dispute, appeal)
		in.Action, in.Version, in.CaseVersion, in.Detail = "ACKNOWLEDGE", 9, 4, "Seller replaced the missing label"
		if d := submit(ids.New().String(), 200); d["state"] != "RESOLVED" {
			t.Fatal(d)
		}
		check("SELECT NOT EXISTS(SELECT FROM provider_open_commitments WHERE kind='ORDER_DISPUTE' AND resource_id=$1)", dispute)
		check("SELECT NOT EXISTS(SELECT FROM provider_communication_resources WHERE kind='DISPUTE' AND resource_id=$1)", dispute)
		expect(meet(buy.Buyer, disputeRoom, nil), 404)
		expect(meet(buy.Buyer, orderRoom, nil), 200)
		check("SELECT state='PARTIAL' AND version=10 FROM vendor_seller_orders WHERE id=$1", order)
		check("SELECT count(*)=2 FROM vendor_stock_reservations WHERE commerce_hold=$1 AND state='HELD'", hold)
		check("SELECT amount_minor=330 AND payment_state='VERIFIED_SUCCESS' FROM vendor_payment_operations WHERE hold_id=$1", hold)
		return
	}
	in := domainkit.BuyerLineCancellation{CommerceHoldRequest: buy, LineCancellationInput: domainkit.LineCancellationInput{Order: order, Line: first, Version: 5, Reason: "DELIVERY_DELAY", Amount: 110}}
	submit := func(key string) domaintest.Response { return customer(buy.Buyer, "line-cancellations", key, in) }
	expect(submit(ids.New().String()), 409)
	in.Line = second
	expect(submit(ids.New().String()), 409)
	in.Amount = 220
	expect(customer(ids.New(), "line-cancellations", ids.New().String(), in), 404)
	in.Checkout = ids.New()
	expect(submit(ids.New().String()), 404)
	in.Checkout = buy.Checkout
	key := ids.New().String()
	cid := expect(submit(key), 200)["id"].(string)
	if expect(submit(key), 200)["id"] != cid {
		t.Fatal("request was not idempotent")
	}
	in.Version = 6
	expect(submit(ids.New().String()), 409)
	pick["version"], pick["line_id"] = 6, second
	expect(seller(root+"/shipments", pick), 409)
	path := root + "/line-cancellations"
	decision := body{"cancellation_id": cid, "order_version": 6, "amount_minor": 220, "decision": "REFER", "reason": "BUYER_REQUEST"}
	expect(seller(path, decision), 403)
	sessions := map[ids.ID]ids.ID{owner: ids.New(), other: ids.New()}
	for a, id := range sessions {
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", id, a)
	}
	decide := func(who ids.ID) domaintest.Response {
		return k.ActorSession(who, sessions[who], "POST", path, ids.New().String(), decision)
	}
	expect(decide(other), 404)
	decision["amount_minor"] = 219
	expect(decide(owner), 409)
	decision["amount_minor"] = 220
	if outcome == "DECLINE" {
		decision["decision"] = "DECLINE"
		expect(decide(owner), 400)
		decision["reason"] = "FULFILMENT_REQUIRED"
		expect(decide(owner), 200)
		check("SELECT state='DECLINED' AND request IS NULL AND reconcile_at IS NULL AND released_at IS NULL FROM vendor_line_cancellations WHERE id=$1", cid)
		pick["version"] = 7
		expect(seller(root+"/shipments", pick), 200)
		check("SELECT state='PICKED' AND cancellation->>'state'='DECLINED' FROM vendor_order_line_progress WHERE id=$1", second)
		return
	}
	expect(decide(owner), 200)
	expect(decide(owner), 404)
	check("SELECT state='PENDING_PAYMENT' AND refunded_minor=0 FROM vendor_line_cancellations WHERE id=$1", cid)
	var received, mode atomic.Value
	var posts, admin atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned authority read")
		}
		var d body
		switch r.URL.Path {
		case "/internal/v1/goods-return-reviews":
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
				t.Error(e)
				return
			}
			if r.Header.Get("Idempotency-Key") != "review-"+cid || d["amount_minor"] != 220.0 || d["return_id"] != cid || d["order_id"] != order.String() || d["variant_id"] != sku.String() || d["allocation_id"] != allocation.String() || d["quote_id"] != acceptance.String() {
				t.Error("wrong Payment request", d)
			}
			posts.Add(1)
			received.Store(d)
			d["state"] = "PENDING_PAYMENT"
		case "/internal/v1/cases":
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
				t.Error(e)
				return
			}
			attr := d["attributes"].(body)
			if r.Header.Get("Idempotency-Key") != "goods-return:"+cid || d["kind"] != "FINANCIAL_REMEDY" || d["amount_minor"] != 220.0 || attr["digest"] != received.Load().(body)["digest"] || attr["cancellation"].(body)["line_id"] != second.String() || attr["inspection"] != nil {
				t.Error("wrong Admin request", d)
			}
			admin.Add(1)
		case "/internal/v1/goods-return-reviews/" + cid:
			d = body{}
			for k, v := range received.Load().(body) {
				d[k] = v
			}
			d["decision"], d["state"], d["refunded_minor"] = "APPROVED", "REFUNDED", 220
			switch mode.Load() {
			case "foreign":
				d["allocation_id"] = ids.New()
			case "unapproved":
				delete(d, "decision")
			case "partial":
				d["state"], d["refunded_minor"] = "PENDING_PAYMENT", 10
			case "reversed":
				d["state"], d["refunded_minor"] = "FAILED", 0
			}
		case "/internal/v1/goods-commitments/" + acceptance.String():
			d = body{"quote_id": acceptance, "hold_ref": hold, "allocation_id": allocation, "intent_id": intent, "state": "VERIFIED_SUCCESS", "terms_digest": terms, "amount_minor": 330, "currency": "NGN", "business_ref": "commerce:" + buy.Checkout.String()}
			if mode.Load() == "superseded" {
				d["allocation_id"] = ids.New()
			}
		default:
			t.Error("unexpected route", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body{"data": d})
	}))
	defer remote.Close()
	t.Setenv("PAYMENT_SERVICE_URL", remote.URL)
	t.Setenv("ADMIN_SERVICE_URL", remote.URL)
	k.RT.Cfg.Loader = config.New()
	worker := usecases.New(k.RT)
	sweep := func(result string, fail bool) {
		t.Helper()
		mode.Store(result)
		exec("UPDATE vendor_line_cancellations SET reconcile_at=now() WHERE id=$1", cid)
		if e := worker.Sweep(ctx); (e != nil) != fail {
			t.Fatal(result, e)
		}
	}
	sweep("start", false)
	sweep("partial", false)
	for _, bad := range []string{"foreign", "unapproved", "superseded"} {
		sweep(bad, true)
	}
	check("SELECT state='PENDING_PAYMENT' AND refunded_minor=10 AND released_at IS NULL FROM vendor_line_cancellations WHERE id=$1", cid)
	check("SELECT count(*)=2 FROM vendor_stock_reservations WHERE commerce_hold=$1 AND state='HELD'", hold)
	check("SELECT state='CANCELLATION_PENDING' FROM vendor_order_line_progress WHERE id=$1", second)
	sweep("complete", false)
	sweep("complete", false)
	// An accepted sibling still consumes that pickup place.
	slots := expect(k.Actor(owner, "GET", "/vendor/pickup-windows?workspace_id="+workspace.String(), "", nil), 200)
	if slots["items"].([]any)[0].(body)["reserved"] != 1.0 {
		t.Fatal("sibling pickup was released", slots)
	}
	check("SELECT state='COLLECTED' FROM vendor_seller_orders WHERE id=$1", order)
	check("SELECT state='ACCEPTED' AND accepted_qty='1' FROM vendor_order_line_progress WHERE id=$1", first)
	check("SELECT state='CANCELLED' AND cancellation->>'state'='REFUNDED' FROM vendor_order_line_progress WHERE id=$1", second)
	check("SELECT refunded_minor=220 AND verified_minor=330 FROM provider_commercial_sources WHERE source='GOODS' AND source_id=$1", order)
	check("SELECT EXISTS(SELECT FROM outbox_events WHERE event_type='artisan.order_line.changed.v1' AND aggregate_id=$1 AND payload->>'state'='CANCELLED')", second)
	check("SELECT NOT EXISTS(SELECT FROM provider_open_commitments WHERE resource_id=$1)", cid)
	sweep("reversed", false)
	check("SELECT EXISTS(SELECT FROM provider_open_commitments WHERE resource_id=$1 AND kind='LINE_CANCELLATION')", cid)
	check("SELECT source_state='PAYMENT_REVIEW' AND refunded_minor=0 FROM provider_commercial_sources WHERE source='GOODS' AND source_id=$1", order)
	sweep("complete", false)
	check("SELECT count(*) FILTER(WHERE action='HANDOVER')=1 AND count(*) FILTER(WHERE action='RELEASE')=2 FROM vendor_stock_movements WHERE commerce_hold=$1", hold)
	check("SELECT sum(on_hand)=2 FROM vendor_stock_lots WHERE sku_id=$1", sku)
	if posts.Load() != 1 || admin.Load() != 1 {
		t.Fatal("duplicate external reviews", posts.Load(), admin.Load())
	}
	got := k.Actor(owner, "GET", root, "", nil)
	if got.Status != 200 || !strings.Contains(string(got.Raw), cid) || !strings.Contains(string(got.Raw), "REFUNDED") || strings.Contains(string(got.Raw), allocation.String()) || strings.Contains(string(got.Raw), buy.Buyer.String()) {
		t.Fatal(string(got.Raw))
	}
}
