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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestManufacturing(t *testing.T) { exerciseManufacturing(t, false, false) }

func TestManufacturingVariations(t *testing.T) { exerciseManufacturing(t, true, false) }

func TestManufacturingReturnRefund(t *testing.T) { exerciseManufacturing(t, false, true) }
func exerciseManufacturing(t *testing.T, variations, returned bool) {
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
			body["expires_at"] = time.Now().UTC().Add(24 * time.Hour)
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
	var backing, firstInstallment atomic.Value
	var reviews, decision atomic.Int32
	var reviewed atomic.Value
	var receipts sync.Map
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		reply := func(d any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": d}) }
		if strings.HasPrefix(r.URL.Path, "/internal/v1/manufacturing-backing/") {
			if d, ok := firstInstallment.Load().(domainkit.ManufacturingBacking); ok && strings.HasSuffix(r.URL.Path, d.Quote.String()) {
				reply(d)
				return
			}
			reply(backing.Load())
			return
		}
		if r.URL.Path == "/internal/v1/cases/by-source" {
			var c map[string]any
			raw := reviewed.Load()
			if returned {
				raw, _ = receipts.Load(r.URL.Query().Get("reference"))
			}
			if raw == nil {
				t.Error("wrong review lookup")
				http.NotFound(w, r)
				return
			}
			if e := json.Unmarshal(raw.([]byte), &c); e != nil {
				t.Error(e)
				return
			}
			if r.Method != "GET" || r.URL.Query().Get("reference") != c["source_reference"] || r.URL.Query().Get("kind") != "FINANCIAL_REMEDY" {
				t.Error("wrong source binding")
			}
			proposed := ids.New()
			c["source_service"], c["state"], c["outcome"] = string(platform.ArtisanService), "DECIDED", "APPROVED"
			c["proposed_by"], c["decided_by"] = proposed, ids.New()
			switch decision.Load() {
			case 0:
				c["state"] = "OPEN"
			case 1:
				c["decided_by"] = proposed
			case 2:
				c["attributes"].(map[string]any)["digest"] = strings.Repeat("0", 64)
			case 3:
				c["attributes"].(map[string]any)["allocation_id"] = ids.New()
			case 4:
				c["amount_minor"] = 50000
			}
			reply(c)
			return
		}
		var b map[string]any
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
			t.Error(e)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/cases":
			if (b["amount_minor"] != 51000.0 && (!returned || b["amount_minor"] != 190000.0)) || b["kind"] != "FINANCIAL_REMEDY" || b["source_reference"] != r.Header.Get("Idempotency-Key") {
				t.Errorf("remedy %v", b)
			}
			b["id"] = ids.New()
			encoded, _ := json.Marshal(b)
			if returned {
				if strings.Contains(string(encoded), "CABINET-910") || strings.Contains(string(encoded), "Outer panel") || !strings.HasPrefix(b["source_reference"].(string), "manufacturing-return:") {
					t.Error("invalid reviewed evidence", b)
				}
				if _, duplicate := receipts.LoadOrStore(b["source_reference"], encoded); duplicate {
					t.Error("duplicate approval")
				}
			} else {
				reviewed.Store(encoded)
			}
			reviews.Add(1)
		case "/internal/v1/wallets/ensure":
			b["wallet_id"] = ids.New()
			b["identity_id"] = ids.New()
			b["state"] = "ACTIVE"
		case "/internal/v1/beneficiary-authorities":
			if (b["max_minor"] != 50000.0 && b["max_minor"] != 190000.0) || b["components"].([]any)[0] != "MANUFACTURING" {
				t.Errorf("invalid authority %v", b)
			}
		default:
			t.Errorf("unexpected payment operation %s", r.URL.Path)
		}
		reply(b)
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
	const category = "vendor/furniture-home-accessories-interior-living/furniture"
	typ := ids.MustParse("c0570dc0-aa38-5a05-88de-ed21cf3d4873")
	policy := ids.New()
	exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["MADE_TO_ORDER","READY_STOCK"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
	owner := k.Account("factory@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"VENDOR"}})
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
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '1 hour')`, c, legal, ids.New(), proof, v)
	exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, category, c)
	proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
	proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": category}}
	product, sku, depot := ids.New(), ids.New(), ids.New()
	exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version) VALUES($1,$2,$3,'PUBLISHED',1) RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT id,1,1,'{}',$4,$5 FROM p`, product, workspace, typ, map[string]any{"title": "Cabinet", "warranty_terms": "Factory defects", "warranty_days": 30, "warranty_issuer": "Factory", "return_window_days": 14, "return_terms": "Fitted returns require review", "currency": "NGN", "attributes": map[string]any{"unit_of_sale": "PIECE"}, "listing_modes": []string{"READY_STOCK", "MADE_TO_ORDER"}, "variants": []any{map[string]any{"id": sku, "price_minor": 100, "label": "A"}}}, owner)
	exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, product, policy, c, ids.New())
	exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'CABINET',$3)`, workspace, product, sku)
	exec(`INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Depot','NG-LA','Site')`, depot, workspace)

	exec(`UPDATE provider_role_applications SET details='{"merchant_models":["MANUFACTURER"]}' WHERE flow_id=$1`, flow)
	raw, lot, buyer := ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'SHEETS',$3)`, workspace, product, raw)
	exec(`INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand)
 VALUES($1,$2,$3,$4,'plywood','M2','VENDOR',5)`, lot, workspace, depot, raw)
	exec(`INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id) VALUES($1,$2,'RECEIVE',5,$3)`, ids.New(), lot, owner)
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	service, slot := ids.New(), ids.New()
	{
		owner := k.Account("independent-installer@example.test")
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
		draft := expect(k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"ARTISAN"}}), 201)
		workspace, flow := draft["workspace_id"], draft["id"]
		const category = "artisan/building-construction-trades/carpentry-joinery"
		typ := ids.MustParse("5d82337a-c20f-503e-8a03-10d0f2747a3d")
		policy := ids.New()
		exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id) VALUES($1,$2,1,1,now(),'{"retired":false}',repeat('d',64),$3,$4)`, policy, typ, ids.New(), ids.New())
		legal, proof := ids.New(), ids.New()
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids) VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		role, c, v := ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'ARTISAN','ACTIVE')`, role, workspace)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'ARTISAN',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '8 hours')`, c, legal, ids.New(), proof, v)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'ARTISAN',$3,'ACTIVE',$4)`, role, workspace, category, c)
		proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
		proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "ARTISAN", "category_key": category}}
		payload := map[string]any{"workspace_id": workspace, "service_type_id": typ, "capacity": 1, "service_areas": []string{"NG-LA"}, "price_model": "FIXED", "mode": "BOOKING", "rate_minor": 200, "currency": "NGN", "scope": "Install fitted cabinet", "attributes": map[string]any{"duration_minutes": 50, "property_type": []string{"RESIDENTIAL"}}}
		exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, service, workspace, typ, payload, owner)
		exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('e',64),$4,'KEEP')`, service, policy, c, ids.New())
		exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at) VALUES($1,$2,1,$3,'NG-LA','Africa/Lagos',now()+interval '3 hours',now()+interval '4 hours')`, slot, service, owner)
	}
	post := func(path string, body any) domaintest.Response {
		return k.Actor(owner, "POST", "/vendor"+path, ids.New().String(), body)
	}
	request := func(customer ids.ID, path string, body any) domaintest.Response {
		method, key := "POST", ids.New().String()
		if body == nil {
			method, key = "GET", ""
		}
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: customer}, method, "/vendor-artisan/custom-orders"+path, key, body)
	}
	brief := map[string]any{"product_id": product, "product_version": 1, "sku_id": sku, "quantity": "1", "unit": "PIECE", "brief": "Fitted cabinet"}
	order := expect(request(buyer, "", brief), 201)["id"].(string)
	root := "/custom-orders/" + order
	prod := "/production-orders/" + order
	act := func(op string, body any) domaintest.Response { return request(buyer, "/"+order+"/"+op, body) }
	expect(request(ids.New(), "/"+order, nil), 404)
	expect(k.Actor(k.Account("other@example.test"), "GET", "/vendor"+root, "", nil), 404)
	design := map[string]any{"version": 1, "width_mm": 1600, "height_mm": 1000, "depth_mm": 660, "material": "oak", "finish": "satin", "sample_reference": "OAK-02", "design": "double door cabinet with a drawer"}
	digest := expect(post(root+"/specifications", design), 200)["digest"]
	quote := map[string]any{"version": 2, "design_digest": digest, "total_minor": 240000, "deposit_minor": 50000, "currency": "NGN", "lead_days": 2, "terms": "No installation included", "valid_until": time.Now().UTC().Add(time.Hour)}
	expect(post(root+"/quote", quote), 409)
	expect(act("approve-design", map[string]any{"version": 2, "digest": digest}), 200)
	quote["version"] = 3
	old := expect(post(root+"/quote", quote), 200)["digest"]
	design["width_mm"] = 1500
	design["version"] = 4
	updated := expect(post(root+"/changes", design), 200)["digest"]
	expect(act("accept", map[string]any{"version": 5, "digest": old}), 409)
	expect(act("approve-design", map[string]any{"version": 5, "digest": digest}), 409)
	expect(act("approve-design", map[string]any{"version": 5, "digest": updated}), 200)
	quote["version"] = 6
	expect(post(root+"/quote", quote), 409)
	quote["design_digest"] = updated
	current := expect(post(root+"/quote", quote), 200)["digest"]
	expect(act("accept", map[string]any{"version": 7, "digest": old}), 409)
	expect(act("accept", map[string]any{"version": 7, "digest": current}), 200)
	expect(post(root+"/earnings", map[string]int{"version": 8}), 200)
	initial := domainkit.ManufacturingConsent{Version: 9, Amount: 51000, Deposit: 50000, Agreement: current.(string), Terms: strings.Repeat("e", 64), Authorize: true}
	expect(act("authorize-deposit", initial), 200)
	initialIntent, initialAllocation := ids.New(), ids.New()
	firstFee, finalFee := int64(1000), int64(3800)
	firstInstallment.Store(domainkit.ManufacturingBacking{Order: ids.MustParse(order), Quote: ids.MustParse(order), Buyer: buyer, Agreement: initial.Agreement, Terms: initial.Terms, Amount: initial.Amount, Deposit: initial.Deposit, Currency: "NGN", Intent: &initialIntent, Allocation: &initialAllocation, Fee: &firstFee, Funded: true, State: "VERIFIED_SUCCESS", Protected: true})
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	line := map[string]any{"lot_id": lot, "unit": "M2", "quantity": "4.5", "cost_minor": 900}
	plan := map[string]any{"order_id": order, "version": 11, "warehouse_id": depot, "batch": "cabinets-05", "starts_at": time.Now().UTC().Add(-time.Minute), "due_at": time.Now().UTC().Add(2 * time.Hour), "materials": []any{line}, "route": []string{"Cut panels", "Assemble"}}
	revoked.Store(true)
	expect(post("/production-orders", plan), 409)
	revoked.Store(false)
	expect(post("/production-orders", plan), 200)
	var hold string
	if err = k.RT.Pool.QueryRow(ctx, "SELECT reservation_id::text FROM vendor_production_materials WHERE order_id=$1", order).Scan(&hold); err != nil {
		t.Fatal(err)
	}
	expect(post("/reservations/"+hold+"/release", nil), 404)
	second := expect(post("/custom-orders", brief), 201)["id"].(string)
	plan["order_id"] = second
	plan["version"] = 1
	plan["batch"] = "second"
	expect(post("/production-orders", plan), 409)
	consume := map[string]any{"version": 12, "waste_by_lot": map[string]string{lot.String(): "0.25"}}
	expect(post(prod+"/consume", consume), 200)
	consume["version"] = 13
	expect(post(prod+"/consume", consume), 409)
	step := map[string]any{"version": 13, "step": 2, "labour_cost_minor": 500, "equipment_cost_minor": 50, "operator": "Operator One", "equipment": "Panel saw", "note": "Cut materials"}
	expect(post(prod+"/steps", step), 409)
	step["step"] = 1
	if variations {
		detail := func() map[string]any { return expect(request(buyer, "/"+order, nil), 200) }
		original := detail()
		deadline := time.Now().UTC().Truncate(time.Second).Add(36 * time.Hour)
		proposal := map[string]any{"version": 13, "specification_digest": digest, "finish": "brushed", "sample_reference": "OAK-03", "reason": "Alternative finish requested", "due_at": deadline, "valid_until": time.Now().UTC().Add(time.Hour)}
		propose := func(status int) any { return expect(post(root+"/variations", proposal), status)["digest"] }
		propose(409)
		proposal["specification_digest"] = updated
		proposal["total_minor"] = 1
		propose(400)
		delete(proposal, "total_minor")
		first := propose(200)
		proposal["version"] = 14
		propose(409)
		step["version"] = 14
		expect(post(prod+"/steps", step), 409)
		view := detail()
		if view["specification_digest"] != updated || view["finish"] != "satin" || view["pending_variation"].(map[string]any)["digest"] != first || view["due_at"] != original["due_at"] {
			t.Fatal("unapproved change became effective")
		}
		choice := map[string]any{"version": 14, "digest": first}
		decide := func(want int) { expect(act("decide-variation", choice), want) }
		decide(400)
		choice["accept"] = true
		expect(request(ids.New(), "/"+order+"/decide-variation", choice), 404)
		choice["digest"] = updated
		decide(409)
		choice["digest"] = first
		revoked.Store(true)
		decide(409)
		revoked.Store(false)
		backing := firstInstallment.Load().(domainkit.ManufacturingBacking)
		backing.Protected = false
		backing.Reversed = true
		firstInstallment.Store(backing)
		decide(409)
		choice["accept"] = false
		revoked.Store(true)
		decide(200)
		revoked.Store(false)
		view = detail()
		if view["specification_digest"] != updated || view["pending_variation"] != nil || view["due_at"] != original["due_at"] {
			t.Fatal("rejection changed approved terms")
		}
		step["version"] = 15
		expect(post(prod+"/steps", step), 409)
		backing.Protected = true
		backing.Reversed = false
		firstInstallment.Store(backing)
		proposal["version"] = 15
		accepted := propose(200)
		choice["version"] = 16
		choice["accept"] = true
		decide(409)
		choice["digest"] = accepted
		decide(200)
		decide(409)
		view = detail()
		due, err := time.Parse(time.RFC3339Nano, view["due_at"].(string))
		if err != nil || !due.Equal(deadline) || view["finish"] != "brushed" || view["specification_digest"] != accepted || view["sample_reference"] != "OAK-03" || view["pending_variation"] != nil || view["advance"].(map[string]any)["agreement_digest"] != current {
			t.Fatalf("variation lost approved terms %v", view)
		}
		proposal["version"] = 17
		proposal["finish"] = "matte"
		propose(409)
		proposal["specification_digest"] = accepted
		choice["digest"] = propose(200)
		choice["version"] = 18
		exec("UPDATE vendor_production_orders SET variation_until=now()-interval '1 second' WHERE order_id=$1", order)
		decide(409)
		for range 2 {
			if err := k.App.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
		}
		view = detail()
		if view["version"] != float64(19) || view["pending_variation"] != nil || view["specification_digest"] != accepted || view["finish"] != "brushed" || view["history"].([]any)[len(view["history"].([]any))-1].(map[string]any)["action"] != "variation-expired" {
			t.Fatal("expired proposal altered approved terms or expired twice")
		}
		consume["version"] = 19
		expect(post(prod+"/consume", consume), 409)
		step["version"] = 19
		expect(post(prod+"/steps", step), 200)
		return
	}
	expect(post(prod+"/steps", step), 200)
	step["version"] = 14
	step["step"] = 2
	expect(post(prod+"/steps", step), 200)
	qc := map[string]any{"version": 15, "outcome": "REJECT", "report": "Rough edges"}
	expect(post(prod+"/quality-check", qc), 200)
	finish := map[string]any{"version": 16, "reason": "Factory finish"}
	expect(post(prod+"/complete", finish), 409)
	step["version"] = 16
	step["note"] = "Sand rough edges"
	expect(post(prod+"/steps", step), 200)
	qc["version"] = 17
	qc["outcome"] = "PASS"
	qc["report"] = "Edges smooth"
	expect(post(prod+"/quality-check", qc), 200)
	finish["version"] = 18
	expect(post(prod+"/complete", finish), 409)
	view := request(buyer, "/"+order, nil)
	d := expect(view, 200)
	for _, secret := range []string{"Operator One", "labour_cost_minor", "allocations", "workspace_id", "plywood", "Panel saw", lot.String()} {
		if strings.Contains(string(view.Raw), secret) {
			t.Fatalf("buyer saw %s", secret)
		}
	}
	expect(act("inspect", map[string]any{"version": 18, "digest": d["digest"]}), 200)
	finish["version"] = 19
	finish["serial"] = " A"
	expect(post(prod+"/complete", finish), 400)
	finish["serial"] = "CABINET-910"
	responses := make(chan domaintest.Response, 10)
	for range 10 {
		go func() { responses <- post(prod+"/complete", finish) }()
	}
	won := 0
	for range 10 {
		r := <-responses
		if r.Status == 200 {
			won++
		} else {
			expect(r, 409)
		}
	}
	if won != 1 {
		t.Fatalf("finished %d times", won)
	}
	var output string
	var cost int
	if err = k.RT.Pool.QueryRow(ctx, "SELECT l.id::text,g.total_cost_minor FROM vendor_production_receipts g JOIN vendor_stock_lots l ON l.id=g.lot_id WHERE g.order_id=$1 AND l.owner_ref='CUSTOMER' AND l.on_hand=1 AND l.serial='CABINET-910' AND l.serial_origin AND l.unit_cost_minor=2550 AND l.cost_currency='NGN'", order).Scan(&output, &cost); err != nil || cost != 2550 {
		t.Fatalf("receipt cost %d: %v", cost, err)
	}
	if r := request(buyer, "/"+order, nil); strings.Contains(string(r.Raw), "CABINET-910") || strings.Contains(string(r.Raw), "unit_cost_minor") {
		t.Fatal("private production receipt disclosed before dispatch")
	}
	dispatch := map[string]any{"version": 20, "tracking_reference": "ship-42", "valid_until": time.Now().UTC().Add(time.Hour), "code": "0e10e01100aaa777"}
	expect(post(root+"/dispatch", dispatch), 409)
	expect(post(root+"/earnings", map[string]int{"version": 20}), 200)
	balanceOrder := expect(request(buyer, "/"+order, nil), 200)
	paymentID := ids.MustParse(balanceOrder["payment_id"].(string))
	if paymentID.String() == order {
		t.Fatal("balance must have a separate authority")
	}
	pay := domainkit.ManufacturingConsent{Version: 21, Amount: 190000, Deposit: 190000, Agreement: current.(string), Terms: strings.Repeat("a", 64), Authorize: true}
	expect(act("authorize-deposit", pay), 409)
	expect(act("authorize-balance", pay), 200)
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	invoice := expect(k.Actor(owner, "POST", "/finance/invoices", ids.New().String(), map[string]any{"workspace_id": workspace, "source": "MANUFACTURING", "source_id": order, "due_at": time.Now().UTC().Add(time.Hour)}), 201)["id"].(string)
	bill := "/finance/invoices/" + invoice
	expect(k.ActorSession(owner, session, "POST", bill+"/issue", ids.New().String(), map[string]int{"version": 1, "amount_minor": 241000}), 200)
	if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["state"] != "PARTIAL" || v["outstanding_minor"] != 190000.0 || v["inventory_cost_minor"] != 2550.0 {
		t.Fatal("partial collection", v)
	}
	phases := expect(k.Actor(owner, "GET", bill, "", nil), 200)["schedule"].(map[string]any)["milestones"].([]any)
	if len(phases) != 2 || phases[0].(map[string]any)["phase"] != "DEPOSIT" || phases[0].(map[string]any)["principal_minor"] != 50000.0 || phases[1].(map[string]any)["payment_id"] != paymentID.String() || phases[1].(map[string]any)["amount_minor"] != 190000.0 {
		t.Fatal("incorrect manufacturing milestone invoice", phases)
	}
	// Even if the deposit refresh is due, it cannot pay the outstanding balance.
	exec("UPDATE vendor_factory_advances SET next_check=now() WHERE payment_id=$1", order)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["state"] != "PARTIAL" {
		t.Fatal("deposit paid the balance", v)
	}
	exec("UPDATE vendor_factory_advances SET next_check=now() WHERE payment_id=$1", paymentID)
	advance, share := ids.New(), ids.New()
	paid := domainkit.ManufacturingBacking{Order: ids.MustParse(order), Quote: paymentID, Buyer: buyer, Agreement: pay.Agreement, Terms: pay.Terms, Amount: pay.Amount, Deposit: pay.Deposit, Currency: "NGN", Intent: &advance, Allocation: &share, Fee: &finalFee, Funded: true, State: "VERIFIED_SUCCESS", Protected: true}
	backing.Store(paid)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["state"] != "COLLECTED" || v["outstanding_minor"] != 0.0 || v["fee_minor"] != 4800.0 {
		t.Fatal("balance collection", v)
	}
	dispatch["version"] = 23
	paid.Protected = false
	paid.Reversed = true
	backing.Store(paid)
	checkFunding := func(want string) {
		t.Helper()
		exec("UPDATE vendor_factory_advances SET next_check=now() WHERE payment_id=$1", paymentID)
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["state"] != want {
			t.Fatal("stale payment basis", v)
		}
	}
	checkFunding("REVIEW")
	expect(post(root+"/dispatch", dispatch), 409)
	paid.Protected = true
	paid.Reversed = false
	backing.Store(paid)
	checkFunding("COLLECTED")
	expect(post(root+"/dispatch", dispatch), 200)
	if r := request(buyer, "/"+order, nil); !strings.Contains(string(r.Raw), "CABINET-910") || !strings.Contains(string(r.Raw), "cabinets-05") || strings.Contains(string(r.Raw), "unit_cost_minor") {
		t.Fatal("wrong customer serial or leaked cost", string(r.Raw))
	}
	expect(act("receive", map[string]any{"version": 24, "code": "4444444444444444"}), 409)
	expect(act("receive", map[string]any{"version": 24, "code": dispatch["code"]}), 200)
	expect(act("receive", map[string]any{"version": 25, "code": dispatch["code"]}), 409)
	if r := request(buyer, "/"+order, nil); strings.Contains(string(r.Raw), dispatch["code"].(string)) {
		t.Fatal("handover code disclosed")
	}
	expect(act("installation", map[string]any{"version": 25, "booking_id": ids.New()}), 404)
	expect(act("claim", map[string]any{"version": 25, "reason": "Latch does not close"}), 200)
	expect(post(root+"/remedy", map[string]any{"version": 26, "reason": "Replacement latch"}), 200)
	expect(act("dispute", map[string]any{"version": 27, "reason": "Wrong latch supplied"}), 200)
	expect(post(root+"/remedy", map[string]any{"version": 28, "reason": "Matching latch installed"}), 200)
	expect(act("resolve", map[string]any{"version": 29, "reason": "Repair accepted"}), 200)
	// A separate installer and an explicit, confirmed appointment are required.
	{
		book := func(path string, in domainkit.BookingInput) domaintest.Response {
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+path, ids.New().String(), domainkit.BuyerBooking{BookingInput: in, Buyer: buyer})
		}
		exec("INSERT INTO provider_metric_projections(workspace_id,next_build) SELECT workspace_id,now()+interval '1 hour' FROM artisan_services WHERE id=$1 ON CONFLICT DO NOTHING", service)
		held := expect(book("hold", domainkit.BookingInput{Service: service, Revision: 1, Slot: slot, Property: "RESIDENTIAL"}), 200)
		booking := held["id"].(string)
		var invalidated bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_metric_invalidations i JOIN outbox_events e USING(event_id)
 JOIN artisan_services s ON s.id=$1 AND s.workspace_id=i.workspace_id WHERE e.aggregate_id=$2 AND e.event_type='artisan.booking.changed.v1')`, service, booking).Scan(&invalidated); e != nil || !invalidated {
			t.Fatalf("missing booking invalidation: %v", e)
		}
		install := map[string]any{"version": 30, "booking_id": booking}
		expect(act("installation", install), 404)
		expect(book(booking+"/accept", domainkit.BookingInput{Version: 1, Digest: held["digest"].(string)}), 200)
		revoked.Store(true)
		expect(act("installation", install), 409)
		revoked.Store(false)
		expect(request(ids.New(), "/"+order+"/installation", install), 404)
		expect(act("installation", install), 200)
		install["version"] = 31
		expect(act("installation", install), 409)
	}
	// Even a delivered cabinet still carries a return or warranty obligation.
	assertObligation := func() {
		var n int
		if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM provider_open_commitments WHERE workspace_id=$1 AND role='VENDOR' AND kind='MANUFACTURING' AND resource_id=$2", workspace, order).Scan(&n); err != nil || n != 1 {
			t.Fatalf("want exactly one open manufacturing obligation, got %d: %v", n, err)
		}
	}
	assertObligation()
	for index, window := range []string{"IN_WINDOW", "ELAPSED_REVIEW"} {
		ver := 31 + index*3
		filing := map[string]any{"version": ver, "reason": "Outer panel was damaged"}
		expect(request(ids.New(), "/"+order+"/return", filing), 404)
		clock := k.RT.Now
		if index == 1 {
			k.RT.Now = func() time.Time { return clock().Add(15 * 24 * time.Hour) }
		}
		result := act("return", filing)
		k.RT.Now = clock
		if d := expect(result, 200); d["state"] != "WARRANTY_CLAIM" {
			t.Fatalf("return not routed for review %v", d)
		}
		expect(act("return", filing), 409)
		assertObligation()
		review := expect(request(buyer, "/"+order, nil), 200)
		history := review["history"].([]any)
		record := history[len(history)-1].(map[string]any)["snapshot"].(map[string]any)
		if record["window"] != window || record["serial"] != "CABINET-910" || record["batch"] != "cabinets-05" || record["return_terms"] != "Fitted returns require review" || record["return_until"] != review["delivery"].(map[string]any)["return_until"] || review["advance"].(map[string]any)["refunded_minor"] != 0.0 {
			t.Fatalf("incorrect return policy evidence or refund %v", record)
		}
		if returned {
			path := "/vendor" + root + "/return-refund"
			receipt := map[string]any{"version": ver + 1, "reason": "Matched cabinet held separately", "quantity": "1", "serial": "CABINET-910", "batch": "cabinets-05", "digest": review["digest"]}
			accept := func(key string, status int) map[string]any {
				t.Helper()
				return expect(k.ActorSession(owner, session, "POST", path, key, receipt), status)
			}
			expect(k.Actor(owner, "POST", path, ids.New().String(), receipt), 403)
			expect(k.Actor(k.Account("other-warehouse@example.test"), "POST", path, ids.New().String(), receipt), 404)
			for field, wrong := range map[string]any{"serial": "CABINET-911", "batch": "cabinets-06", "quantity": "2", "digest": strings.Repeat("3", 64)} {
				original := receipt[field]
				receipt[field] = wrong
				accept(ids.New().String(), 409)
				receipt[field] = original
			}
			// Loss of selling eligibility must not disable aftercare.
			revoked.Store(true)
			key := ids.New().String()
			accepted := accept(key, 200)
			if accepted["state"] != "REFUND_PENDING" || accept(key, 200)["digest"] != accepted["digest"] {
				t.Fatal("unstable receipt")
			}
			accept(ids.New().String(), 409)
			refresh := func(state string) []any {
				t.Helper()
				exec("UPDATE vendor_factory_advances SET next_check=now() WHERE order_id=$1", order)
				if err := k.App.Sweep(ctx); err != nil {
					t.Fatal(err)
				}
				res := request(buyer, "/"+order, nil)
				d := expect(res, 200)
				if d["state"] != state || strings.Contains(string(res.Raw), "allocation_id") || strings.Contains(string(res.Raw), "return_case_id") {
					t.Fatal("wrong state or leaked financial authority", d["state"], state)
				}
				r := d["return_refund"].(map[string]any)
				if r["amount_minor"] != 241000.0 || len(r["installments"].([]any)) != 2 {
					t.Fatal("incorrect gross refund", r)
				}
				return r["installments"].([]any)
			}
			refresh("REFUND_PENDING")
			if reviews.Load() != 2 {
				t.Fatal("expected independent reviews", reviews.Load())
			}
			repay := func(b domainkit.ManufacturingBacking) domainkit.ManufacturingBacking {
				raw, ok := receipts.Load("manufacturing-return:" + b.Quote.String())
				if !ok {
					t.Fatal("missing decision")
				}
				var c struct{ ID ids.ID }
				if err := json.Unmarshal(raw.([]byte), &c); err != nil {
					t.Fatal(err)
				}
				b.ReturnCase = &c.ID
				b.ReturnDigest = accepted["digest"].(string)
				b.ReturnOutcome = "APPROVED"
				b.Refunded, b.ReturnRefunded = b.Amount, b.Amount
				b.Protected = false
				return b
			}
			initial := repay(firstInstallment.Load().(domainkit.ManufacturingBacking))
			paid = repay(paid)
			firstInstallment.Store(initial)
			backing.Store(paid)
			decision.Store(1)
			refresh("REFUND_PENDING")
			assertObligation()
			decision.Store(5)
			partial := paid
			partial.ReturnRefunded = 0
			backing.Store(partial)
			refresh("REFUND_PENDING")
			partial.ReturnCase = initial.ReturnCase
			partial.ReturnRefunded = partial.Amount
			backing.Store(partial)
			refresh("REFUND_PENDING")
			partial = paid
			partial.Refunded--
			partial.ReturnRefunded--
			backing.Store(partial)
			refresh("REFUND_PENDING")
			assertObligation()
			backing.Store(paid)
			details := refresh("RETURNED")
			for _, row := range details {
				entry := row.(map[string]any)
				if entry["decision"] != "APPROVED" || entry["amount_minor"] != entry["refunded_minor"] {
					t.Fatal("incomplete refund", entry)
				}
			}
			var cleared bool
			if err := k.RT.Pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM provider_open_commitments WHERE resource_id=$1 AND kind='MANUFACTURING')
 AND EXISTS(SELECT FROM vendor_factory_returns r JOIN vendor_stock_lots l ON l.id=r.lot_id WHERE order_id=$1 AND l.owner_ref='CUSTOMER' AND l.on_hand=0 AND l.serial='CABINET-910')`, order).Scan(&cleared); err != nil || !cleared {
				t.Fatal("return clearance or custody", err)
			}
			if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["refunded_minor"] != 241000.0 {
				t.Fatal("invoice missing refunds", v)
			}
			expect(k.ActorSession(owner, session, "POST", bill+"/credit-note", ids.New().String(), map[string]any{"version": 2, "reference": "CAB-910-RETURN", "amount_minor": 241000, "tax_minor": 1000, "reason": "Credit returned cabinet"}), 200)
			if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["state"] != "CREDITED" || v["outstanding_minor"] != 0.0 {
				t.Fatal("unreconciled credit", v)
			}
			initial.Refunded, initial.ReturnRefunded = 0, 0
			initial.Reversed = true
			firstInstallment.Store(initial)
			refresh("RETURN_REVIEW")
			if v := expect(k.Actor(owner, "GET", bill, "", nil), 200); v["state"] != "REVIEW" {
				t.Fatal("missing reversal", v)
			}
			assertObligation()
			if _, err := k.RT.Pool.Exec(ctx, "DELETE FROM vendor_factory_returns WHERE order_id=$1", order); err == nil {
				t.Fatal("return receipt was mutable")
			}
			return
		}
		expect(post(root+"/remedy", map[string]any{"version": ver + 1, "reason": "On-site panel repair"}), 200)
		expect(act("resolve", map[string]any{"version": ver + 2, "reason": "Repair accepted"}), 200)
		assertObligation()
	}
	for _, id := range []string{lot.String(), output} {
		result := expect(k.Actor(owner, "GET", "/vendor/inventory/"+id+"/reconciliation", "", nil), 200)
		if result["balanced"] != true {
			t.Fatalf("unbalanced inventory %v", result)
		}
	}
	line["quantity"] = "0.5"
	expect(post("/production-orders", plan), 200)
	expect(post("/custom-orders/"+second+"/cancel", map[string]any{"version": 2, "reason": "Inventory no longer required"}), 200)
	third := expect(post("/custom-orders", brief), 201)["id"].(string)
	plan["batch"] = "third"
	plan["order_id"] = third
	expect(post("/production-orders", plan), 200)
	exec("UPDATE vendor_production_orders SET due_at=now()-interval '10 seconds' WHERE order_id=$1", third)
	for range 2 {
		if err = k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	result := expect(k.Actor(owner, "GET", "/vendor/custom-orders/"+third, "", nil), 200)
	if result["state"] != "EXPIRED" || result["version"] != float64(3) {
		t.Fatalf("expiry failed: %v", result)
	}

	// A ready-stock run must not recycle a delivered customer serial.
	// The failed serial check must not consume the receipt or create a lot.
	ready := expect(post("/custom-orders", brief), 201)["id"].(string)
	plan["order_id"], plan["batch"], plan["route"] = ready, "factory-ready", []string{"Final assembly"}
	line["cost_minor"] = 100
	expect(post("/production-orders", plan), 200)
	readyPath := "/production-orders/" + ready
	consume["version"] = 2
	expect(post(readyPath+"/consume", consume), 200)
	step["version"], step["step"] = 3, 1
	expect(post(readyPath+"/steps", step), 200)
	qc["version"] = 4
	expect(post(readyPath+"/quality-check", qc), 200)
	finish["version"], finish["serial"] = 5, "cabinet-910"
	expect(post(readyPath+"/complete", finish), 409)
	finish["serial"] = "CABINET-911"
	expect(post(readyPath+"/complete", finish), 200)
	var priced bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=1 FROM vendor_stock_lots l JOIN vendor_production_receipts r ON r.lot_id=l.id
 WHERE r.order_id=$1 AND l.serial='CABINET-911' AND l.owner_ref='VENDOR' AND l.unit_cost_minor=650 AND l.cost_currency='NGN' AND l.on_hand=1`, ready).Scan(&priced); err != nil || !priced {
		t.Fatal("missing costed finished unit", err)
	}

	// Only a signed Payment readback for the correct payer may unlock a deposit-backed build.
	order = expect(request(buyer, "", brief), 201)["id"].(string)
	root = "/custom-orders/" + order
	design["version"] = 1
	digest = expect(post(root+"/specifications", design), 200)["digest"]
	expect(act("approve-design", map[string]any{"version": 2, "digest": digest}), 200)
	quote["version"] = 3
	quote["deposit_minor"] = 50000
	quote["design_digest"] = digest
	current = expect(post(root+"/quote", quote), 200)["digest"]
	expect(act("accept", map[string]any{"version": 4, "digest": current}), 200)
	expect(post(root+"/earnings", map[string]int{"version": 5}), 200)
	consent := domainkit.ManufacturingConsent{Version: 6, Amount: 51000, Deposit: 50000, Agreement: current.(string), Terms: strings.Repeat("3", 64)}
	expect(act("authorize-deposit", consent), 409)
	consent.Authorize = true
	expect(act("authorize-deposit", consent), 200)
	expect(act("cancel", map[string]any{"version": 7, "reason": "request cancellation"}), 409)
	intent, allocation := ids.New(), ids.New()
	status := domainkit.ManufacturingBacking{Order: ids.MustParse(order), Quote: ids.MustParse(order), Buyer: ids.New(), Agreement: consent.Agreement, Terms: consent.Terms, Amount: consent.Amount, Deposit: consent.Deposit, Currency: "NGN", Intent: &intent, Allocation: &allocation, State: "VERIFIED_SUCCESS", Protected: true}
	sweep := func(want string) {
		t.Helper()
		backing.Store(status)
		exec("UPDATE vendor_factory_advances SET next_check=now() WHERE order_id=$1", order)
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		d := expect(request(buyer, "/"+order, nil), 200)
		if d["state"] != want {
			t.Fatalf("expected %s, got %v", want, d["state"])
		}
	}
	sweep("PAYMENT_PENDING")
	status.Buyer = buyer
	status.Protected = false
	sweep("PAYMENT_PENDING")
	status.Protected = true
	sweep("APPROVED")
	design["version"] = 8
	expect(post(root+"/changes", design), 409)
	if d := expect(act("cancel", map[string]any{"version": 8, "reason": "cancel before production"}), 200); d["state"] != "REFUND_PENDING" {
		t.Fatalf("refund %v", d)
	}
	status.Protected = false
	status.Refunded = 40000
	sweep("REFUND_PENDING")
	status.Refunded = 51000
	for n := int32(0); n < 5; n++ {
		decision.Store(n)
		sweep("REFUND_PENDING")
	}
	decision.Store(5)
	sweep("CANCELLED")
	refundDetails := expect(request(buyer, "/"+order, nil), 200)["advance"].(map[string]any)
	if refundDetails["refund_review"] != "APPROVED" || refundDetails["refunded_minor"] != 51000.0 {
		t.Fatal("missing approved refund readback", refundDetails)
	}
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_factory_refund_decisions SET outcome='DECLINED' WHERE payment_id=$1", order); e == nil {
		t.Fatal("decision was mutable")
	}
	if reviews.Load() != 1 {
		t.Fatalf("expected one cancellation review, got %d", reviews.Load())
	}
}
