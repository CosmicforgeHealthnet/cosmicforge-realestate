package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func freightProvider(t *testing.T, k *domaintest.Kit, proofs map[string]map[string]any, contract *usecases.CarrierContract, order, seller, other ids.ID, verifyURL string) func() {
	t.Helper()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	owner, session, sellerSession := k.Account("carrier@synthetic.test"), ids.New(), ids.New()
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id IN ($1,$2)", owner, seller)
	onboarding := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": []string{"ARTISAN"}})
	if onboarding.Status != 201 {
		t.Fatal(string(onboarding.Raw))
	}
	workspace, flow := ids.MustParse(onboarding.Data()["workspace_id"].(string)), onboarding.Data()["id"]
	contract.Workspace = workspace
	service := contract.Service
	legal, proof := ids.New(), ids.New()
	exec("UPDATE provider_workspaces SET legal_name='Carrier Ltd',registration_country='NG',registration_registry='CAC',registration_number='ABC234' WHERE id=$1", workspace)
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	exec("INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id) VALUES('NG','CAC','ABC234',$1,$2)", workspace, proof)
	for s, a := range map[ids.ID]ids.ID{session: owner, sellerSession: seller} {
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", s, a)
	}
	wallet := ids.New()
	exec("INSERT INTO vendor_order_authorities(order_id,wallet_ref,verification_ref,attestation_ref,approved_by) VALUES($1,$2,$3,$4,$5)", order, wallet, ids.New(), ids.New(), seller)
	const category = "artisan/manpower-property-support/moving-relocation-services"
	typ := ids.MustParse("ca14ced0-cee7-5426-b320-180cd9b49c0a")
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
	{
		proofs[proof.String()]["verification_type"] = "BUSINESS"
		proofs[proof.String()]["subject"] = map[string]any{"subject_type": "BUSINESS", "subject_domain": "artisan", "subject_id": workspace}
	}
	payload := map[string]any{"workspace_id": workspace, "service_type_id": typ, "capacity": 1, "service_areas": []string{"NG-LA"}, "price_model": "FIXED", "mode": "BOOKING", "rate_minor": 200, "currency": "NGN", "scope": "Load and carry materials", "attributes": map[string]any{"duration_minutes": 50, "property_type": []string{"RESIDENTIAL"}}}
	{
		payload["attributes"].(map[string]any)["headcount"] = 2
	}
	exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, service, workspace, typ, payload, owner)
	exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, service, policy, c, ids.New())

	return func() {
		exerciseFreightPayment(t, k, contract, owner, session, seller, sellerSession, other, order, wallet, verifyURL)
	}
}

