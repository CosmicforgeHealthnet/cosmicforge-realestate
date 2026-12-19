package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestInstallationReview(t *testing.T)  { exerciseInstallation(t, true, false, false, true) }
func TestMaintenancePackage(t *testing.T)  { exerciseInstallation(t, false, false, true) }
func TestSolarPackage(t *testing.T)        { exerciseInstallation(t, false, false) }
func TestPartnerInstallation(t *testing.T) { exerciseInstallation(t, true, false) }

func TestCrewInstallation(t *testing.T) { exerciseInstallation(t, true, true) }
func seedPackageCrew(t *testing.T, k *domaintest.Kit, proofs map[string]map[string]any, owner ids.ID, workspace string, slot ids.ID, category string) (ids.ID, ids.ID) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var worker, shift ids.ID
	for i, email := range []string{"installer-one@package.test", "installer-two@package.test"} {
		worker = k.Account(email)
		shift = ids.New()
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", worker)
		member, qual, doc, cert, identity, license := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,account_id,permissions,state,notification_recipient,accepted_at) VALUES($1,$2,$3,$4,$5,ARRAY['ARTISAN_FIELD'],'ACTIVE',$6,now())`, member, workspace, owner, email, worker, ids.New())
		exec(`INSERT INTO artisan_worker_checks(id,membership_id,category_key,worker_name,identity_media,trade_media,identity_case,trade_case) VALUES($1,$2,$3,'Installation Worker',$4,$5,$6,$7)`, qual, member, category, doc, cert, identity, license)
		for kind, media := range map[string]ids.ID{"IDENTITY": doc, "PROFESSIONAL_CREDENTIAL": cert} {
			ref := identity
			if kind != "IDENTITY" {
				ref = license
			}
			raw, _ := json.Marshal([]any{kind, member, worker, category, "Installation Worker", media})
			proofs[ref.String()] = map[string]any{"verification_id": ref, "verification_type": kind, "caller_reference": "worker:" + security.SHA256Hex(raw), "subject": map[string]any{"subject_type": "USER", "subject_domain": "artisan", "subject_id": worker}}
		}
		exec(`INSERT INTO artisan_worker_shifts(id,qualification_id,region,starts_at,ends_at,eligible_until) VALUES($1,$2,'NG-LA',now()+interval '2 hours',now()+interval '5 hours',now()+interval '6 hours')`, shift, qual)
		exec("INSERT INTO artisan_slot_rosters(slot_id,position,shift_id) VALUES($1,$2,$3)", slot, i+1, shift)
	}
	return worker, shift
}

func exerciseInstallation(t *testing.T, partner, team bool, purposes ...bool) {
	maintenance := len(purposes) == 1 && purposes[0]
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var revoked, workerRevoked atomic.Bool
	installerRole := "ARTISAN"
	if team {
		installerRole = "SERVICE_COMPANY"
	}
	var worker, shift ids.ID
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
		if maintenance {
			data["expires_at"] = time.Now().UTC().Add(30 * 24 * time.Hour)
		}
		for key, val := range p {
			data[key] = val
		}
		if revoked.Load() || workerRevoked.Load() && p["verification_type"] == "PROFESSIONAL_CREDENTIAL" {
			data["status"] = "REVOKED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer verify.Close()
	var status, partnerAccount, partnerBooking atomic.Value
	var remedyResponse atomic.Value
	var reviewCases atomic.Int32
	var roles atomic.Int32
	wallet, identity := ids.New(), ids.New()
	installerWallet, installerIdentity := ids.New(), ids.New()
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && strings.Contains(r.URL.Path, "goods-return-reviews/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": remedyResponse.Load()})
			return
		}
		if partner && r.Method == "GET" && strings.Contains(r.URL.Path, "provider-wallets/") {
			if !strings.HasSuffix(r.URL.Path, partnerBooking.Load().(ids.ID).String()) {
				t.Error("wrong wallet read")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"authority_id": partnerBooking.Load(), "account_id": partnerAccount.Load(), "wallet_id": installerWallet, "role": installerRole, "currency": "NGN", "state": "ACTIVE"}})
			return
		}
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
		case "/internal/v1/financial-policies/resolve":
			if !team || b["policy_key"] != "ARTISAN_MANPOWER" || b["contract_type"] != "STAFFED_SHIFT" || b["product"] != "SERVICE" {
				t.Error("wrong staff model")
			}
			approvedPreviewTerms(b, ids.New(), time.Now().UTC().Add(-time.Hour), map[string]int{"MANPOWER": 500})
		case "/internal/v1/wallets/ensure":
			b["wallet_id"] = wallet
			b["identity_id"] = identity
			if partner && b["role"] == installerRole {
				b["wallet_id"] = installerWallet
				b["identity_id"] = installerIdentity
			}
			b["state"] = "ACTIVE"
		case "/internal/v1/beneficiary-authorities":
			if partner && (b["role"] == installerRole && b["wallet_id"] != installerWallet.String() || b["role"] == "VENDOR" && b["wallet_id"] != wallet.String()) {
				t.Error("wrong role wallet", b)
			}
			if team && b["role"] == installerRole && b["max_minor"] == 200.0 {
				if len(b["components"].([]any)) != 1 || b["components"].([]any)[0] != "MANPOWER" {
					t.Error("wrong staff authority", b)
				}
				break
			}
			if (b["role"] == "VENDOR" && b["max_minor"] == 95.0) || (b["role"] == installerRole && b["max_minor"] == 198.0) {
				roles.Add(1)
			} else {
				t.Errorf("wrong authority %v", b)
			}
		case "/internal/v1/goods-return-reviews":
			if b["amount_minor"] != 204.0 || b["booking_id"] == nil || b["variant_id"] == nil || b["allocation_id"] == nil {
				t.Error("wrong review", b)
			}
			b["state"] = "PENDING_PAYMENT"
			remedyResponse.Store(b)
		case "/internal/v1/cases":
			if b["title"] != "Review unstarted package work" || b["kind"] != "FINANCIAL_REMEDY" || b["amount_minor"] != 204.0 || b["attributes"].(map[string]any)["installation"] == nil {
				t.Error("wrong financial case", b)
			}
			reviewCases.Add(1)
		case "/internal/v1/goods-commitments":
			if categories, ok := b["component_categories"].(map[string]any); !ok || len(categories) != 2 {
				t.Error("missing component authority", b)
			}
			if (b["maintenance"] == true) != maintenance || b["amount_minor"] != 305.0 || b["labour"].(map[string]any)["service_fee_minor"] != 2.0 {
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
	installer := owner
	installerWorkspace := workspace
	session, installerSession := ids.New(), ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	{
		owner, workspace, flow, legal, proof := owner, workspace, flow, legal, proof
		if partner {
			owner = k.Account("installer@package.test")
			installer = owner
			exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
			legalType := "INDIVIDUAL"
			if team {
				legalType = "BUSINESS"
			}
			onboard := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": legalType, "roles": []string{"ARTISAN"}})
			if onboard.Status != 201 {
				t.Fatal(string(onboard.Raw))
			}
			workspace, flow = onboard.Data()["workspace_id"], onboard.Data()["id"]
			installerWorkspace = workspace
			legal, proof = ids.New(), ids.New()
			if team {
				exec("UPDATE provider_workspaces SET legal_name='Example Ltd',registration_country='NG',registration_registry='CAC',registration_number='ABC123' WHERE id=$1", workspace)
				exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
				exec("INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id) VALUES('NG','CAC','ABC123',$1,$2)", workspace, proof)
			} else {
				exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
			}
			exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", installerSession, owner)
		}
		const category = "artisan/electrical-energy-mechanical-services/solar-backup-power"
		typ := ids.MustParse("bb171893-6883-5c6a-846c-5ca3b55cd73d")
		policy := ids.New()
		exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id) VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["BOOKING","RECURRING"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
		role, c, v := ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'ARTISAN','ACTIVE')`, role, workspace)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'ARTISAN',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '8 hours')`, c, legal, ids.New(), proof, v)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'ARTISAN',$3,'ACTIVE',$4)`, role, workspace, category, c)
		proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
		proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "ARTISAN", "category_key": category}}
		if team {
			proofs[proof.String()]["verification_type"] = "BUSINESS"
			proofs[proof.String()]["subject"] = map[string]any{"subject_type": "BUSINESS", "subject_domain": "artisan", "subject_id": workspace}
		}
		payload := map[string]any{"workspace_id": workspace, "service_type_id": typ, "capacity": 1, "service_areas": []string{"NG-LA"}, "price_model": "FIXED", "mode": "BOOKING", "rate_minor": 200, "currency": "NGN", "scope": "Install solar kit", "attributes": map[string]any{"duration_minutes": 50, "property_type": []string{"RESIDENTIAL"}}}
		if maintenance {
			payload["scope"] = "Inspect, service and test the installed solar kit"
			payload["attributes"].(map[string]any)["recurring_available"] = true
		}
		if team {
			payload["attributes"].(map[string]any)["headcount"] = 2
		}
		exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, service, workspace, typ, payload, owner)
		exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, service, policy, c, ids.New())
		exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at) VALUES($1,$2,1,$3,'NG-LA','Africa/Lagos',now()+interval '3 hours',now()+interval '4 hours')`, slot, service, owner)
		if team {
			worker, shift = seedPackageCrew(t, k, proofs, owner, workspace.(string), slot, category)
		}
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
	if maintenance {
		create["maintenance"] = true
		create["name"] = "Solar kit with a maintenance visit"
	}
	buyer := ids.New()
	sellerPost := func(path string, data any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", path, ids.New().String(), data)
	}
	installerPost := func(path string, data any) domaintest.Response {
		return k.ActorSession(installer, installerSession, "POST", path, ids.New().String(), data)
	}
	var pkg ids.ID
	var proposal, partnership string
	if partner {
		expect(post("/combined/packages", create), 409)
		create["installer_workspace_id"] = installerWorkspace
		create["installation_terms"] = "Installer is responsible for a site visit, mounting and workmanship remedies."
		expect(post("/combined/packages", create), 403)
		detail := expect(sellerPost("/combined/packages", create), 201)
		pkg = ids.MustParse(detail["id"].(string))
		proposal = detail["partnership"].(map[string]any)["terms_digest"].(string)
		partnership = "/combined/packages/" + pkg.String() + "/partnership"
		expect(sellerPost("/combined/packages/"+pkg.String()+"/publish", map[string]int{"version": 1}), 409)
		if r := k.Actor(installer, "GET", "/combined/packages?workspace_id="+installerWorkspace.(string), "", nil); r.Status != 200 || len(r.Items()) != 1 || !strings.Contains(string(r.Raw), proposal) {
			t.Fatal(string(r.Raw))
		}
		decision := map[string]any{"terms_digest": proposal, "action": "ACCEPT"}
		expect(sellerPost(partnership, decision), 409)
		decision["terms_digest"] = strings.Repeat("a", 64)
		expect(installerPost(partnership, decision), 409)
		decision["terms_digest"] = proposal
		expect(installerPost(partnership, decision), 200)
		expect(installerPost(partnership, decision), 409)
	} else {
		pkg = ids.MustParse(expect(post("/combined/packages", create), 201)["id"].(string))
	}
	budget := "/combined/packages/" + pkg.String() + "/budget"
	costs := map[string]any{"workspace_id": workspace, "version": 1, "currency": "NGN", "approve": true, "goods_cost_minor": 70, "labour_cost_minor": 130}
	expect(post(budget, costs), 403)
	if !partner {
		expect(k.ActorSession(owner, session, "POST", budget, ids.New().String(), costs), 200)
	}
	expect(k.ActorSession(owner, session, "POST", budget, ids.New().String(), costs), 409)
	publish := "/combined/packages/" + pkg.String() + "/publish"
	revoked.Store(true)
	expect(post(publish, map[string]int{"version": 1}), 409)
	revoked.Store(false)
	expect(sellerPost(publish, map[string]int{"version": 1}), 200)
	if r := market(buyer, "combined/packages", nil); r.Status != 200 || len(r.Items()) != 1 {
		t.Fatal(string(r.Raw))
	}
	quote := func(actor ids.ID) domainkit.CommerceHoldRequest {
		in := domainkit.MixedQuoteRequest{MixedSelection: domainkit.MixedSelection{Package: pkg, Version: 1, Slot: slot, Property: "RESIDENTIAL"}, Buyer: actor, Checkout: ids.New()}
		response := market(actor, "combined/checkout", in)
		data := expect(response, 200)
		if maintenance && (data["kind"] != "SUPPLY_AND_MAINTAIN" || !strings.Contains(string(response.Raw), "COLLECT_BEFORE_MAINTENANCE")) {
			t.Fatal(string(response.Raw))
		}
		if team && (strings.Contains(string(response.Raw), shift.String()) || strings.Contains(string(response.Raw), worker.String()) || strings.Contains(string(response.Raw), "Installation Worker") || !strings.Contains(string(response.Raw), `"crew_size":2`)) {
			t.Fatal("private roster or missing headcount", string(response.Raw))
		}
		return domainkit.CommerceHoldRequest{Checkout: in.Checkout, Buyer: actor, Quote: ids.MustParse(data["id"].(string)), Digest: data["digest"].(string)}
	}
	first, second := quote(ids.New()), quote(buyer)
	hold := func(q domainkit.CommerceHoldRequest) domaintest.Response {
		return market(q.Buyer, "commerce/commitments/hold", q)
	}
	crew := func(state string, n int) {
		t.Helper()
		var count int
		if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM artisan_crew_assignments a JOIN artisan_service_bookings b ON b.id=a.booking_id WHERE a.released_at IS NULL AND b.state=$1`, state).Scan(&count); err != nil || count != n {
			t.Fatal("crew reservation", state, count, err)
		}
	}
	if team {
		expired := quote(ids.New())
		expect(hold(expired), 200)
		crew("HELD", 2)
		exec("UPDATE vendor_commerce_quotes SET expires_at=now()-interval '1 second' WHERE id=$1", expired.Quote)
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		crew("EXPIRED", 0)
		crew("HELD", 0)
	}
	expect(hold(first), 200)
	if team {
		crew("HELD", 2)
		expect(k.Actor(worker, "POST", "/artisan/shifts/"+shift.String()+"/withdraw", ids.New().String(), nil), 409)
	}
	expect(hold(second), 409)
	var held int
	if e := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM vendor_stock_reservations WHERE state='HELD'").Scan(&held); e != nil || held != 1 {
		t.Fatal("failed booking left stock held", held, e)
	}
	expect(market(first.Buyer, "commerce/commitments/cancel", first), 200)
	if team {
		crew("CANCELLED", 0)
		workerRevoked.Store(true)
		expect(hold(second), 409)
		crew("HELD", 0)
		workerRevoked.Store(false)
	}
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
	if partner {
		expect(post(root+"/earnings", map[string]int{"version": 2}), 409)
		if roles.Load() != 0 {
			t.Fatal("vendor initiated installer mandate")
		}
		if r := k.ActorSession(installer, installerSession, "GET", "/combined/installation-earnings", "", nil); r.Status != 200 || len(r.Items()) != 1 || !strings.Contains(string(r.Raw), booking.String()) || strings.Contains(string(r.Raw), buyer.String()) {
			t.Fatal(string(r.Raw))
		}
		authority := "/combined/transactions/" + second.Checkout.String() + "/installation-earnings"
		accept := map[string]any{"booking_id": booking, "terms_digest": proposal, "net_minor": 198}
		expect(sellerPost(authority, accept), 409)
		accept["net_minor"] = 199
		expect(installerPost(authority, accept), 409)
		accept["net_minor"] = 198
		expect(installerPost(authority, accept), 200)
		expect(installerPost(authority, accept), 409)
		if roles.Load() != 1 {
			t.Fatal("missing installer mandate")
		}
	}
	expect(post(root+"/earnings", map[string]int{"version": 2}), 200)
	if roles.Load() != 2 {
		t.Fatal("missing earnings authority")
	}
	auth := domainkit.GoodsAuthorization{CommerceHoldRequest: second, Acceptance: submit.Acceptance, Terms: submit.Terms, Amount: 101}
	expect(market(buyer, "commerce/commitments/authorize", auth), 409)
	auth.Amount = 305
	paymentStatus := domainkit.GoodsStatus{Quote: submit.Acceptance, Business: "commerce:" + second.Checkout.String(), Digest: submit.Terms, Amount: 305, Currency: "NGN", Expires: expiry, Hold: &h, State: "READY"}
	status.Store(paymentStatus)
	if team {
		workerRevoked.Store(true)
		expect(market(buyer, "commerce/commitments/authorize", auth), 409)
		workerRevoked.Store(false)
	}
	expect(market(buyer, "commerce/commitments/authorize", auth), 200)
	if team {
		crew("HELD", 2)
	}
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
	if len(purposes) > 1 && purposes[1] {
		request := map[string]any{"booking_id": booking, "amount_minor": 204, "request_refund": true}
		review := path + "/installation-review"
		expect(market(buyer, review, request), 409)
		exec("UPDATE provider_role_grants SET state='PAUSED' WHERE role='ARTISAN' AND workspace_id=$1", installerWorkspace)
		expect(market(first.Buyer, review, request), 409)
		request["amount_minor"] = 200
		expect(market(buyer, review, request), 409)
		request["amount_minor"] = 204
		exec("INSERT INTO artisan_visit_codes(digest,booking_id,expires_at) VALUES(repeat('a',64),$1,now()+interval '10 minutes')", booking)
		v := expect(market(buyer, review, request), 202)
		var revoked bool
		if err := k.RT.Pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM artisan_visit_codes WHERE booking_id=$1", booking).Scan(&revoked); err != nil || !revoked {
			t.Fatal("old entry code remains active", err)
		}
		exec("UPDATE provider_role_grants SET state='ACTIVE' WHERE role='ARTISAN' AND workspace_id=$1", installerWorkspace)
		resp := market(buyer, "bookings/"+booking.String()+"/visit/authorize", domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 2, Code: "1234567890abcdef"}})
		expect(resp, 409)
		if !strings.Contains(string(resp.Raw), "PACKAGE_CHANGED") {
			t.Fatal("visit bypassed installation freeze", string(resp.Raw))
		}
		if v["booking_id"] != booking.String() || v["state"] != "PENDING_PAYMENT" {
			t.Fatal(v)
		}
		expect(market(buyer, review, request), 409)
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if reviewCases.Load() != 1 {
			t.Fatal("missing or duplicate review")
		}
		observe := func(refunded int, state, retained string) {
			t.Helper()
			response := map[string]any{}
			for key, v := range remedyResponse.Load().(map[string]any) {
				response[key] = v
			}
			response["decision"] = "APPROVED"
			response["refunded_minor"] = refunded
			response["state"] = state
			remedyResponse.Store(response)
			exec("UPDATE provider_installation_remedies SET reconcile_at=now()")
			if err := k.App.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
			out := expect(market(buyer, path, nil), 200)
			if out["order_state"] != "PAID" || out["booking_state"] != retained || out["installation_review"].(map[string]any)["refunded_minor"] != float64(refunded) || reviewCases.Load() != 1 {
				t.Fatal("mixed review", out)
			}
		}
		observe(198, "PENDING_PAYMENT", "CONFIRMED")
		observe(204, "REFUNDED", "CANCELLED")
		observe(204, "REFUNDED", "CANCELLED")
		observe(198, "FAILED", "CANCELLED")
		expect(market(buyer, review, request), 409)
		return
	}
	if partner {
		if team {
			crew("CONFIRMED", 2)
			partnerAccount.Store(ids.MustParse(installerWorkspace.(string)))
		} else {
			partnerAccount.Store(installer)
		}
		partnerBooking.Store(booking)
		account := "/finance/wallet-readback?authority_id=" + booking.String() + "&workspace_id="
		expect(k.ActorSession(owner, session, "GET", account+workspace.(string), "", nil), 404)
		if got := expect(k.ActorSession(installer, installerSession, "GET", account+installerWorkspace.(string), "", nil), 200); got["wallet_id"] != installerWallet.String() {
			t.Fatal(got)
		}
		for _, view := range []struct {
			owner     ids.ID
			workspace any
			role      string
			gross     float64
		}{{owner, workspace, "VENDOR", 101}, {installer, installerWorkspace, "ARTISAN", 204}} {
			r := expect(k.Actor(view.owner, "GET", "/dashboard?workspace_id="+view.workspace.(string)+"&view="+view.role, "", nil), 200)
			if r["metrics"].(map[string]any)["financial"].(map[string]any)["gross_minor"] != view.gross {
				t.Fatal("cross-company income", r)
			}
		}
		expect(k.Actor(installer, "GET", root, "", nil), 404)
		expect(installerPost(partnership, map[string]any{"terms_digest": proposal, "action": "WITHDRAW"}), 200)
		if r := market(buyer, "combined/packages", nil); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatal("withdrawn offer visible", string(r.Raw))
		}
		if v := expect(k.Actor(installer, "GET", "/"+path, "", nil), 200); v["order_state"] != "PAID" || v["booking_state"] != "CONFIRMED" {
			t.Fatal("lost obligations", v)
		}
		if team {
			// An independently accepted staffing job retains its original model.
			// Completion cannot stand in for the two recorded attendance intervals.
			attended, visit := ids.New(), ids.New()
			exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at)
 VALUES($1,$2,1,$3,'NG-LA','Africa/Lagos',now()-interval '2 hours',now()-interval '1 hour')`, attended, service, installer)
			exec(`INSERT INTO artisan_service_bookings(id,slot_id,buyer_ref,snapshot,digest,state,expires_at,accepted_at,visit_state,report_digest)
 VALUES($1,$2,$3,'{"service":{"rate_minor":200,"crew_size":2}}',repeat('c',64),'CONFIRMED',now(),now()-interval '3 hours','COMPLETED',repeat('d',64))`, visit, attended, buyer)
			exec(`INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref,digest)
 VALUES($1,1,'COMPLETED','accept','Completed work confirmed','marketplace',$2,repeat('d',64))`, visit, buyer)
			earn := func() domaintest.Response {
				return installerPost("/artisan/bookings/"+visit.String()+"/earnings", map[string]int{"version": 1})
			}
			for position := 1; position <= 2; position++ {
				expect(earn(), 409)
				assignment := ids.New()
				exec(`INSERT INTO artisan_worker_shifts(id,qualification_id,region,starts_at,ends_at,eligible_until)
 SELECT $1,s.qualification_id,s.region,now()-interval '3 hours',now()-interval '30 minutes',s.eligible_until
 FROM artisan_worker_shifts s JOIN artisan_slot_rosters r ON r.shift_id=s.id WHERE r.slot_id=$2 AND r.position=$3`, assignment, slot, position)
				exec(`INSERT INTO artisan_crew_assignments(id,booking_id,slot_id,shift_id,lead_worker,assigned_by,arrived_at,departed_at)
 VALUES($1,$2,$3,$4,$5,$6,now()-interval '2 hours',now()-interval '1 hour')`, ids.New(), visit, attended, assignment, position == 1, installer)
			}
			terms := expect(earn(), 200)
			if terms["model"] != "STAFFED_SHIFT" {
				t.Fatal(terms)
			}
			preview := "/finance/fee-preview?kind=ARTISAN_MANPOWER&preview_id=" + terms["payment_id"].(string)
			expect(k.Actor(owner, "GET", preview, "", nil), 404)
			if v := expect(k.Actor(installer, "GET", preview, "", nil), 200); v["gross_minor"] != 200.0 || v["fee_minor"] != 10.0 || v["locked"] != false {
				t.Fatal(v)
			}
			expect(earn(), 409)
		}
		return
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
	if maintenance {
		exerciseMaintenanceAgreement(t, k, owner, buyer, service, booking, second.Checkout, ids.MustParse(order))
		return
	}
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
