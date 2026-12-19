package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestVerifiedFeedbackAndRisk(t *testing.T) {
	ctx := t.Context()
	var invalid atomic.Bool
	var mu sync.Mutex
	cases := map[string]map[string]any{}
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned moderation call")
		}
		w.Header().Set("Content-Type", "application/json")
		ref := r.URL.Query().Get("reference")
		if r.Method == "POST" {
			var d map[string]any
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
				t.Error(e)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/appeals") {
				parent := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/cases/"), "/appeals")
				d["kind"] = "APPEAL"
				d["attributes"] = map[string]any{"digest": d["digest"]}
				d["parent_case_id"] = parent
				d["source_reference"] = "appeal:" + parent
			}
			ref = d["source_reference"].(string)
			if r.Header.Get("Idempotency-Key") != ref {
				t.Error("retry key")
			}
			if cases[ref] == nil {
				d["id"] = ids.New()
				d["source_service"] = string(platform.ArtisanService)
				d["state"] = "DECIDED"
				d["version"] = 4
				d["outcome"] = map[string]string{"HIGH_RISK": "RESTRICT", "MODERATION": "KEEP", "APPEAL": "OVERTURNED", "PROVIDER_REMEDIATION": "VERIFIED"}[d["kind"].(string)]
				d["proposed_by"] = ids.New()
				d["decided_by"] = ids.New()
				cases[ref] = d
			}
		}
		data := map[string]any{}
		for k, v := range cases[ref] {
			data[k] = v
		}
		if invalid.Load() {
			data["decided_by"] = data["proposed_by"]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer admin.Close()
	t.Setenv("ADMIN_SERVICE_URL", admin.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { rt.Cfg.Loader = config.New(); return usecases.New(rt) })
	seed, e := catalogue.Open()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = seed.Apply(ctx, k.RT.Pool); e != nil {
		t.Fatal(e)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	buyer := ids.New()
	booking := seedRentalOperator(t, k, buyer, time.Now().UTC().Add(-48*time.Hour), map[string]map[string]any{})
	var owner, service ids.ID
	if e = k.RT.Pool.QueryRow(ctx, `SELECT worker_id,service_id FROM artisan_service_slots`).Scan(&owner, &service); e != nil {
		t.Fatal(e)
	}
	call := func(who ids.ID, method, path string, body any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, method, "/vendor-artisan"+path, ids.New().String(), body)
	}
	feedback := domainkit.BuyerFeedback{Buyer: buyer, EmailHash: security.SHA256Hex([]byte("buyer@example.test")), FeedbackInput: domainkit.FeedbackInput{Source: "BOOKING", SourceID: booking, Dimensions: map[string]int{"quality": 5, "workmanship": 4}, Detail: "Heavy lifting completed safely", Independent: true}}
	expect(call(buyer, "POST", "/reviews", feedback), 404)
	exec("UPDATE artisan_service_bookings SET visit_state='COMPLETED' WHERE id=$1", booking)
	expect(call(ids.New(), "POST", "/reviews", feedback), 404)
	good := feedback.EmailHash
	feedback.EmailHash = security.SHA256Hex([]byte("equipment-company@example.test"))
	expect(call(buyer, "POST", "/reviews", feedback), 403)
	feedback.EmailHash = security.SHA256Hex([]byte("qualified-operator@example.test"))
	expect(call(buyer, "POST", "/reviews", feedback), 403)
	feedback.EmailHash = good
	feedback.Dimensions["quality"] = 6
	expect(call(buyer, "POST", "/reviews", feedback), 400)
	feedback.Dimensions["quality"] = 5
	feedback.Dimensions["response"] = 0
	expect(call(buyer, "POST", "/reviews", feedback), 400)
	feedback.Dimensions["response"] = 5
	feedback.Dimensions["communication"] = 4
	entry := expect(call(buyer, "POST", "/reviews", feedback), 202)["id"].(string)
	var classified bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT provenance->>'legal_type'='BUSINESS' AND provenance->>'category_key'=c.category_key
 AND provenance->>'mixed'='false' AND provenance->>'emergency'='false'
 AND provenance#>>'{signals,progress_without_arrival}'='true' AND NOT provenance->'signals' ? 'owner_token_reuse_last_day' FROM provider_feedback f JOIN provider_category_verification_cases c ON c.id=f.category_case_id WHERE f.id=$1`, entry).Scan(&classified); err != nil || !classified {
		t.Fatal("missing source-specific triage facts", err)
	}
	expect(call(buyer, "POST", "/reviews", feedback), 409)
	read := func(kind string) domaintest.Response {
		return call(buyer, "GET", "/"+kind+"/"+service.String()+"/reviews", nil)
	}
	count := func(want float64) {
		t.Helper()
		out := expect(read("services"), 200)
		if out["review_count"] != want {
			t.Fatal(out)
		}
	}
	count(0)
	invalid.Store(true)
	if e = k.App.Sweep(ctx); e == nil {
		t.Fatal("accepted a self-approved moderation decision")
	}
	count(0)
	invalid.Store(false)
	sweep := func() {
		t.Helper()
		exec("UPDATE provider_feedback_cases SET next_attempt=now() WHERE decision IS NULL")
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sweep()
	count(1)
	var ranked int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM provider_listing_ratings WHERE listing_id=$1 AND role='ARTISAN' AND rating=4.5 AND review_count=1`, service).Scan(&ranked); err != nil || ranked != 1 {
		t.Fatalf("moderated rating missing: %d %v", ranked, err)
	}
	if expect(read("products"), 200)["review_count"] != float64(0) {
		t.Fatal("role rating crossed")
	}
	post := func(path string) domaintest.Response {
		return k.Actor(owner, "POST", path, ids.New().String(), map[string]string{"detail": "Reviewed the original equipment evidence"})
	}
	expect(post("/vendor/reviews/"+entry+"/respond"), 404)
	expect(post("/artisan/reviews/"+entry+"/respond"), 202)
	expect(post("/artisan/reviews/"+entry+"/respond"), 409)
	sweep()
	raw := string(read("services").Raw)
	if !strings.Contains(raw, `"response":5`) || !strings.Contains(raw, "Reviewed the original") || strings.Contains(raw, booking.String()) || strings.Contains(raw, buyer.String()) {
		t.Fatal(raw)
	}
	feedback.Dimensions = nil
	feedback.Signal = "FALSE_EVIDENCE"
	feedback.Detail = "Photos of a different job were submitted"
	report := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	checkGrant := func(want string) {
		t.Helper()
		var state string
		if e = k.RT.Pool.QueryRow(ctx, "SELECT state FROM provider_category_grants WHERE role='ARTISAN'").Scan(&state); e != nil || state != want {
			t.Fatal(state, e)
		}
	}
	nextSlot, nextBooking := ids.New(), ids.New()
	exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at)
 VALUES($1,$2,1,$3,'NG-LA','Africa/Lagos',now()+interval '1 hour',now()+interval '3 hours')`, nextSlot, service, owner)
	exec(`INSERT INTO artisan_service_bookings(id,slot_id,buyer_ref,snapshot,digest,state,expires_at,accepted_at)
 VALUES($1,$2,$3,'{}',repeat('c',64),'CONFIRMED',now()+interval '1 hour',now())`, nextBooking, nextSlot, buyer)
	checkGrant("ACTIVE")
	invalid.Store(true)
	if e = k.App.Sweep(ctx); e == nil {
		t.Fatal("self-approved case enforced")
	}
	invalid.Store(false)
	mu.Lock()
	risk := cases["feedback:"+report]
	command := domainkit.ProviderDecision{Case: risk["id"].(ids.ID), Feedback: ids.MustParse(report), Reference: "feedback:" + report, Kind: "HIGH_RISK", Version: 4, Maker: risk["proposed_by"].(ids.ID), Checker: risk["decided_by"].(ids.ID), Digest: risk["attributes"].(map[string]any)["digest"].(string), Outcome: "RESTRICT"}
	mu.Unlock()
	issue := func(caller platform.Service, cmd domainkit.ProviderDecision) domaintest.Response {
		return k.Service(caller, ids.Nil, "POST", "/vendor-artisan/admin/decisions", ids.New().String(), cmd)
	}
	expect(issue(platform.MarketplaceService, command), 403)
	mismatch := command
	mismatch.Digest = strings.Repeat("a", 64)
	expect(issue(platform.AdminService, mismatch), 409)
	mismatch = command
	mismatch.Version = 3
	expect(issue(platform.AdminService, mismatch), 409)
	checkGrant("ACTIVE")
	for range 2 {
		applied := expect(issue(platform.AdminService, command), 200)
		if applied["category_state"] != "SUSPENDED" || applied["state"] != "APPLIED" {
			t.Fatal(applied)
		}
	}
	sweep()
	var eventID ids.ID
	if e = k.RT.Pool.QueryRow(ctx, `SELECT event_id FROM provider_restriction_notices`).Scan(&eventID); e != nil {
		t.Fatal(e)
	}
	recipients := func(from platform.Service, v domainkit.RestrictionLookup) domaintest.Response {
		return k.Service(from, ids.Nil, "POST", "/vendor-artisan/restriction-notices/"+eventID.String(), ids.New().String(), v)
	}
	expect(recipients(platform.AdminService, domainkit.RestrictionLookup{}), 403)
	if r := expect(recipients(platform.MarketplaceService, domainkit.RestrictionLookup{}), 200); r["event_id"] != eventID.String() || len(r["buyers"].([]any)) != 1 || r["buyers"].([]any)[0] != buyer.String() {
		t.Fatal("unbound source notice", r)
	}
	outsiderID := ids.New()
	for _, v := range []domainkit.RestrictionLookup{{Target: &outsiderID}, {After: &buyer}} {
		if r := expect(recipients(platform.MarketplaceService, v), 200); len(r["buyers"].([]any)) != 0 {
			t.Fatal("crossed recipients", r)
		}
	}
	if r := expect(recipients(platform.MarketplaceService, domainkit.RestrictionLookup{Target: &buyer}), 200); len(r["buyers"].([]any)) != 1 {
		t.Fatal("customer omitted")
	}
	alerts := call(buyer, "GET", "/risk/alerts", nil)
	expect(alerts, 200)
	if len(alerts.Items()) != 1 || !strings.Contains(string(alerts.Raw), nextBooking.String()) || strings.Contains(string(alerts.Raw), feedback.Detail) {
		t.Fatal(string(alerts.Raw))
	}
	if len(call(ids.New(), "GET", "/risk/alerts", nil).Items()) != 0 {
		t.Fatal("alert leaked")
	}
	checkGrant("SUSPENDED")
	response := k.Actor(owner, "GET", "/reviews", "", nil)
	expect(response, 200)
	if strings.Contains(string(response.Raw), feedback.Detail) || strings.Contains(string(response.Raw), buyer.String()) {
		t.Fatal("investigation data leaked")
	}
	metrics := k.Actor(owner, "GET", "/quality/metrics", "", nil)
	expect(metrics, 200)
	data := metrics.Items()[0].(map[string]any)
	if data["completed"] != float64(1) || data["feedback"].(map[string]any)["confirmed_reports"] != float64(1) {
		t.Fatal(data)
	}
	expect(post("/reviews/"+report+"/challenge"), 202)
	expect(post("/reviews/"+entry+"/challenge"), 202)
	expect(post("/reviews/"+entry+"/challenge"), 409)
	sweep()
	checkGrant("ACTIVE")
	count(0)
	expect(post("/reviews/"+entry+"/challenge"), 404)
	if len(call(buyer, "GET", "/risk/alerts", nil).Items()) != 0 {
		t.Fatal("overturned alert still visible")
	}
	expect(recipients(platform.MarketplaceService, domainkit.RestrictionLookup{Target: &buyer}), 404)

	seller, workspace, product, depot, sku := seedRentalProduct(t, k, map[string]map[string]any{})
	quote, hold, order, line, window, manifest := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'MOWER',$3)`, workspace, product, sku)
	exec(`INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at) VALUES($1,$2,$3,repeat('a',64),$4,now())`, quote, buyer, ids.New(), map[string]any{"lines": []map[string]any{{"variant_id": sku, "quantity": "1", "unit": "EACH", "subtotal_minor": 4000}}})
	exec(`INSERT INTO vendor_checkout_holds(quote_id,id,state) VALUES($1,$2,'PAID')`, quote, hold)
	exec(`INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 VALUES($1,$2,$3,$4,repeat('a',64),$5,'1','{}',now(),'COLLECTED')`, order, hold, workspace, ids.New(), ids.New())
	exec(`INSERT INTO vendor_order_lines(id,order_id,sku_id,snapshot,tax_minor,fee_minor) VALUES($1,$2,$3,'{"product_version":1,"subtotal_minor":4000,"quantity":"1","unit":"EACH"}',0,0)`, line, order, sku)
	exec(`INSERT INTO vendor_pickup_windows(id,warehouse_id,public_point,starts_at,ends_at,capacity,created_by) VALUES($1,$2,'Mower depot',now()-interval '2 hours',now(),1,$3)`, window, depot, seller)
	exec(`INSERT INTO vendor_shipments(id,order_id,line_id,window_id,qty,state,created_by,buyer_ref,inspected_at) VALUES($1,$2,$3,$4,1,'ACCEPTED',$5,$6,now())`, manifest, order, line, window, seller, buyer)
	feedback.FeedbackInput = domainkit.FeedbackInput{Source: "ORDER_LINE", SourceID: line, Detail: "Good performance", Independent: true, Dimensions: map[string]int{"quality": 4, "authenticity": 3}}
	expect(call(buyer, "POST", "/reviews", feedback), 404)
	exec(`INSERT INTO vendor_payment_operations(hold_id,quote_ref,terms_digest,amount_minor,expires_at,intent_ref,allocation_ref,payment_state,reconcile_at)
 VALUES($1,$2,repeat('a',64),4000,now(),$3,$4,'VERIFIED_SUCCESS',NULL)`, hold, ids.New(), ids.New(), ids.New())
	// A confirmed intent alone cannot attest an unrelated quote or terms.
	expect(call(buyer, "POST", "/reviews", feedback), 404)
	exec("UPDATE vendor_payment_operations SET quote_ref=(SELECT acceptance_ref FROM vendor_seller_orders WHERE id=$2),terms_digest=repeat('b',64) WHERE hold_id=$1", hold, order)
	expect(call(buyer, "POST", "/reviews", feedback), 404)
	exec("UPDATE vendor_payment_operations SET terms_digest=repeat('a',64) WHERE hold_id=$1", hold)
	expect(call(buyer, "POST", "/reviews", feedback), 202)
	feedback.Dimensions = nil
	feedback.Signal = "COUNTERFEIT"
	feedback.Detail = "Mower serial label appears replaced"
	firstReport := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	feedback.Signal = "UNSAFE"
	secondReport := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	sweep()
	feedbackPage := expect(call(buyer, "GET", "/products/"+product.String()+"/reviews", nil), 200)
	if feedbackPage["review_count"] != float64(1) {
		t.Fatal(feedbackPage)
	}
	checkVendor := func(want string) {
		t.Helper()
		var status string
		if e := k.RT.Pool.QueryRow(ctx, "SELECT state FROM provider_category_grants WHERE role='VENDOR'").Scan(&status); e != nil || status != want {
			t.Fatal(status, e)
		}
	}
	checkVendor("SUSPENDED")
	owner = seller
	expect(post("/reviews/"+firstReport+"/challenge"), 202)
	sweep()
	checkVendor("SUSPENDED")
	expect(post("/reviews/"+secondReport+"/challenge"), 202)
	sweep()
	checkVendor("ACTIVE")

	feedback.Signal = "FALSE_STOCK"
	stockReport := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	sweep()
	checkVendor("SUSPENDED")
	repairPath := "/reviews/" + stockReport + "/remediations"
	source := expect(k.Actor(seller, "GET", repairPath, "", nil), 200)
	if source["listing_id"] != product.String() || source["original_version"] != float64(1) {
		t.Fatal(source)
	}
	outsider := k.Account("other-owner@vendor.test")
	expect(k.Actor(outsider, "GET", repairPath, "", nil), 404)
	plan := map[string]any{"listing_version": 2, "source_case_id": source["source_case_id"], "cause": "Inventory synced too late", "correction": "Changed the stock promise in the product terms", "prevention": "Check each unit before stocking"}
	submit := func(actor ids.ID) domaintest.Response {
		return k.Actor(actor, "POST", repairPath, ids.New().String(), plan)
	}
	expect(submit(outsider), 404)
	expect(submit(seller), 409)
	draft := func(revision int) {
		exec(`INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT product_id,$2,schema_version,schema_snapshot,payload||jsonb_build_object('description','Updated stock promise '||$2::bigint::text),created_by FROM vendor_product_versions WHERE product_id=$1 AND version=1`, product, revision)
		exec(`UPDATE vendor_products SET version=$2,state='DRAFT' WHERE id=$1`, product, revision)
	}
	draft(2)
	expect(submit(seller), 202)
	checkPending := func(want bool) {
		t.Helper()
		var pending bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_open_commitments WHERE workspace_id=$1 AND role='VENDOR' AND kind='REMEDIATION')`, workspace).Scan(&pending); err != nil || pending != want {
			t.Fatal("incorrect corrective action blocker", err)
		}
	}
	checkPending(true)
	expect(submit(seller), 409)
	invalid.Store(true)
	if e = k.App.Sweep(ctx); e == nil {
		t.Fatal("self-approved remediation accepted")
	}
	invalid.Store(false)
	checkVendor("SUSPENDED")
	draft(3)
	exec("UPDATE provider_remediation_cases SET next_attempt=now()")
	sweep()
	checkVendor("SUSPENDED")
	plan["listing_version"] = 3
	expect(submit(seller), 202)
	sweep()
	checkVendor("ACTIVE")
	checkPending(false)
	log := expect(k.Actor(seller, "GET", repairPath, "", nil), 200)
	entries := log["actions"].([]any)
	if len(entries) != 2 || entries[0].(map[string]any)["state"] != "VERIFIED" || entries[1].(map[string]any)["state"] != "SUPERSEDED" || log["decision"] != "RESTRICT" {
		t.Fatal(log)
	}
	expect(submit(seller), 409)
	var retained bool
	if e = k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_products WHERE id=$1 AND state='DRAFT' AND version=3)`, product).Scan(&retained); e != nil || !retained {
		t.Fatal("remediation published the draft", e)
	}

	// Review only the immutable lot links. A seller label alone cannot identify
	// a supplier, and an observed refund does not establish fraud.
	lot, reservation, returnID := ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,revoked_at,revoke_reason)
 VALUES($1,$2,now()-interval '1 hour',now()-interval '1 hour',now()+interval '1 hour',now(),'TOKEN_REUSE')`, ids.New(), seller)
	exec(`INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand,serial,serial_origin)
 VALUES($1,$2,$3,$4,'mower batch','EACH','VENDOR',0,'SECRET-MOWER-SERIAL',true)`, lot, workspace, depot, sku)
	exec(`INSERT INTO vendor_stock_reservations(id,lot_id,qty,commerce_hold,expires_at,state)
 VALUES($1,$2,1,$3,now()+interval '1 day','COLLECTED')`, reservation, lot, hold)
	exec(`INSERT INTO vendor_manifest_lots(shipment_id,reservation_id,qty) VALUES($1,$2,1)`, manifest, reservation)
	exec(`INSERT INTO vendor_returns(id,shipment_id,reservation_id,line_id,qty,reason,terms,amount_minor,state)
 VALUES($1,$2,$3,$4,1,'DEFECTIVE','{}',4000,'REFUNDED')`, returnID, manifest, reservation, line)
	exec(`INSERT INTO vendor_refund_requests(return_id,request,requested_by,amount_minor,refunded_minor,reconcile_at)
 VALUES($1,'{}',$2,4000,4000,now()+interval '1 day')`, returnID, seller)
	feedback.Signal = "DUPLICATE_REFUND"
	feedback.Detail = "Already reported the same refund"
	alleged := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	var facts string
	if err := k.RT.Pool.QueryRow(ctx, `SELECT provenance::text FROM provider_feedback WHERE id=$1`, alleged).Scan(&facts); err != nil ||
		!strings.Contains(facts, `"owner_token_reuse_last_day": true`) || !strings.Contains(facts, `"refund_already_recorded": true`) ||
		!strings.Contains(facts, security.SHA256Hex([]byte("SECRET-MOWER-SERIAL"))) || strings.Contains(facts, "SECRET-MOWER-SERIAL") ||
		strings.Contains(facts, "order_price_changed") || strings.Contains(facts, "accepted_stock_unmatched") || strings.Contains(facts, "quote_line_unmatched") || strings.Contains(facts, "supplier_workspace") || strings.Contains(facts, "manifest_sku_mismatch") || strings.Contains(facts, "unverified_collection") {
		t.Fatal("incorrect intake evidence", facts, err)
	}

	// Simulate crossed historical records in a disposable database. The report
	// must be possible even when payment cannot substantiate a public review.
	exec("UPDATE vendor_payment_operations SET quote_ref=$2 WHERE hold_id=$1", hold, ids.New())
	exec(`UPDATE vendor_order_lines SET snapshot=snapshot||'{"subtotal_minor":8000,"quantity":"2"}'::jsonb WHERE id=$1`, line)
	feedback.Signal = "PAYMENT_DIVERSION"
	feedback.Detail = "A different amount and payment were presented"
	crossed := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	var observed bool
	if e = k.RT.Pool.QueryRow(ctx, `SELECT (provenance->'signals') @> '{"unverified_collection":true,"order_price_changed":true,"order_quantity_changed":true}'::jsonb AND NOT (provenance->'signals' ? 'accepted_stock_unmatched')
 FROM provider_feedback WHERE id=$1`, crossed).Scan(&observed); e != nil || !observed {
		t.Fatal("crossed payment and line were not identified", e)
	}
	if e = k.RT.Pool.QueryRow(ctx, `SELECT (provenance->'signals') @> '{"accepted_stock_unmatched":true}'::jsonb AND NOT (provenance->'signals' ? 'unverified_collection')
 FROM provider_feedback WHERE id=$1`, firstReport).Scan(&observed); e != nil || !observed {
		t.Fatal("original shortage evidence changed", e)
	}
	checkVendor("ACTIVE")

	job := ids.New()
	exec(`INSERT INTO artisan_job_requests(id,buyer_ref,service_id,service_version,demand,state,booking_id) VALUES($1,$2,$3,1,'{}','ACCEPTED',$4)`, job, buyer, service, booking)
	exec(`INSERT INTO artisan_job_quotes(id,request_id,revision,worker_id,terms,digest,valid_until)
 VALUES($1,$2,1,$3,'{"total_minor":2000,"scope":"Operator"}',repeat('f',64),now())`, ids.New(), job, owner)
	exec(`UPDATE artisan_service_bookings SET snapshot=snapshot||jsonb_build_object('quote',jsonb_build_object('digest',repeat('f',64),'total_minor',5000,'scope','Changed terms')) WHERE id=$1`, booking)
	feedback.FeedbackInput = domainkit.FeedbackInput{Source: "BOOKING", SourceID: booking, Detail: "Charged above the original estimate", Signal: "INFLATED_QUOTE"}
	inflated := expect(call(buyer, "POST", "/risk/report", feedback), 202)["id"].(string)
	if e = k.RT.Pool.QueryRow(ctx, `SELECT (provenance->'signals') @> '{"quoted_price_changed":true,"quoted_scope_changed":true}'::jsonb AND NOT (provenance->'signals' ? 'quote_unmatched')
 FROM provider_feedback WHERE id=$1`, inflated).Scan(&observed); e != nil || !observed {
		t.Fatal("crossed service quote was not identified", e)
	}
	checkGrant("ACTIVE")
}
