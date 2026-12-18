package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestSolarPackage(t *testing.T) {
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var revoked atomic.Bool
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/v1/financial-attestations" {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			body["state"] = "ATTESTED"
			body["expires_at"] = time.Now().UTC().Add(24 * 8 * time.Hour)
			body["attestation_id"] = ids.New()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
			return
		}
		p := proofs[strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		data := map[string]any{"expires_at": time.Now().UTC().Add(8 * time.Hour), "status": "VERIFIED"}
		for key, val := range p {
			data[key] = val
		}
		if revoked.Load() {
			data["status"] = "REVOKED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer verify.Close()
	var status atomic.Value
	var roles atomic.Int32
	wallet, identity := ids.New(), ids.New()
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && strings.Contains(r.URL.Path, "goods-commitments/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": status.Load()})
			return
		}
		var b map[string]any
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
			t.Error(e)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/wallets/ensure":
			b["wallet_id"] = wallet
			b["identity_id"] = identity
			b["state"] = "ACTIVE"
		case "/internal/v1/beneficiary-authorities":
			if (b["role"] == "VENDOR" && b["max_minor"] == 95.0) || (b["role"] == "ARTISAN" && b["max_minor"] == 198.0) {
				roles.Add(1)
			} else {
				t.Errorf("wrong authority %v", b)
			}
		case "/internal/v1/goods-commitments":
			if b["amount_minor"] != 305.0 || b["labour"].(map[string]any)["service_fee_minor"] != 2.0 {
				t.Errorf("wrong labour amount %v", b)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": status.Load()})
			return
		default:
			t.Errorf("unexpected financial command %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": b})
	}))
	defer payment.Close()
	t.Setenv("VERIFICATION_SERVICE_URL", verify.URL)
	t.Setenv("PAYMENT_SERVICE_URL", payment.URL)
	t.Setenv("ADMIN_SERVICE_URL", payment.URL)

	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		return usecases.New(rt)
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	const category = "vendor/electrical-energy-lighting-security/solar-renewable-energy"
	typ := ids.MustParse("2f0658bf-f175-5dce-8043-91b9d619b44d")
	policy := ids.New()
	exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["MADE_TO_ORDER","READY_STOCK"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
	owner := k.Account("factory@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"VENDOR", "ARTISAN"}})
	if draft.Status != 201 {
		t.Fatal(string(draft.Raw))
	}
	workspace, flow := draft.Data()["workspace_id"], draft.Data()["id"]
	legal, proof, role, c, v := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'VENDOR','ACTIVE')`, role, workspace)
	exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'VENDOR',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
	exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '8 hours')`, c, legal, ids.New(), proof, v)
	exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, category, c)
	proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
	proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": category}}
	product, sku, depot := ids.New(), ids.New(), ids.New()
	exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version) VALUES($1,$2,$3,'PUBLISHED',1) RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT id,1,1,'{}',$4,$5 FROM p`, product, workspace, typ, map[string]any{"title": "Solar power kit", "warranty_terms": "Factory defects", "warranty_days": 30, "warranty_issuer": "Factory", "return_window_days": 14, "currency": "NGN", "attributes": map[string]any{"unit_of_sale": "PIECE"}, "listing_modes": []string{"READY_STOCK", "MADE_TO_ORDER"}, "variants": []any{map[string]any{"id": sku, "price_minor": 100, "label": "A"}}}, owner)
	exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, product, policy, c, ids.New())
	exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'SOLAR',$3)`, workspace, product, sku)
	exec(`INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Depot','NG-LA','Site')`, depot, workspace)

	lot, slot, service := ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand) VALUES($1,$2,$3,$4,'kit','PIECE','VENDOR',5)`, lot, workspace, depot, sku)
	exec(`INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id) VALUES($1,$2,'RECEIVE',5,$3)`, ids.New(), lot, owner)
	{
		const category = "artisan/electrical-energy-mechanical-services/solar-backup-power"
		typ := ids.MustParse("bb171893-6883-5c6a-846c-5ca3b55cd73d")
		policy := ids.New()
		exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id) VALUES($1,$2,1,1,now(),'{"retired":false}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
		role, c, v := ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'ARTISAN','ACTIVE')`, role, workspace)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'ARTISAN',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '8 hours')`, c, legal, ids.New(), proof, v)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'ARTISAN',$3,'ACTIVE',$4)`, role, workspace, category, c)
		proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
		proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "ARTISAN", "category_key": category}}
		payload := map[string]any{"workspace_id": workspace, "service_type_id": typ, "capacity": 1, "service_areas": []string{"NG-LA"}, "price_model": "FIXED", "mode": "BOOKING", "rate_minor": 200, "currency": "NGN", "scope": "Install solar kit", "attributes": map[string]any{"duration_minutes": 50, "property_type": []string{"RESIDENTIAL"}}}
		exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, service, workspace, typ, payload, owner)
		exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, service, policy, c, ids.New())
		exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at) VALUES($1,$2,1,$3,'NG-LA','Africa/Lagos',now()+interval '3 hours',now()+interval '4 hours')`, slot, service, owner)
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post := func(path string, data any) domaintest.Response {
		return k.Actor(owner, "POST", path, ids.New().String(), data)
	}
	market := func(id ids.ID, path string, data any) domaintest.Response {
		method, key := "POST", ids.New().String()
		if data == nil {
			method, key = "GET", ""
		}
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: id}, method, "/vendor-artisan/"+path, key, data)
	}
	create := map[string]any{"workspace_id": workspace, "goods": domainkit.CommerceLine{Product: product, Revision: 1, Variant: sku, Unit: "PIECE", Quantity: "1"}, "service_id": service, "service_version": 1, "name": "Solar kit with installation", "cancellation_terms": "Cancel both before payment. Returns require independent review."}
	pkg := ids.MustParse(expect(post("/combined/packages", create), 201)["id"].(string))
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	budget := "/combined/packages/" + pkg.String() + "/budget"
	costs := map[string]any{"workspace_id": workspace, "version": 1, "currency": "NGN", "approve": true, "goods_cost_minor": 70, "labour_cost_minor": 130}
	expect(post(budget, costs), 403)
	expect(k.ActorSession(owner, session, "POST", budget, ids.New().String(), costs), 200)
	expect(k.ActorSession(owner, session, "POST", budget, ids.New().String(), costs), 409)
	publish := "/combined/packages/" + pkg.String() + "/publish"
	revoked.Store(true)
	expect(post(publish, map[string]int{"version": 1}), 409)
	revoked.Store(false)
	expect(post(publish, map[string]int{"version": 1}), 200)
	buyer := ids.New()
	if r := market(buyer, "combined/packages", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatal(string(r.Raw))
	}
	quote := func(actor ids.ID) domainkit.CommerceHoldRequest {
		in := domainkit.MixedQuoteRequest{MixedSelection: domainkit.MixedSelection{Package: pkg, Version: 1, Slot: slot, Property: "RESIDENTIAL"}, Buyer: actor, Checkout: ids.New()}
		data := expect(market(actor, "combined/checkout", in), 200)
		return domainkit.CommerceHoldRequest{Checkout: in.Checkout, Buyer: actor, Quote: ids.MustParse(data["id"].(string)), Digest: data["digest"].(string)}
	}
	first, second := quote(ids.New()), quote(buyer)
	hold := func(q domainkit.CommerceHoldRequest) domaintest.Response {
		return market(q.Buyer, "commerce/commitments/hold", q)
	}
	expect(hold(first), 200)
	expect(hold(second), 409)
	var held int
	if e := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM vendor_stock_reservations WHERE state='HELD'").Scan(&held); e != nil || held != 1 {
		t.Fatal("failed booking left stock held", held, e)
	}
	expect(market(first.Buyer, "commerce/commitments/cancel", first), 200)
	revoked.Store(true)
	expect(hold(second), 409)
	revoked.Store(false)
	h := ids.MustParse(expect(hold(second), 200)["id"].(string))
	path := "combined/transactions/" + second.Checkout.String()
	expect(market(first.Buyer, path, nil), 404)
	booking := ids.MustParse(expect(market(buyer, path, nil), 200)["booking_id"].(string))
	var digest string
	if e := k.RT.Pool.QueryRow(ctx, "SELECT digest FROM artisan_service_bookings WHERE id=$1", booking).Scan(&digest); e != nil {
		t.Fatal(e)
	}
	expect(market(buyer, "bookings/"+booking.String()+"/accept", map[string]any{"buyer_ref": buyer, "version": 1, "digest": digest}), 409)
	window := ids.MustParse(expect(post("/vendor/pickup-windows", map[string]any{"warehouse_id": depot, "public_point": "Customer gate", "starts_at": time.Now().UTC().Add(time.Hour), "ends_at": time.Now().UTC().Add(2 * time.Hour), "capacity": 1}), 201)["id"].(string))
	expect(market(buyer, "commerce/commitments/pickup", domainkit.PickupRequest{CommerceHoldRequest: second, Windows: []ids.ID{window}}), 200)
	expiry := time.Now().UTC().Truncate(time.Microsecond).Add(5 * time.Minute)
	submit := domainkit.SellerOrderRequest{CommerceHoldRequest: second, Acceptance: ids.New(), Terms: strings.Repeat("a", 64), Expires: expiry, Policy: ids.New(), Version: "fixture", Lines: []domainkit.CommerceAmount{{Variant: sku, Goods: 100, Tax: 1, Fee: 5}}}
	expect(market(buyer, "commerce/commitments/orders", submit), 409)
	submit.Labour = &domainkit.MixedCharge{Booking: booking, Amount: 200, Tax: 4, Fee: 2}
	result := expect(market(buyer, "commerce/commitments/orders", submit), 200)
	order := result["orders"].([]any)[0].(map[string]any)["id"].(string)
	root := "/vendor/orders/" + order
	expect(post(root+"/confirm", map[string]int{"version": 1}), 200)
	expect(post(root+"/earnings", map[string]int{"version": 2}), 200)
	if roles.Load() != 2 {
		t.Fatal("missing earnings authority")
	}
	auth := domainkit.GoodsAuthorization{CommerceHoldRequest: second, Acceptance: submit.Acceptance, Terms: submit.Terms, Amount: 101}
	expect(market(buyer, "commerce/commitments/authorize", auth), 409)
	auth.Amount = 305
	paymentStatus := domainkit.GoodsStatus{Quote: submit.Acceptance, Business: "commerce:" + second.Checkout.String(), Digest: submit.Terms, Amount: 305, Currency: "NGN", Expires: expiry, Hold: &h, State: "READY"}
	status.Store(paymentStatus)
	expect(market(buyer, "commerce/commitments/authorize", auth), 200)
	expect(market(buyer, "commerce/commitments/cancel", second), 409)
	intent, allocation := ids.New(), ids.New()
	paymentStatus.Intent = &intent
	paymentStatus.Allocation = &allocation
	paymentStatus.State = "VERIFIED_SUCCESS"
	status.Store(paymentStatus)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if v := expect(market(buyer, path, nil), 200); v["order_state"] != "PAID" || v["booking_state"] != "CONFIRMED" || v["allocation_id"] != allocation.String() || v["visit_state"] == "COMPLETED" {
		t.Fatal("incorrect mixed state", v)
	}
	for view, amount := range map[string]float64{"ALL": 305, "VENDOR": 101, "ARTISAN": 204} {
		data := expect(k.Actor(owner, "GET", "/dashboard?workspace_id="+workspace.(string)+"&view="+view, "", nil), 200)
		metrics := data["metrics"].(map[string]any)
		if view == "ALL" {
			combined := metrics["combined"].(map[string]any)
			if combined["approved_cost_minor"] != 200.0 || combined["recorded_variance_minor"] != nil {
				t.Fatal(combined)
			}
		}
		money := metrics["financial"].(map[string]any)
		if money["gross_minor"] != amount || money["transactions"] != 1.0 || view == "ALL" && money["net_minor"] != 293.0 {
			t.Fatalf("%s metrics %v", view, metrics)
		}
	}
	var attributed int64
	if e := k.RT.Pool.QueryRow(ctx, `SELECT sum(verified_minor) FROM provider_commercial_sources WHERE source_id IN ($1,$2) AND source IN ('SERVICE','GOODS')`, booking, order).Scan(&attributed); e != nil || attributed != 305 {
		t.Fatal("mixed attribution", attributed, e)
	}
	expect(market(buyer, "bookings/"+booking.String()+"/cancel", map[string]any{"buyer_ref": buyer, "version": 2, "digest": digest}), 409)

	// Isolate cost attribution. Visit acceptance itself is exercised by the
	// real-process installer journey.
	exec("UPDATE artisan_service_bookings SET visit_state='COMPLETED' WHERE id=$1", booking)
	manage := func(path string, data any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", path, ids.New().String(), data)
	}
	for _, component := range []struct {
		source, role, category string
		id                     any
		price, cost            int
	}{
		{"GOODS", "VENDOR", "MATERIALS", order, 101, 80},
		{"SERVICE", "ARTISAN", "LABOUR", booking, 204, 135},
	} {
		draft := expect(manage("/finance/invoices", map[string]any{"workspace_id": workspace, "source": component.source, "source_id": component.id, "due_at": time.Now().UTC().Add(time.Hour)}), 201)
		invoice := draft["id"].(string)
		expect(manage("/finance/invoices/"+invoice+"/issue", map[string]int{"version": 1, "amount_minor": component.price}), 200)
		exp := map[string]any{"workspace_id": workspace, "invoice_id": invoice, "role": component.role, "category": component.category, "reference": "SOLAR-" + component.role, "detail": "Purchase and installation cost", "amount_minor": component.cost, "currency": "NGN", "occurred_at": time.Now().UTC()}
		expect(manage("/finance/expenses", exp), 201)
		expect(manage("/finance/expenses", exp), 409)
		data := expect(k.Actor(owner, "GET", "/combined/analytics?workspace_id="+workspace.(string), "", nil), 200)
		metrics := data["metrics"].(map[string]any)
		mixed := metrics["combined"].(map[string]any)
		if component.role == "VENDOR" {
			if mixed["comparable_packages"] != 0.0 || mixed["recorded_cost_minor"] != nil || mixed["recorded_variance_minor"] != nil {
				t.Fatal("incomplete budget comparison", mixed)
			}
			continue
		}
		if mixed["comparable_packages"] != 1.0 || mixed["recorded_cost_minor"] != 215.0 || mixed["recorded_variance_minor"] != 15.0 || metrics["financial"].(map[string]any)["margin_on_recorded_costs_minor"] != 78.0 {
			t.Fatal("package cost comparison", mixed, metrics["financial"])
		}
	}
}
