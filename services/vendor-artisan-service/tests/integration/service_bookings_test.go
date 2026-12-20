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
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestServiceAppointments(t *testing.T)           { exerciseAppointments(t, false) }
func TestUrgentRepairs(t *testing.T)                 { exerciseAppointments(t, true) }
func TestCompanyFieldTeams(t *testing.T)             { exerciseServiceTeam(t, false, true, false) }
func exerciseAppointments(t *testing.T, urgent bool) { exerciseServiceTeam(t, urgent, false, false) }
func exerciseServiceTeam(t *testing.T, urgent, team, recurringCrew bool, workforce ...workforceScenario) {
	exerciseVisitModel(t, urgent, team, recurringCrew, false, false, workforce...)
}
func TestTradeMilestone(t *testing.T) { exerciseVisitModel(t, false, false, false, true, false) }
func exerciseVisitModel(t *testing.T, urgent, team, recurringCrew, trade, compensation bool, workforce ...workforceScenario) {
	rostered := len(workforce) > 0
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var revoked, licenseLost atomic.Bool
	var workerProofs sync.Map
	buyer := ids.New()
	var plan domainkit.ProjectSchedule
	var stale *atomic.Bool
	if team {
		communicationFixture(t, buyer)
		plan, stale = projectFixture(t, domainkit.ProjectLine{ID: ids.New(), Type: ids.MustParse("4dd8c099-e728-50cd-b421-e90043e61ae7"), Kind: "TRADE", Unit: "HOUR", Specification: "Repair wall", Quantity: "20", Ceiling: 200000})
	}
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
		key := strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")
		if team && r.Method == "POST" {
			var body map[string]any
			if r.URL.Path == "/internal/v1/verifications" {
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				ref := ids.New().String()
				body["verification_id"] = ref
				workerProofs.Store(ref, body)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
			return
		}
		p := proofs[key]
		if x, ok := workerProofs.Load(key); ok {
			p = x.(map[string]any)
		}
		if p == nil {
			http.NotFound(w, r)
			return
		}
		data := map[string]any{"expires_at": time.Now().UTC().Add(60 * 24 * time.Hour), "status": "VERIFIED"}
		for key, val := range p {
			data[key] = val
		}
		if revoked.Load() || licenseLost.Load() && p["verification_type"] == "PROFESSIONAL_CREDENTIAL" {
			data["status"] = "REVOKED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer verify.Close()
	var calls atomic.Int32
	var firstKey, receipt atomic.Value
	if urgent {
		scopedNotice := captureScopedNotice(t, "artisan-calendar@example.test", "TRANSACTIONAL", "artisan.provider_publication")
		mailer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if scopedNotice(w, r) {
				return
			}
			if r.Method == "GET" {
				snapshot := receipt.Load().(map[string]any)
				if r.URL.Path != "/internal/v1/notifications/"+snapshot["notification_id"].(ids.ID).String() {
					t.Error("wrong notification lookup")
				}
				snapshot["deliveries"] = []any{map[string]string{"status": "SENT"}}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"data": snapshot})
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			raw, _ := json.Marshal(body)
			key := r.Header.Get("Idempotency-Key")
			if r.Header.Get("Authorization") == "" || key == "" || key != body["caller_reference"] || body["template_key"] != "artisan.urgent_request" || strings.Contains(string(raw), "leaking pipe") || strings.Contains(string(raw), "Ground floor") {
				t.Error("invalid alert")
			}
			if calls.Add(1) == 1 {
				firstKey.Store(key)
				w.WriteHeader(503)
				return
			}
			if key != firstKey.Load() {
				t.Error("alert retry key changed")
			}
			body["notification_id"] = ids.New()
			body["deliveries"] = []any{map[string]string{"status": "QUEUED"}}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
			receipt.Store(body)
		}))
		defer mailer.Close()
		t.Setenv("NOTIFICATION_SERVICE_URL", mailer.URL)
	}
	var status, paymentObserved, walletOwner atomic.Value

	wallet, identity := ids.New(), ids.New()
	projectPayments := &projectFinance{t: t}
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if projectPayments.charge.Load() != nil {
			projectPayments.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && strings.Contains(r.URL.Path, "provider-wallets/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"authority_id": strings.TrimPrefix(r.URL.Path, "/internal/v1/provider-wallets/"), "wallet_id": wallet, "account_id": walletOwner.Load(), "role": "ARTISAN", "currency": "NGN", "state": "ACTIVE"}})
			return
		}
		if r.Method == "GET" && strings.Contains(r.URL.Path, "provider-outcomes/") {
			v, ok := paymentObserved.Load().(domainkit.ProviderOutcome)
			if !ok || !strings.HasSuffix(r.URL.Path, v.Authority.String()) || r.Header.Get("Authorization") == "" {
				t.Error("wrong outcome worker scope")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
			return
		}
		if r.Method == "GET" && strings.Contains(r.URL.Path, "booking-backing/") {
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
			if trade && b["policy_key"] == "ARTISAN_TRADE" && b["contract_type"] == "TRADE_MILESTONE" && b["product"] == "SERVICE" {
				approvedPreviewTerms(b, ids.New(), time.Now().UTC().Add(-time.Hour), map[string]int{"MILESTONE": 100, "MATERIALS": 250})
				break
			}
			if b["policy_key"] == "ARTISAN_RECURRING" && b["contract_type"] == "SERVICE_PERIOD" && b["product"] == "SERVICE" {
				approvedPreviewTerms(b, ids.New(), time.Now().UTC().Add(-time.Hour), map[string]int{"LABOUR": 100})
				break
			}
			if b["policy_key"] != "ARTISAN_SERVICE" || b["product"] != "SERVICE" || b["contract_type"] != "VISIT" || r.Header.Get("Authorization") == "" {
				t.Error("wrong service policy query")
			}
			approvedPreviewTerms(b, ids.New(), time.Now().UTC().Add(-time.Hour), map[string]int{"LABOUR": 100, "MATERIALS": 250})
		case "/internal/v1/wallets/ensure":
			b["wallet_id"] = wallet
			b["identity_id"] = identity
			b["state"] = "ACTIVE"
		case "/internal/v1/beneficiary-authorities":
			if b["max_minor"] == 150000.0 {
				if b["role"] != "ARTISAN" || len(b["components"].([]any)) != 1 || b["components"].([]any)[0] != "LABOUR" {
					t.Error("wrong service period authority", b)
				}
				break
			}
			if trade && (b["components"].([]any)[0] != "MILESTONE" || b["components"].([]any)[1] != "MATERIALS") {
				t.Error("trade authority lost component segregation", b)
			}
			maxMinor := 24000.0
			if urgent {
				maxMinor = 180000
			}
			if b["role"] != "ARTISAN" || b["max_minor"] != maxMinor || len(b["components"].([]any)) != 2 {
				t.Errorf("wrong authority %v", b)
			}
		default:
			t.Errorf("unexpected financial command %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": b})
	}))
	defer payment.Close()
	t.Setenv("VERIFICATION_SERVICE_URL", verify.URL)
	t.Setenv("PAYMENT_SERVICE_URL", payment.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: verify.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer})
		if err != nil {
			t.Fatal(err)
		}
		rt.Cfg.Loader = config.New()
		// A completed project trade must reach the actual payment eligibility
		// check. Keep verification-only worker and roster scenarios isolated.
		projectTrade := team && !recurringCrew && !compensation && !rostered
		if !team || projectTrade {
			return usecases.New(rt)
		}
		return usecases.NewWithVerification(rt, client)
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
	category := "artisan/building-construction-trades/masonry-bricklaying"
	typ := ids.MustParse("4dd8c099-e728-50cd-b421-e90043e61ae7")
	if urgent {
		category = "artisan/plumbing-water-sanitation/plumbing"
		typ = ids.MustParse("f0482de1-fcd3-5848-ba56-491d87900b04")
	}
	if rostered {
		category = workforce[0].category
		typ = ids.MustParse(workforce[0].typ)
	}
	policy := ids.New()
	exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["BOOKING","RECURRING","QUOTE","EMERGENCY"],"aliases":["Wall fitting"],"collections":["Finishing"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
	owner := k.Account("artisan-calendar@example.test")
	walletOwner.Store(owner)
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	legalType := "INDIVIDUAL"
	if team {
		legalType = "BUSINESS"
	}
	draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": legalType, "roles": []string{"ARTISAN"}})
	if draft.Status != 201 {
		t.Fatal(string(draft.Raw))
	}
	workspace, flow := draft.Data()["workspace_id"], draft.Data()["id"]
	legal, proof, role, c, v := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	if team {
		exec("UPDATE provider_workspaces SET legal_name='Example Ltd',registration_country='NG',registration_registry='CAC',registration_number='ABC123' WHERE id=$1", workspace)
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		exec("INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id) VALUES('NG','CAC','ABC123',$1,$2)", workspace, proof)
	} else {
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	}
	exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'ARTISAN','ACTIVE')`, role, workspace)
	exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'ARTISAN',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
	exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '60 days')`, c, legal, ids.New(), proof, v)
	exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'ARTISAN',$3,'ACTIVE',$4)`, role, workspace, category, c)
	proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
	if team {
		proofs[proof.String()]["verification_type"] = "BUSINESS"
		proofs[proof.String()]["subject"] = map[string]any{"subject_type": "BUSINESS", "subject_domain": "artisan", "subject_id": workspace}
	}
	proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "ARTISAN", "category_key": category}}
	expect := func(r domaintest.Response, status int) {
		t.Helper()
		if r.Status != status {
			t.Fatalf("expected %d, got %d: %s", status, r.Status, r.Raw)
		}
	}

	service := ids.New()
	payload := map[string]any{"workspace_id": workspace, "service_type_id": typ, "capacity": 1, "service_areas": []string{"NG-LA"}, "price_model": "FIXED", "mode": "BOOKING", "rate_minor": 150000, "currency": "NGN", "scope": "Repairs", "attributes": map[string]any{"duration_minutes": 50, "recurring_available": true, "property_type": []string{"RESIDENTIAL"}}}
	if rostered {
		payload["mode"], payload["price_model"], payload["scope"] = "RECURRING", "RECURRING", workforce[0].scope
		payload["attributes"] = map[string]any{"property_type": []string{"RESIDENTIAL"}, "duration_minutes": 240, "pricing_model": "RECURRING", "headcount": 2, "supervisor_required": true, "materials_included": false, "recurring_available": true, "emergency_available": false}
	}
	if urgent {
		payload["mode"] = "EMERGENCY"
		payload["price_model"] = "CALLOUT"
		payload["scope"] = "Leak response"
		payload["attributes"].(map[string]any)["emergency_available"] = true
	}
	exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, service, workspace, typ, payload, owner)
	exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, service, policy, c, ids.New())
	if urgent {
		buyer := ids.New()
		job := func(tail string, input any) domaintest.Response {
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/job-requests"+tail, ids.New().String(), input)
		}
		request := domainkit.BuyerDemand{Buyer: buyer, JobDemand: domainkit.JobDemand{Service: service, Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Repair leaking pipe", Access: "Ground floor", Budget: 175000, Deadline: time.Now().UTC().Add(4 * time.Hour), Urgent: &domainkit.UrgentRepair{Incident: "PIPE_LEAK", Callout: 150000}}}
		expect(job("", request), 409)
		request.Urgent.Safe = true
		request.Urgent.Incident = "BLOCKED_DRAIN"
		expect(job("", request), 409)
		request.Urgent.Incident = "PIPE_LEAK"
		window := exerciseDispatchWindows(t, k, owner, service)
		exerciseServicePreview(t, k, buyer, service, "CALLOUT_FEE_ONLY")
		expect(job("", request), 409)
		lat, lon := 66, 34
		request.Urgent.Area = &domainkit.DispatchArea{Latitude: &lat, Longitude: &lon}
		expect(job("", request), 409)
		lat = 65
		window(time.Hour)
		request.Urgent.Safety = &domainkit.SafetyAnswers{Danger: "NO", Hazard: "UNKNOWN", Access: "YES"}
		expect(job("", request), 400)
		request.Urgent.Safety.Hazard = "NO"
		opened := job("", request)
		expect(opened, 200)
		dispatch := opened.Data()["dispatch"].(map[string]any)
		if dispatch["cap_minor"] != 175000.0 || dispatch["callout_minor"] != 150000.0 || dispatch["eta_source"] != nil || dispatch["respond_by"] == nil || !strings.Contains(dispatch["public_emergency_guidance"].(string), "public emergency services") {
			t.Fatal(dispatch)
		}
		for range 3 {
			if err := k.App.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
			exec("UPDATE artisan_request_alerts SET next_attempt=now()")
		}
		var result string
		if err := k.RT.Pool.QueryRow(ctx, "SELECT delivery_state FROM artisan_request_alerts WHERE request_id=$1", opened.Data()["id"]).Scan(&result); err != nil || result != "SENT" {
			t.Fatal(result, err)
		}
		for _, actor := range []ids.ID{owner, k.Account("another-provider@example.test")} {
			status := k.Actor(actor, "GET", "/notifications/status", "", nil)
			expect(status, 200)
			if strings.Contains(string(status.Raw), opened.Data()["id"].(string)) != (actor == owner) {
				t.Fatal("incorrect alert recipient")
			}
		}
		if calls.Load() != 2 {
			t.Fatalf("expected one retry, got %d calls", calls.Load())
		}
		stale := job("", request)
		expect(stale, 200)
		exec("UPDATE artisan_request_alerts SET expires_at=now()-interval '1 minute' WHERE request_id=$1", stale.Data()["id"])
		exec("UPDATE artisan_job_requests SET created_at=now()-interval '16 minutes' WHERE id=$1", stale.Data()["id"])
		expect(k.Actor(owner, "POST", "/artisan/job-requests/"+stale.Data()["id"].(string)+"/assess", ids.New().String(), map[string]any{"version": 1, "detail": "Late assessment"}), 409)
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		seen := false
		for _, x := range k.Actor(owner, "GET", "/artisan/job-requests?workspace_id="+workspace.(string), "", nil).Items() {
			row := x.(map[string]any)
			if row["id"] == stale.Data()["id"] && row["state"] == "EXPIRED" && row["dispatch"].(map[string]any)["escalation"] == "RESPONSE_TIMEOUT" {
				seen = true
			}
		}
		if !seen {
			t.Fatal("missing emergency timeout")
		}
		tail := "/" + opened.Data()["id"].(string)
		post := func(action string, body any) domaintest.Response {
			return k.Actor(owner, "POST", "/artisan/job-requests"+tail+"/"+action, ids.New().String(), body)
		}
		expect(post("assess", map[string]any{"version": 1, "detail": "Temporary repair assessment"}), 200)
		q := domainkit.JobEstimate{Scope: "Temporary repair and follow-up review", Exclusions: "Full replacement", Warranty: "No coverage", Start: time.Now().UTC().Add(45 * time.Minute), Zone: "Africa/Lagos", Duration: 30, Until: time.Now().UTC().Add(5 * time.Minute), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Repairs", Unit: "job", Quantity: 1, Rate: 26000}, {Kind: "CALL_OUT", Description: "Published callout", Unit: "visit", Quantity: 1, Rate: 150000}}}
		quote := func() domaintest.Response { return post("quotes", map[string]any{"version": 2, "estimate": q}) }
		expect(quote(), 409)
		q.Lines[0].Rate = 20000
		q.Lines[1].Rate = 149999
		expect(quote(), 409)
		q.Lines[1].Rate = 150000
		expect(quote(), 409) // The callout ends after the offered dispatch window.
		window(3 * time.Hour)
		priced := quote()
		expect(priced, 200)
		dispatch = priced.Data()["dispatch"].(map[string]any)
		if dispatch["eta_source"] != "PROVIDER_ESTIMATE" || dispatch["estimated_arrival_at"] == nil || dispatch["approved_minor"] != 0.0 {
			t.Fatal(dispatch)
		}
		consent := domainkit.BuyerJobDecision{Buyer: buyer, JobDecision: domainkit.JobDecision{Version: 3, Digest: priced.Data()["quotes"].([]any)[0].(map[string]any)["digest"].(string)}}
		window(0)
		expect(job(tail+"/accept", consent), 409)
		window(3 * time.Hour)
		confirmed := job(tail+"/accept", consent)
		window(0) // Stop new work without blocking access to confirmed repairs.
		expect(confirmed, 200)
		if d := confirmed.Data()["dispatch"].(map[string]any); d["approved_minor"] != 170000.0 || d["visit_state"] != "SCHEDULED" {
			t.Fatal(d)
		}
		expect(job(tail+"/accept", consent), 404)
		visitID := confirmed.Data()["booking_id"].(string)
		exec("UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", visitID)
		k.Media.Reply = func(c domaintest.Call) (int, any) {
			id := strings.TrimPrefix(c.Path, "/internal/v1/media/")
			return 200, map[string]any{"media_id": id, "owner_domain": "artisan", "owner_type": "USER", "owner_id": owner, "media_class": "IMAGE", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
		}
		photo := func(purpose string) []ids.ID {
			id := ids.New()
			exec("INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose,booking_id) VALUES($1,$2,$3,$4,$5)", id, workspace, owner, purpose, visitID)
			return []ids.ID{id}
		}
		decision := func(action string, body any) domaintest.Response {
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+visitID+"/"+action, ids.New().String(), body)
		}
		grant := domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 1, Code: "1234567890abcdef"}}
		expect(decision("visit/authorize", grant), 200)
		path := "/artisan/bookings/" + visitID
		attend := func(action string, in domainkit.VisitInput) {
			t.Helper()
			expect(k.Actor(owner, "POST", path+"/visit/"+action, ids.New().String(), in), 200)
		}
		attend("check-in", domainkit.VisitInput{Version: 2, Code: grant.Code})
		attend("start", domainkit.VisitInput{Version: 3, Media: photo("SERVICE_BEFORE"), Detail: "Isolated valve"})
		attend("pause", domainkit.VisitInput{Version: 4, Detail: "Additional joint needs sealing"})
		change := domainkit.VisitInput{Version: 5, Amount: 10000, Media: photo("SERVICE_CHANGE"), Detail: "Seal adjacent joint"}
		expect(k.Actor(owner, "POST", path+"/visit/propose-change", ids.New().String(), change), 409)
		var original string
		if e := k.RT.Pool.QueryRow(ctx, "SELECT digest FROM artisan_service_bookings WHERE id=$1", visitID).Scan(&original); e != nil {
			t.Fatal(e)
		}
		limit := domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 5, Digest: original, Detail: "Allow for the second joint", PreviousCap: 175000, Cap: 185000}}
		expect(decision("visit/raise-cap", limit), 409)
		limit.AuthorizeCap = true
		wrong := limit
		wrong.Digest = strings.Repeat("0", 64)
		expect(decision("visit/raise-cap", wrong), 409)
		wrong = limit
		wrong.PreviousCap--
		expect(decision("visit/raise-cap", wrong), 409)
		wrong = limit
		wrong.Buyer = ids.New()
		expect(decision("visit/raise-cap", wrong), 404)
		raised := decision("visit/raise-cap", limit)
		expect(raised, 200)
		if raised.Data()["cap_minor"] != 185000.0 || raised.Data()["state"] != "PAUSED" {
			t.Fatal("cap approval changed visit state", raised.Data())
		}
		expect(decision("visit/raise-cap", limit), 409)
		change.Version = 6
		attend("propose-change", change)
		var amendment string
		if e := k.RT.Pool.QueryRow(ctx, "SELECT digest FROM artisan_job_changes WHERE booking_id=$1 AND state='PENDING'", visitID).Scan(&amendment); e != nil {
			t.Fatal(e)
		}
		limit.Version, limit.PreviousCap, limit.Cap = 7, 185000, 190000
		expect(decision("visit/raise-cap", limit), 409)
		expect(k.Actor(owner, "POST", path+"/visit/resume", ids.New().String(), domainkit.VisitInput{Version: 7, Detail: "Resume without approval"}), 409)
		expect(decision("visit/approve-change", domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 7, Digest: amendment, Detail: "Approve joint repair"}}), 200)
		attend("resume", domainkit.VisitInput{Version: 8, Detail: "Proceed with agreed joint"})
		var unchanged bool
		if e := k.RT.Pool.QueryRow(ctx, "SELECT digest=$2 AND snapshot#>>'{quote,demand,budget_minor}'='175000' FROM artisan_service_bookings WHERE id=$1", visitID, original).Scan(&unchanged); e != nil || !unchanged {
			t.Fatal("changed original authority", e)
		}
		attend("submit", domainkit.VisitInput{Version: 9, Media: photo("SERVICE_AFTER"), Detail: "Temporary seal installed"})
		var hash string
		if e := k.RT.Pool.QueryRow(ctx, "SELECT report_digest FROM artisan_service_bookings WHERE id=$1", visitID).Scan(&hash); e != nil {
			t.Fatal(e)
		}
		expect(decision("visit/accept", domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 10, Digest: hash, Detail: "Verified intervention"}}), 200)
		session := ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
		prepared := k.ActorSession(owner, session, "POST", path+"/earnings", ids.New().String(), map[string]int{"version": 11})
		expect(prepared, 200)
		terms := prepared.Data()
		backing := domainkit.BookingBacking{Booking: ids.MustParse(visitID), Quote: ids.MustParse(terms["payment_id"].(string)), Buyer: buyer, Agreement: terms["agreement_digest"].(string), Terms: strings.Repeat("a", 64), Labour: 30000, Callout: 150000, Amount: 185001, Tax: 5001, Fee: 1000, Currency: "NGN", State: "READY"}
		authorize := func(amount int64) domaintest.Response {
			backing.Amount = amount
			backing.Tax = amount - 180000
			status.Store(backing)
			return decision("payment", domainkit.BookingConsent{Payment: backing.Quote, Amount: amount, Terms: backing.Terms, Authorize: true})
		}
		expect(authorize(185001), 409)
		expect(authorize(185000), 200)

		// Separate approved listing and independent authorization for
		// permanent work. Only one active follow-up may refer to a visit.
		regular := ids.New()
		payload["mode"], payload["price_model"], payload["rate_minor"] = "QUOTE", "QUOTE_ONLY", 0
		exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, regular, workspace, typ, payload, owner)
		exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('c',64),$4,'KEEP')`, regular, policy, c, ids.New())
		parent := ids.MustParse(visitID)
		next := request
		next.FollowUp = &parent
		expect(job("", next), 409)
		next.Urgent = nil
		next.Service = regular
		next.Description = "Permanent replacement"
		next.Region = "NG-AB"
		expect(job("", next), 404)
		next.Region = request.Region
		results := concurrentRequests(t, "emergency-follow-up", 12, func(_ int) domaintest.Response { return job("", next) })
		success := 0
		for _, r := range results {
			if r.Status == 200 {
				success++
			} else {
				expect(r, 409)
			}
		}
		if success != 1 {
			t.Fatal("duplicate or missing permanent repair", success)
		}
		return
	}
	if rostered {
		exerciseShiftRosters(t, k, owner, workspace.(string), workforce[0], service, buyer, &licenseLost)
		return
	}
	slotPath := "/artisan/services/" + service.String() + "/slots"
	request := map[string]any{"version": 1, "region": "NG-LA", "starts_at": time.Now().UTC().Add(time.Hour), "time_zone": "Africa/Lagos"}
	if recurringCrew {
		request["repeat"] = domainkit.RepeatRule{Count: 2, Frequency: "WEEKLY", Checklist: "Check masonry", SLA: "Within two hours"}
	}
	schedule := func() domaintest.Response { return k.Actor(owner, "POST", slotPath, ids.New().String(), request) }
	slot := schedule()
	expect(slot, 201)
	expect(schedule(), 409)
	available := func(want int) {
		t.Helper()
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/services?q=Wall+Fitting&region=ng-la&mode=BOOKING&available=true&collection=finishing&service_type_id="+typ.String(), "", nil)
		expect(r, 200)
		if len(r.Items()) != want || len(r.Data()["category_facets"].([]any)) != want || strings.Contains(string(r.Raw), workspace.(string)) {
			t.Fatal(string(r.Raw))
		}
	}
	available(1)
	exerciseServicePreview(t, k, buyer, service, "BOOKING_ESTIMATE")
	for filter, want := range map[string]int{"attribute_filter=%7B%22recurring_available%22%3Atrue%7D": 1, "attribute_filter=%7B%22recurring_available%22%3Afalse%7D": 0, "min_price_minor=150000&max_price_minor=150000&skill=repairs&min_capacity=1": 1, "min_price_minor=150001": 0, "max_price_minor=149999": 0, "min_rating=5": 0, "min_capacity=2": 0, "skill=roofing": 0} {
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/services?available=true&service_type_id="+typ.String()+"&"+filter, "", nil)
		expect(r, 200)
		if len(r.Items()) != want {
			t.Fatal(filter, string(r.Raw))
		}
	}
	slotID := ids.MustParse(slot.Data()["id"].(string))
	call := func(buyer ids.ID, path string, input domainkit.BookingInput) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+path, ids.New().String(), domainkit.BuyerBooking{BookingInput: input, Buyer: buyer})
	}
	hold := domainkit.BookingInput{Service: service, Revision: 1, Slot: slotID, Property: "RESIDENTIAL"}
	type outcome struct {
		buyer ids.ID
		resp  domaintest.Response
	}
	results := make(chan outcome, 20)
	for range 20 {
		go func() { buyer := ids.New(); results <- outcome{buyer, call(buyer, "hold", hold)} }()
	}
	var winner outcome
	for range 20 {
		x := <-results
		if x.resp.Status == 200 {
			if !winner.buyer.IsZero() {
				t.Fatal("double booked")
			}
			winner = x
		} else {
			expect(x.resp, 409)
		}
	}
	expect(winner.resp, 200)
	available(0)
	exec("UPDATE artisan_service_bookings SET expires_at=now()-interval '1 minute'")
	second := call(buyer, "hold", hold)
	expect(second, 200)
	accept := domainkit.BookingInput{Digest: second.Data()["digest"].(string), Version: 1}
	path := second.Data()["id"].(string)
	expect(call(winner.buyer, path+"/accept", accept), 404)
	revoked.Store(true)
	expect(call(buyer, path+"/accept", accept), 409)
	revoked.Store(false)
	accepted := call(buyer, path+"/accept", accept)
	expect(accepted, 200)
	wantSource := "BOOKING"
	if recurringCrew {
		wantSource = "RECURRING"
	}
	if origin := jobSourceView(t, k, owner, path, 200); origin["source"] != wantSource || origin["request_id"] != nil || origin["booking_id"] != path || origin["approval_by"] != "MARKETPLACE_CUSTOMER" {
		t.Fatal(origin)
	}
	expect(call(buyer, path+"/accept", accept), 409)
	if team {
		exerciseCrewLifecycle(t, k, owner, workspace.(string), category, path, buyer, &licenseLost, plan, stale, recurringCrew, compensation, projectPayments)
		return
	}
	originalTime := request["starts_at"]
	request["starts_at"] = time.Now().UTC().Add(48 * time.Hour)
	request["repeat"] = domainkit.RepeatRule{Count: 3, Frequency: "WEEKLY", Checklist: "Check masonry", SLA: "Within two hours"}
	recurring := schedule()
	expect(recurring, 201)
	expect(schedule(), 409)
	seriesHold := hold
	seriesHold.Slot = ids.MustParse(recurring.Data()["id"].(string))
	contract := call(buyer, "hold", seriesHold)
	expect(contract, 200)
	if !strings.Contains(string(contract.Raw), `"total_minor":450000`) {
		t.Fatal(string(contract.Raw))
	}
	expect(call(winner.buyer, "hold", seriesHold), 409)
	key := contract.Data()["id"].(string)
	consent := domainkit.BookingInput{Version: 1, Digest: contract.Data()["digest"].(string)}
	expect(call(buyer, key+"/accept", consent), 200)
	expect(call(buyer, key+"/accept", consent), 409)
	countState := func(state string, want int) {
		var n int
		if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM artisan_service_bookings WHERE contract_id=$1 AND state=$2", key, state).Scan(&n); err != nil || n != want {
			t.Fatalf("%s count %d want %d %v", state, n, want, err)
		}
	}
	countState("CONFIRMED", 3)
	contractPath := "/vendor-artisan/contracts/" + key + "/"
	readContract := func(who ids.ID) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, "GET", contractPath+"occurrences", "", nil)
	}
	expect(readContract(ids.New()), 404)
	data := readContract(buyer)
	expect(data, 200)
	if !strings.Contains(string(data.Raw), consent.Digest) || !strings.Contains(string(data.Raw), `"time_zone":"Africa/Lagos"`) || strings.Count(string(data.Raw), "payment_state") != 3 {
		t.Fatal(string(data.Raw))
	}
	expect(k.Actor(owner, "GET", "/artisan/contracts/"+key+"/occurrences", "", nil), 200)
	agreement := domainkit.ContractDecision{Buyer: buyer, ContractAction: domainkit.ContractAction{Version: 1, Digest: consent.Digest, Reason: "Agreed break in service"}}
	manageAgreement := func(action, replay string) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", contractPath+action, replay, agreement)
	}
	pauseID := ids.New().String()
	expect(manageAgreement("pause", pauseID), 200)
	expect(manageAgreement("pause", pauseID), 200)
	expect(manageAgreement("resume", ids.New().String()), 409)
	agreement.Version = 2
	expect(manageAgreement("resume", ids.New().String()), 200)
	request["starts_at"] = time.Now().UTC().Add(22 * 24 * time.Hour)
	successor := schedule()
	expect(successor, 201)
	nextHold := seriesHold
	nextHold.Slot = ids.MustParse(successor.Data()["id"].(string))
	next := call(buyer, "hold", nextHold)
	expect(next, 200)
	nextID := ids.MustParse(next.Data()["id"].(string))
	nextDigest := next.Data()["digest"].(string)
	exerciseContractQuote(t, k, owner, buyer, nextID, nextDigest)
	agreement.Version = 3
	agreement.Next = &nextID
	agreement.NextDigest = consent.Digest
	expect(manageAgreement("renew", ids.New().String()), 409)
	agreement.NextDigest = nextDigest
	expect(manageAgreement("renew", ids.New().String()), 200)
	if !strings.Contains(string(readContract(buyer).Raw), nextID.String()) {
		t.Fatal("missing renewal")
	}

	exec("UPDATE artisan_service_slots SET starts_at=now()-interval '2 hours',ends_at=now()-interval '1 hour' WHERE id=$1", seriesHold.Slot)
	checkCalendar := prepareSlotExpiry(t, k, owner, service, seriesHold.Slot)
	var future string
	if err := k.RT.Pool.QueryRow(ctx, "SELECT id::text,digest FROM artisan_service_bookings WHERE contract_id=$1 AND id<>$1 LIMIT 1", key).Scan(&future, &consent.Digest); err != nil {
		t.Fatal(err)
	}
	consent.Version = 2
	expect(call(buyer, future+"/cancel", consent), 200)
	countState("CANCELLED", 2)
	for range 2 {
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	checkCalendar()
	var missed int
	if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM artisan_occurrence_alerts WHERE booking_id=$1 AND kind='MISSED'", key).Scan(&missed); err != nil || missed != 1 {
		t.Fatalf("missed alerts %d, %v", missed, err)
	}

	countState("CONFIRMED", 1)
	recoverAction := func(action string, version int64, digest string) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+key+"/visit/"+action, ids.New().String(), domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: version, Detail: "Review missed appointment", Digest: digest}})
	}
	quotedServiceCall(t, k, buyer, "occurrences/"+key+"/report-missed", ids.New().String(), domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 2, Detail: "No worker attended"}}, 200)
	propose := func(version int64, start time.Time) domaintest.Response {
		return k.Actor(owner, "POST", "/artisan/bookings/"+key+"/visit/propose-return", ids.New().String(), domainkit.VisitInput{Version: version, Start: &start, Detail: "Replacement visit without additional cost"})
	}
	expect(propose(3, originalTime.(time.Time)), 409)
	replacement := time.Now().UTC().Add(24 * time.Hour)
	expect(propose(3, replacement), 200)
	getProposal := func() string {
		var hash string
		if err := k.RT.Pool.QueryRow(ctx, "SELECT digest FROM artisan_return_visits WHERE booking_id=$1 AND state='PENDING'", key).Scan(&hash); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	oldHash := getProposal()
	pending := readContract(buyer)
	if !strings.Contains(string(pending.Raw), oldHash) || !strings.Contains(string(pending.Raw), `"missed_count":1`) {
		t.Fatal("missing replacement offer or prior missed visit", string(pending.Raw))
	}
	expect(recoverAction("decline-return", 4, oldHash), 200)
	expect(propose(5, replacement.Add(time.Hour)), 200)
	expect(recoverAction("accept-return", 6, oldHash), 409)
	expect(recoverAction("accept-return", 6, getProposal()), 200)
	expect(recoverAction("authorize", 7, ""), 409)
	countState("CONFIRMED", 1)
	delete(request, "repeat")
	request["starts_at"] = originalTime
	// A separately published quote-only offer shares the same worker calendar.
	quoteService := ids.New()
	payload["mode"] = "QUOTE"
	payload["price_model"] = "QUOTE_ONLY"
	payload["rate_minor"] = 0
	exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$4,$5 FROM s`, quoteService, workspace, typ, payload, owner)
	exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('c',64),$4,'KEEP')`, quoteService, policy, c, ids.New())
	exerciseServicePreview(t, k, buyer, quoteService, "QUOTE_ONLY")
	job := func(actor ids.ID, tail string, body any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "POST", "/vendor-artisan/job-requests"+tail, ids.New().String(), body)
	}
	demand := domainkit.BuyerDemand{Buyer: buyer, JobDemand: domainkit.JobDemand{Service: quoteService, Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Repair rear wall", Access: "Ground floor", Deadline: time.Now().UTC().Add(8 * time.Hour)}}
	if !team {
		managedBusinessFixture(t, k, domainkit.ManagedService, domainkit.ManagedTerms{SourceVersion: 1, Listing: quoteService, Revision: 1, Currency: "NGN", Amount: 200000, Deadline: demand.Deadline, Scope: demand.Description, Region: demand.Region, PropertyType: demand.Property}, owner)
	}
	if !team && !urgent {
		exerciseServiceClarifications(t, k, owner, workspace.(string), demand)
	}
	var triage *intakeCheck
	if !urgent && !team {
		triage = exerciseTriage(t, k, &demand, job)
	}
	expect(job(winner.buyer, "", demand), 404)
	opened := job(buyer, "", demand)
	expect(opened, 200)
	if !strings.Contains(string(opened.Raw), demand.Access) {
		t.Fatal("buyer snapshot lost access requirements")
	}
	if triage != nil {
		triage.privateScope(t, opened)
		expect(job(buyer, "", demand), 409)
	}
	if v := jobSourceView(t, k, owner, opened.Data()["id"].(string), 200); v["source"] != "MARKETPLACE" || v["approval_by"] != "MARKETPLACE_CUSTOMER" {
		t.Fatal(v)
	}
	requestPath := "/" + opened.Data()["id"].(string)
	post := func(action string, body any) domaintest.Response {
		return k.Actor(owner, "POST", "/artisan/job-requests"+requestPath+"/"+action, ids.New().String(), body)
	}
	estimate := domainkit.JobEstimate{Scope: "Repair wall", Exclusions: "Painting", Warranty: "30 days", WarrantyDays: 30, Start: request["starts_at"].(time.Time), Duration: 30, Zone: "Africa/Lagos", Until: time.Now().UTC().Add(time.Minute * 30), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Joint repairs", Unit: "hours", Quantity: 2, Rate: 10000}, {Kind: "MATERIAL", Description: "Mortar mix", Unit: "bag", Quantity: 1, Rate: 1000}}}
	quote := func(version int) domaintest.Response {
		return post("quotes", map[string]any{"version": version, "estimate": estimate})
	}
	expect(quote(1), 409)
	expect(post("assess", map[string]any{"version": 1, "detail": "Needs repointing"}), 200)
	expect(quote(2), 400)
	estimate.Lines[1].Brand = "Example"
	estimate.Lines[1].Grade = "M5"
	priced := quote(2)
	expect(priced, 200)
	inbox := k.Actor(owner, "GET", "/artisan/job-requests?workspace_id="+workspace.(string), "", nil)
	expect(inbox, 200)
	if triage != nil {
		triage.privateScope(t, priced, inbox)
	}
	if strings.Contains(string(priced.Raw), demand.Access) || strings.Contains(string(inbox.Raw), demand.Access) {
		t.Fatal("private access escaped into provider quote")
	}
	pricePath := "/finance/fee-preview?kind=ARTISAN_SERVICE&preview_id=" + priced.Data()["quotes"].([]any)[0].(map[string]any)["id"].(string)
	if !urgent && !team {
		cost := k.Actor(owner, "GET", pricePath, "", nil)
		expect(cost, 200)
		if cost.Data()["fee_minor"] != float64(225) || cost.Data()["tax_minor"] != float64(105) || cost.Data()["after_fee_minor"] != float64(20775) {
			t.Fatalf("component preview %s", cost.Raw)
		}
	}
	digest := func(r domaintest.Response) string {
		return r.Data()["quotes"].([]any)[0].(map[string]any)["digest"].(string)
	}
	decision := domainkit.BuyerJobDecision{Buyer: buyer, JobDecision: domainkit.JobDecision{Version: 3, Digest: digest(priced)}}
	confirm := func() domaintest.Response { return job(buyer, requestPath+"/accept", decision) }
	expect(confirm(), 409)
	estimate.Start = estimate.Start.Add(2 * time.Hour)
	var revised domaintest.Response
	var alternative string
	if !urgent && !team {
		if trade {
			estimate.Milestone = "Repoint rear wall"
			expect(quote(3), 400)
		}
		estimate.Steps = []string{"Prepare surface", "Repoint joints"}
		premium := estimate
		premium.Scope = "Repair wall with repellent sealant"
		premium.Lines = append(append([]domainkit.QuoteItem{}, estimate.Lines...), domainkit.QuoteItem{Kind: "MATERIAL", Description: "Sealant", Quantity: 1, Rate: 1000, Brand: "Example", Grade: "X3", Unit: "litre"})
		issue := func(options ...domainkit.JobEstimate) domaintest.Response {
			return post("quotes", map[string]any{"version": 3, "estimate": premium, "alternatives": options})
		}
		invalid := estimate
		invalid.Until = invalid.Until.Add(time.Minute)
		expect(issue(invalid), 400)
		expect(issue(premium), 400)
		expect(issue(estimate, estimate, estimate), 400)
		revised = issue(estimate)
		expect(revised, 200)
		options := revised.Data()["quotes"].([]any)
		if len(options) != 3 {
			t.Fatal("missing option history", string(revised.Raw))
		}
		primary, alt := options[0].(map[string]any), options[1].(map[string]any)
		if primary["option_group_id"] == nil || primary["option_group_id"] != alt["option_group_id"] || primary["option_number"] != float64(1) || alt["option_number"] != float64(2) || primary["total_minor"] != float64(22000) || alt["total_minor"] != float64(21000) || primary["digest"] == alt["digest"] {
			t.Fatal("inconsistent alternative estimates", string(revised.Raw))
		}
		alternative = alt["digest"].(string)
		family := "ARTISAN_SERVICE"
		if trade {
			expect(k.Actor(owner, "GET", "/finance/fee-preview?kind=ARTISAN_SERVICE&preview_id="+alt["id"].(string), "", nil), 404)
			family = "ARTISAN_TRADE"
		}
		altFee := k.Actor(owner, "GET", "/finance/fee-preview?kind="+family+"&preview_id="+alt["id"].(string), "", nil)
		expect(altFee, 200)
		if altFee.Data()["fee_minor"] != float64(225) {
			t.Fatal("alternative fee basis", string(altFee.Raw))
		}
	} else {
		revised = quote(3)
		expect(revised, 200)
	}
	if !urgent && !team {
		expect(k.Actor(owner, "GET", pricePath, "", nil), 404)
	}
	decision.Version = 4
	expect(confirm(), 409)
	decision.Digest = digest(revised)
	if alternative != "" {
		decision.Digest = alternative
	}
	res := confirm()
	expect(res, 200)
	if res.Data()["accepted_quote_digest"] != decision.Digest {
		t.Fatal("selected option receipt", string(res.Raw))
	}
	if alternative != "" {
		primary := decision
		primary.Digest = digest(revised)
		expect(job(buyer, requestPath+"/accept", primary), 404)
		refreshed := k.Actor(owner, "GET", "/artisan/job-requests?workspace_id="+workspace.(string), "", nil)
		expect(refreshed, 200)
		if !strings.Contains(string(refreshed.Raw), `"accepted_quote_digest":"`+alternative+`"`) {
			t.Fatal("missing selected quote on readback", string(refreshed.Raw))
		}
	}
	if !strings.Contains(string(res.Raw), `"total_minor":21000`) || res.Data()["booking_id"] == nil {
		t.Fatal(string(res.Raw))
	}
	expect(confirm(), 404)
	expect(post("withdraw", map[string]any{"version": 5, "detail": "Too late"}), 409)
	visitID := res.Data()["booking_id"].(string)
	buyerAction := func(action string, version int64, code string) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+visitID+"/visit/"+action, ids.New().String(), domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: version, Code: code}})
	}
	access := func(actor ids.ID, status int) {
		t.Helper()
		r := k.Actor(actor, "GET", "/artisan/jobs/"+visitID+"/access-instructions", "", nil)
		expect(r, status)
		if triage != nil {
			if (status == 200) != strings.Contains(string(r.Raw), triage.private.Serial) {
				t.Fatal("serial visibility", status)
			}
			triage.checkAccess(t, k, actor, visitID, status)
		}
		if (status == 200) != strings.Contains(string(r.Raw), demand.Access) {
			t.Fatal("access instruction disclosure mismatch", status)
		}
	}
	access(owner, 404)
	proofCode := "abcdabcd12341234"
	expect(buyerAction("authorize", 1, proofCode), 409)
	exec("UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", visitID)
	afterArrival := exerciseDelay(t, k, workspace.(string), visitID, owner, buyer)
	arrival := func(actor ids.ID, v int, at time.Time, key string) domaintest.Response {
		return k.Actor(actor, "POST", "/artisan/bookings/"+visitID+"/visit/report-arrival", key, map[string]any{"version": v, "observed_at": at})
	}
	var observed time.Time
	if e := k.RT.Pool.QueryRow(ctx, "SELECT clock_timestamp()-interval '1 second'").Scan(&observed); e != nil {
		t.Fatal(e)
	}

	expect(arrival(k.Account("visitor@example.test"), 1, observed, ids.New().String()), 404)
	expect(arrival(owner, 2, observed, ids.New().String()), 409)
	expect(arrival(owner, 1, observed.Add(time.Minute), ids.New().String()), 409)
	expect(arrival(owner, 1, observed.Add(-time.Hour), ids.New().String()), 409)
	arrivalKey := ids.New().String()
	for range 2 {
		pending := arrival(owner, 1, observed, arrivalKey)
		expect(pending, 200)
		if pending.Data()["status"] != "PENDING" || pending.Data()["received_at"] == nil || pending.Data()["observed_at"] == nil {
			t.Fatal("missing pending arrival report")
		}
	}
	expect(arrival(owner, 1, observed, ids.New().String()), 409)
	afterArrival()
	expect(buyerAction("authorize", 1, proofCode), 200)
	access(owner, 200)
	access(k.Account("otherworkeraccess@example.test"), 404)
	checkIn := func(actor ids.ID, version int, code string) domaintest.Response {
		return k.Actor(actor, "POST", "/artisan/bookings/"+visitID+"/visit/check-in", ids.New().String(), map[string]any{"code": code, "version": version})
	}
	expect(checkIn(k.Account("otherworker@example.test"), 2, proofCode), 404)
	expect(buyerAction("revoke", 2, ""), 200)
	access(owner, 404)
	expect(checkIn(owner, 3, proofCode), 409)
	arrivalDecision := func(want string) {
		t.Helper()
		var status string
		if err := k.RT.Pool.QueryRow(ctx, `SELECT coalesce(d.status,'PENDING') FROM artisan_arrival_reports r LEFT JOIN artisan_arrival_decisions d USING(report_id) WHERE r.booking_id=$1 AND r.worker_id=$2`, visitID, owner).Scan(&status); err != nil || status != want {
			t.Fatalf("arrival decision %s, expected %s, %v", status, want, err)
		}
	}
	arrivalDecision("PENDING")
	expect(buyerAction("authorize", 3, proofCode), 409)
	proofCode = "1234567890abcdef"
	expect(buyerAction("authorize", 3, proofCode), 200)
	expect(checkIn(owner, 4, proofCode), 200)
	arrivalDecision("MATCHED")
	access(owner, 200)
	expect(checkIn(owner, 5, proofCode), 409)
	expect(k.Actor(owner, "POST", "/artisan/bookings/"+visitID+"/visit/start", ids.New().String(), map[string]any{"version": 5, "detail": "Safety checked"}), 400)

	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/download-url") {
			target := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/"), "/download-url")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"media_id": target, "url": "https://storage.example.test/restricted", "method": "GET", "expires_at": time.Now().UTC().Add(time.Minute)}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.MediaRef{ID: ids.MustParse(strings.TrimPrefix(r.URL.Path, "/internal/v1/media/")), OwnerDomain: "artisan", OwnerType: "USER", OwnerID: owner, Class: "IMAGE", Classification: "DOMAIN_RESTRICTED", Status: "READY", ScanStatus: "CLEAN"}})
	}))
	defer media.Close()
	k.RT.Media, err = httpx.NewClient(httpx.ClientConfig{BaseURL: media.URL, Audience: string(platform.MediaDocumentService), Tokens: k.RT.Cfg.Identity.Signer})
	if err != nil {
		t.Fatal(err)
	}
	photo := func(purpose string) ids.ID {
		id := ids.New()
		exec("INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose,booking_id) VALUES($1,$2,$3,$4,$5)", id, workspace, owner, purpose, visitID)
		return id
	}
	if !urgent && !trade && !team && !compensation {
		exerciseOfflineFieldRecords(t, k, owner, visitID, photo)
	}
	var work *domainkit.VisitWork
	if alternative != "" {
		work = &domainkit.VisitWork{Steps: []domainkit.WorkStep{{Name: "Prepare surface", Status: "DONE"}, {Name: "Repoint joints", Status: "DONE"}}, TestResult: "No movement detected", Cleanup: "All debris removed"}
	}
	record := func(action string, version int64, photos ...ids.ID) domaintest.Response {
		input := domainkit.VisitInput{Version: version, Media: photos, Detail: "Wall inspected and site cleared"}
		if action == "submit" {
			input.Work = work
		}
		return k.Actor(owner, "POST", "/artisan/bookings/"+visitID+"/visit/"+action, ids.New().String(), input)
	}
	before := photo("SERVICE_BEFORE")
	expect(record("start", 5, ids.New()), 409)
	expect(record("start", 5, before), 200)
	expect(record("pause", 6), 200)
	expect(record("propose-change", 7), 400)
	change := domainkit.VisitInput{Version: 7, Amount: 3000, Detail: "Add a reinforcement layer", Media: []ids.ID{photo("SERVICE_CHANGE")}}
	expect(k.Actor(owner, "POST", "/artisan/bookings/"+visitID+"/visit/propose-change", ids.New().String(), change), 200)
	expect(record("resume", 8), 409)
	var amendment string
	var revisedAmount int64
	if e := k.RT.Pool.QueryRow(ctx, "SELECT digest,revised_minor FROM artisan_job_changes WHERE booking_id=$1", visitID).Scan(&amendment, &revisedAmount); e != nil || revisedAmount != 24000 {
		t.Fatal(e, revisedAmount)
	}
	approve := func(actor ids.ID, digest string) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "POST", "/vendor-artisan/bookings/"+visitID+"/visit/approve-change", ids.New().String(), domainkit.BuyerVisit{Buyer: actor, VisitInput: domainkit.VisitInput{Version: 8, Digest: digest, Detail: "Additional work accepted"}})
	}
	expect(approve(winner.buyer, amendment), 404)
	expect(approve(buyer, "wrong"), 409)
	expect(approve(buyer, amendment), 200)
	expect(approve(buyer, amendment), 409)
	var lifecycleEvents bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE event_type='artisan.service_quote.locked.v1' AND payload->>'state'='LOCKED')=1
 AND count(*) FILTER(WHERE event_type='artisan.variation.changed.v1' AND payload->>'action'='propose-change')=1
 AND count(*) FILTER(WHERE event_type='artisan.variation.changed.v1' AND payload->>'action'='approve-change')=1
 AND bool_and(payload - 'id' - 'booking_id' - 'version' - 'action' - 'state'='{}'::jsonb)
 FROM outbox_events WHERE aggregate_id=$1 AND event_type IN ('artisan.service_quote.locked.v1','artisan.variation.changed.v1')`, visitID).Scan(&lifecycleEvents); err != nil || !lifecycleEvents {
		t.Fatal("locked price and variations", err)
	}
	expect(record("resume", 9), 200)
	expect(record("submit", 10, before), 409)
	checkout := domainkit.VisitInput{Version: 10, Media: []ids.ID{photo("SERVICE_AFTER")}, Detail: "Wall inspected and site cleared", Work: work}
	expect(k.Actor(owner, "POST", "/artisan/jobs/"+visitID+"/check-out", ids.New().String(), checkout), 200)
	expect(k.Actor(owner, "POST", "/artisan/jobs/"+visitID+"/check-out", ids.New().String(), checkout), 409)
	review := func(action string, version int64, digest string) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+visitID+"/visit/"+action, ids.New().String(), domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: version, Digest: digest, Detail: "Reviewed wall repairs"}})
	}
	report := func() string {
		var hash string
		if e := k.RT.Pool.QueryRow(ctx, "SELECT report_digest FROM artisan_service_bookings WHERE id=$1", visitID).Scan(&hash); e != nil {
			t.Fatal(e)
		}
		return hash
	}
	first := report()
	expect(review("rework", 11, first), 200)
	expect(record("start", 12, before), 409)
	expect(record("start", 12, photo("SERVICE_BEFORE")), 200)
	submission := int64(13)
	if work != nil {
		work.Materials = []domainkit.WorkMaterial{{Name: "Mortar", Unit: "kg", Supplied: 12, Used: 7, Remaining: 4}}
		work.Receipt = true
		work.Steps[1].Status = "PENDING"
		receipt := photo("SERVICE_DURING")
		progress := func(actor ids.ID, media ids.ID) domaintest.Response {
			return k.Actor(actor, "POST", "/artisan/jobs/"+visitID+"/progress", ids.New().String(), domainkit.VisitInput{Version: 13, Work: work, Detail: "Mortar supplied for rework", Media: []ids.ID{media}})
		}
		expect(progress(k.Account("otherprogress@example.test"), receipt), 404)
		expect(progress(owner, receipt), 400)
		work.Materials[0].Remaining = 5
		expect(progress(owner, photo("SERVICE_AFTER")), 409)
		work.Steps[1].Name = "Extra charge"
		expect(progress(owner, receipt), 400)
		work.Steps[1].Name = "Repoint joints"
		expect(progress(owner, receipt), 200)
		expect(progress(owner, photo("SERVICE_DURING")), 409)
		submission++
		after := photo("SERVICE_AFTER")
		expect(record("submit", submission, after), 400)
		work.Receipt = false
		expect(record("submit", submission, after), 400)
		work.Steps[1].Status = "DONE"
		work.Materials[0].Used, work.Materials[0].Remaining = 4, 8
		expect(record("submit", submission, after), 400)
		work.Materials[0].Used, work.Materials[0].Remaining = 10, 2
		work.Cleanup = ""
		expect(record("submit", submission, after), 400)
		work.Cleanup = "Disposed waste safely"
	}
	expect(record("submit", submission, photo("SERVICE_AFTER")), 200)
	committedVersion := int(submission + 2)
	expect(review("accept", submission+1, first), 409)
	readCertificate := func(actor ids.ID) *domainkit.WorkCertificate {
		t.Helper()
		response := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "GET", "/vendor-artisan/bookings", "", nil)
		expect(response, 200)
		var records struct {
			Items []domainkit.Appointment `json:"items"`
		}
		raw, _ := json.Marshal(response.Data())
		if err := json.Unmarshal(raw, &records); err != nil {
			t.Fatal(err)
		}
		for _, entry := range records.Items {
			if entry.ID.String() == visitID {
				if work != nil {
					found := false
					for _, h := range entry.Visit.History {
						if h.Action == "progress" && h.Work != nil && h.Work.Receipt && len(h.Work.Materials) == 1 && h.Work.Materials[0].Remaining == 5 {
							found = true
						}
					}
					if !found {
						t.Fatal("missing cumulative material record")
					}
				}
				return entry.Visit.Certificate
			}
		}
		return nil
	}
	if readCertificate(buyer) != nil {
		t.Fatal("issued before acceptance")
	}
	var milestoneInvoice func() domaintest.Response
	if trade {
		milestoneInvoice = func() domaintest.Response {
			return k.Actor(owner, "POST", "/finance/invoices", ids.New().String(), map[string]any{"workspace_id": workspace, "source": "SERVICE", "source_id": visitID, "due_at": time.Now().UTC().Add(24 * time.Hour)})
		}
		expect(milestoneInvoice(), 409)
	}
	expect(review("accept", submission+1, report()), 200)
	expect(review("accept", submission+1, report()), 409)
	cert := readCertificate(buyer)
	if cert == nil || cert.ReportDigest != report() || cert.Kind != "ARTISAN_WORK_RECORD" || cert.Version != int64(committedVersion) || cert.Authority != "marketplace" || readCertificate(winner.buyer) != nil {
		t.Fatal("certificate did not match authorized report", cert)
	}
	if !team {
		session := ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
		earnings := "/artisan/bookings/" + visitID + "/earnings"
		prepare := func(version int) domaintest.Response {
			return k.ActorSession(owner, session, "POST", earnings, ids.New().String(), map[string]int{"version": version})
		}
		expect(k.Actor(owner, "POST", earnings, ids.New().String(), map[string]int{"version": committedVersion}), 403)
		expect(prepare(committedVersion-1), 409)
		prepared := prepare(committedVersion)
		expect(prepared, 200)
		expect(prepare(committedVersion), 409)
		terms := prepared.Data()
		if trade {
			if terms["model"] != "TRADE_MILESTONE" || terms["milestone"] != estimate.Milestone {
				t.Fatal("trade model mismatch", terms)
			}
			preview := k.Actor(owner, "GET", "/finance/fee-preview?kind=ARTISAN_TRADE&preview_id="+terms["payment_id"].(string), "", nil)
			expect(preview, 200)
			if preview.Data()["fee_minor"] != 255.0 {
				t.Fatal(preview.Data())
			}
			draft := milestoneInvoice()
			expect(draft, 201)
			read := k.Actor(owner, "GET", "/finance/invoices/"+draft.Data()["id"].(string), "", nil)
			expect(read, 200)
			m := read.Data()["schedule"].(map[string]any)
			if m["kind"] != "TRADE_MILESTONE" || m["quote_digest"] != alternative || m["milestone"] != estimate.Milestone || m["report_digest"] != report() || read.Data()["amount_minor"] != 24000.0 {
				t.Fatal(read.Data())
			}
		}
		if terms["labour_minor"] != 23000.0 || terms["materials_minor"] != 1000.0 {
			t.Fatal(terms)
		}
		pay := func(actor ids.ID, method string, b any) domaintest.Response {
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, method, "/vendor-artisan/bookings/"+visitID+"/payment", ids.New().String(), b)
		}
		expect(pay(winner.buyer, "GET", nil), 404)
		expect(pay(buyer, "GET", nil), 200)
		q := domainkit.BookingBacking{Booking: ids.MustParse(visitID), Quote: ids.MustParse(terms["payment_id"].(string)), Buyer: buyer, Agreement: terms["agreement_digest"].(string), Terms: strings.Repeat("a", 64), Labour: 23000, Materials: 1000, Amount: 24100, Fee: 1000, Tax: 100, Currency: "NGN", State: "READY"}
		status.Store(q)
		consent := domainkit.BookingConsent{Payment: q.Quote, Amount: 24100, Terms: strings.Repeat("b", 64), Authorize: true}
		expect(pay(buyer, "POST", consent), 409)
		consent.Terms = q.Terms
		if trade {
			expect(pay(buyer, "POST", consent), 409)
			q.Model = "TRADE_MILESTONE"
			status.Store(q)
		}
		expect(pay(winner.buyer, "POST", consent), 404)
		expect(pay(buyer, "POST", consent), 200)
		expect(pay(buyer, "POST", consent), 409)
		intent, allocation := ids.New(), ids.New()
		q.Intent, q.Allocation, q.State = &intent, &allocation, "VERIFIED_SUCCESS"
		check := func(expected string) {
			t.Helper()
			status.Store(q)
			exec("UPDATE artisan_booking_payments SET next_check=now() WHERE id=$1", q.Quote)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			result := pay(buyer, "GET", nil)
			expect(result, 200)
			if result.Data()["state"] != expected {
				t.Fatal(result.Data(), expected)
			}
		}
		check("PENDING")
		q.Funded, q.Protected = true, true
		q.Lines = []domainkit.BookingLine{{ID: ids.New(), Amount: 22000, Released: 20000}, {ID: ids.New(), Amount: 1000, Released: 0}}
		check("FUNDED")
		reportPayment := func() map[string]any {
			t.Helper()
			r := k.Actor(owner, "GET", "/dashboard?workspace_id="+workspace.(string)+"&view=ARTISAN", "", nil)
			expect(r, 200)
			return r.Data()["metrics"].(map[string]any)
		}
		if r := reportPayment()["releases"].(map[string]any); r["released_minor"] != 20000.0 || r["unreleased_minor"] != 3000.0 || r["known_components"] != 1.0 {
			t.Fatal("partial release mismatch", r)
		}
		q.Lines[1].ID = q.Lines[0].ID
		check("FUNDED")
		if r := reportPayment()["releases"].(map[string]any); r["released_minor"] != nil || r["unreleased_minor"] != nil || r["missing_components"] != 1.0 {
			t.Fatal("ambiguous lines counted", r)
		}
		q.Lines[1].ID = ids.New()
		q.Refunded, q.Protected = 2000, false
		check("REVIEW")
		q.Refunded = q.Amount
		check("REFUNDED")
		var ok bool
		if err := k.RT.Pool.QueryRow(ctx, "SELECT verified_minor=24100 AND refunded_minor=24100 AND fee_minor=1000 FROM provider_commercial_sources WHERE source='SERVICE' AND source_id=$1", q.Booking).Scan(&ok); err != nil || !ok {
			t.Fatal("unreconciled service payment", err)
		}
		q.Reversed, q.Funded, q.Refunded = true, false, 0
		check("REVIEW")
		check("REVIEW")
		if r := reportPayment()["financial"].(map[string]any); r["verified_minor"] != 0.0 || r["gross_minor"] != 0.0 || r["payment_reviews"] != 1.0 || r["reversed_components"] != 1.0 {
			t.Fatal("reversed service still counted", r)
		}
		if err := k.RT.Pool.QueryRow(ctx, "SELECT NOT eligible AND verified_minor=0 AND source_state='PAYMENT_REVERSED' FROM provider_commercial_sources WHERE source='SERVICE' AND source_id=$1", q.Booking).Scan(&ok); err != nil || !ok {
			t.Fatal("reversed service still eligible", err)
		}
		expect(prepare(committedVersion), 409)
	}

	evidence := func(actor ids.ID, index int) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "POST", "/vendor-artisan/bookings/"+visitID+"/evidence", ids.New().String(), domainkit.VisitPhoto{Version: 6, Index: index})
	}
	expect(evidence(winner.buyer, 0), 404)
	expect(evidence(buyer, 1), 404)
	expect(evidence(buyer, 0), 200)
	calendar := k.Actor(owner, "GET", "/artisan/bookings?workspace_id="+workspace.(string), "", nil)
	expect(calendar, 200)
	if !strings.Contains(string(calendar.Raw), "ACTIVE") || strings.Contains(string(calendar.Raw), before.String()) {
		t.Fatal(string(calendar.Raw))
	}
	if !urgent {
		exerciseInvoicePeriod(t, k, owner, nextID, buyer, workspace.(string), &status, &paymentObserved, wallet)
		if !trade {
			exerciseOccurrenceChange(t, k, owner, buyer, nextID)
		}
		exerciseQuotedTermination(t, k, buyer, nextID, nextDigest)
		if !trade {
			exerciseRecurringDispute(t, k, buyer, nextID, &status)
		}
		if !trade {
			exerciseServiceAddons(t, k, owner, buyer, quoteService)
		}
	}
	exec("UPDATE provider_role_grants SET state='PAUSED' WHERE id=$1", role)
	accept.Version = 2
	expect(call(buyer, path+"/cancel", accept), 200)
	expect(call(buyer, "hold", hold), 409)
	if !urgent && !trade && !team && !compensation {
		exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,2,now(),'{"retired":false}',repeat('b',64),$3,$4)`, ids.New(), typ, ids.New(), ids.New())
		for range 2 {
			if e := k.App.Sweep(t.Context()); e != nil {
				t.Fatal(e)
			}
		}
		var current string
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT state FROM artisan_services WHERE id=$1", service).Scan(&current); e != nil || current != "PAUSED" {
			t.Fatal("obsolete service review", current, e)
		}
	}
}