func exerciseFreightPayment(t *testing.T, k *domaintest.Kit, contract *usecases.CarrierContract, owner, session, seller, sellerSession, other, order, wallet ids.ID, verifyURL string) {
	ctx := t.Context()
	var invoice ids.ID
	if e := k.RT.Pool.QueryRow(ctx, `SELECT i.id FROM provider_commercial_invoices i JOIN vendor_transport_jobs j ON j.id=i.source_id WHERE i.source='DELIVERY' AND j.terms->>'order_id'=$1`, order.String()).Scan(&invoice); e != nil {
		t.Fatal(e)
	}
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_transport_jobs SET carrier_contract=NULL WHERE carrier_contract IS NOT NULL"); e == nil {
		t.Fatal("changed carrier")
	}
	policy, carrierWallet, identity, intent, allocation := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	until := time.Now().UTC().Truncate(time.Microsecond).Add(30 * time.Minute)
	var backing atomic.Value
	var forged atomic.Bool
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned payment request")
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": data}) }
		path := strings.TrimPrefix(r.URL.Path, "/internal/v1/")
		switch path {
		case "provider-wallets/" + order.String():
			send(map[string]any{"account_id": seller, "authority_id": order, "wallet_id": wallet, "role": "VENDOR", "state": "ACTIVE", "currency": "NGN"})
		case "delivery-collections/" + invoice.String():
			send(backing.Load())
		case "delivery-collections":
			var in domainkit.DeliveryCollection
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
				t.Error(e)
				return
			}
			d := in.Terms
			if d.Amount != 2500 || d.Tax != 12 || d.Fee != 124 || d.Digest() != in.Consent || d.Carrier != contract.Workspace || d.Payment != invoice || d.Order != order || d.Proof.IsZero() {
				t.Error("bad carrier consent", in)
			}
			b := domainkit.DeliveryBacking{Payment: d.Payment, Job: d.Job, Payer: seller, Terms: in.Consent, Amount: d.Amount, Tax: d.Tax, Fee: d.Fee, State: "PENDING", Intent: &intent}
			if in.Action != "COLLECT" {
				b.Allocation = &allocation
				b.State = "FUNDED"
			}
			if in.Action == "RELEASE" {
				b.State = "RELEASED"
				b.Released = 2364
			}
			backing.Store(b)
			if forged.Load() {
				b.Job = ids.New()
			}
			send(b)
		default:
			var body map[string]any
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
				t.Error(path, e)
				return
			}
			switch path {
			case "financial-policies/resolve":
				if body["policy_key"] != "COMMERCE_DELIVERY" || body["contract_type"] != "PROOF_OF_DELIVERY" {
					t.Error("wrong policy", body)
				}
				approvedPreviewTerms(body, policy, until.Add(-time.Hour), map[string]int{"DELIVERY": 500})
				body["effective_until"] = until
				body["release_conditions"] = []string{"DELIVERY", "ACCEPTANCE"}
				body["evidence_services"] = []string{"artisan-service"}
			case "wallets/ensure":
				if body["role"] != "SERVICE_COMPANY" || body["account_id"] != contract.Workspace.String() {
					t.Error("wrong carrier wallet", body)
				}
				body["state"] = "ACTIVE"
				body["wallet_id"] = carrierWallet
				body["identity_id"] = identity
			case "beneficiary-authorities":
				if body["role"] != "SERVICE_COMPANY" || body["max_minor"] != 2364.0 || body["wallet_id"] != carrierWallet.String() {
					t.Error("wrong carrier authority", body)
				}
			default:
				t.Errorf("unexpected finance call %s", path)
			}
			send(body)
		}
	}))
	defer payment.Close()
	t.Setenv("PAYMENT_SERVICE_URL", payment.URL)
	t.Setenv("VERIFICATION_SERVICE_URL", verifyURL)
	k.RT.Cfg.Loader = config.New()
	worker := usecases.New(k.RT)
	prior := k.Server
	k.Server = httptest.NewServer(k.RT.Handler(worker))
	defer func() { k.Server.Close(); k.Server = prior }()
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	list := "/finance/delivery-payments"
	path := list + "/" + invoice.String()
	expect(k.Actor(owner, "GET", path, "", nil), 403)
	expect(k.Actor(other, "GET", path, "", nil), 404)
	inbox := k.ActorSession(owner, session, "GET", list+"?workspace_id="+contract.Workspace.String(), "", nil)
	expect(inbox, 200)
	if !strings.Contains(string(inbox.Raw), invoice.String()) || strings.Contains(string(inbox.Raw), wallet.String()) {
		t.Fatal(string(inbox.Raw))
	}
	v := expect(k.ActorSession(owner, session, "GET", path, "", nil), 200)
	digest := v["terms"].(map[string]any)["terms_digest"]
	action := func(actor, step ids.ID, op string, amount int) domaintest.Response {
		return k.ActorSession(actor, step, "POST", path, ids.New().String(), map[string]any{"action": op, "terms_digest": digest, "amount_minor": amount})
	}
	expect(action(seller, sellerSession, "PREPARE", 2500), 409)
	expect(action(owner, session, "PREPARE", 2500), 200)
	expect(action(owner, session, "AUTHORIZE", 2500), 404)
	expect(action(seller, sellerSession, "AUTHORIZE", 2501), 409)
	expect(action(seller, sellerSession, "COLLECT", 2500), 409)
	expect(action(seller, sellerSession, "AUTHORIZE", 2500), 200)
	expect(action(seller, sellerSession, "COLLECT", 2500), 200)
	expect(action(seller, sellerSession, "COLLECT", 2500), 409)
	forged.Store(true)
	expect(action(seller, sellerSession, "CHECK", 2500), 409)
	forged.Store(false)
	expect(action(seller, sellerSession, "CHECK", 2500), 200)
	expect(action(owner, session, "RELEASE", 2500), 404)
	r := expect(action(seller, sellerSession, "RELEASE", 2500), 200)
	if r["released_minor"] != 2364.0 {
		t.Fatal(r)
	}
	bill := func(amount float64) {
		t.Helper()
		v := expect(k.Actor(seller, "GET", "/finance/invoices/"+invoice.String(), "", nil), 200)
		if v["outstanding_minor"] != amount {
			t.Fatal(v)
		}
	}
	bill(0)
	b := backing.Load().(domainkit.DeliveryBacking)
	b.State = "REVIEW"
	b.Reversed = true
	backing.Store(b)
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE provider_delivery_payments SET next_check=now() WHERE id=$1", invoice); e != nil {
		t.Fatal(e)
	}
	if e := worker.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	bill(2500)
}
