package integration

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type testInsurer struct {
	reply       atomic.Value
	institution ids.ID
	award       atomic.Value
}

func (d *testInsurer) Reconcile(_ context.Context, q usecases.Referral) (usecases.InsurerDecision, error) {
	r := usecases.InsurerDecision{Claim: q.Claim, Policy: q.Policy, Digest: q.Digest, State: "AWAITING_PAYMENT_CONFIRMATION", DecisionRef: "claim-decision", SettlementRef: "unconfirmed-settlement", Detail: "Inspection complete, repair authorized."}
	switch d.reply.Load() {
	case "OUTAGE":
		return usecases.InsurerDecision{}, errors.New("insurer unavailable")
	case "DIGEST":
		r.Digest = "substituted"
	case "POLICY":
		r.Policy = ids.New()
	case "CLAIM":
		r.Claim = ids.New()
	case "PAID":
		r.State = "PAID"
	case "EMPTY":
		r.SettlementRef = "   "
	case "SETTLEMENT", "FOREIGN_CLAIMANT", "FOREIGN_ISSUER", "EXCESS":
		var who struct {
			Claimant ids.ID `json:"claimant"`
			Role     string `json:"claimant_domain"`
		}
		if e := json.Unmarshal(q.Scope, &who); e != nil {
			return r, e
		}
		if d.reply.Load() == "FOREIGN_CLAIMANT" {
			who.Claimant = ids.New()
		}
		a := domainkit.ClaimAward{Claim: q.Claim, Policy: q.Policy, Verification: q.Verification, Claimant: who.Claimant, ClaimantRole: who.Role, ReferralDigest: q.Digest,
			DecisionRef: r.DecisionRef, SettlementRef: r.SettlementRef, InsurerRef: "Insurance Test", Provider: d.institution, Amount: 12000, Currency: "NGN"}
		if d.reply.Load() == "EXCESS" {
			a.Amount = 30001
		}
		if d.reply.Load() == "FOREIGN_ISSUER" {
			a.InsurerRef = "Other company"
		}
		r.Award = &a
		d.award.Store(a)
	case "PENDING":
		r.State = "PENDING"
	case "INSPECTION":
		r.State = "INSPECTION"
		r.DecisionRef = "inspection-reference"
		r.Detail = "Inspect window on site."
		r.SettlementRef = ""
	case "REPAIR", "REPLACEMENT":
		r.State = d.reply.Load().(string)
		if r.State == "REPLACEMENT" && (q.FollowUp == nil || q.FollowUp.State != "DISPUTED" || q.FollowUp.DisputedWork != "work-REPAIR") {
			return r, errors.New("missing claimant dispute")
		}
		r.DecisionRef = "order-" + r.State
		r.SettlementRef = ""
	case "DONE", "STALE_WORK", "REUSED", "BAD_REF":
		if q.FollowUp == nil {
			return r, errors.New("missing insurer work authorization")
		}
		w := q.FollowUp
		r.State = "AWAITING_CONFIRMATION"
		r.Detail = "Insurer supplied the completed work evidence."
		r.DecisionRef = "report-" + w.State
		r.SettlementRef = ""
		digest := strings.Repeat("a", 64)
		if w.State == "REPLACEMENT" && d.reply.Load() != "REUSED" {
			digest = strings.Repeat("b", 64)
		}
		r.Work = &usecases.InsurerWork{Authorization: w.DecisionRef, Reference: "work-" + w.State, Remedy: w.State, CompletedAt: time.Now().UTC(), EvidenceDigest: digest}
		if d.reply.Load() == "STALE_WORK" {
			r.Work.CompletedAt = time.Now().Add(-24 * time.Hour)
		}
		if d.reply.Load() == "BAD_REF" {
			r.Work.Authorization = "substituted"
		}
	case "DECLINED":
		r.State = "DECLINED"
		r.DecisionRef = "decline-reference"
		r.Detail = "Incident outside policy scope."
		r.SettlementRef = ""
	}
	return r, nil
}

func TestProviderCoverage(t *testing.T) {
	for _, name := range []string{"pending", "authority", "work"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			proofs := map[string]map[string]any{}
			var revoke, substitute atomic.Bool
			verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == "" {
					t.Error("unsigned call")
				}
				w.Header().Set("Content-Type", "application/json")
				data := map[string]any{}
				switch {
				case r.Method == "POST" && r.URL.Path == "/internal/v1/verifications":
					if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
						t.Error(err)
						return
					}
					id := ids.New().String()
					data["verification_id"] = id
					proofs[id] = data
				case r.Method == "GET":
					for k, v := range proofs[strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")] {
						data[k] = v
					}
					data["status"] = "VERIFIED"
					data["expires_at"] = time.Now().UTC().AddDate(0, 3, 0)
					if data["verification_type"] == "INSURANCE_COVER" {
						if revoke.Load() {
							data["status"] = "REVOKED"
						}
						if substitute.Load() {
							data["caller_reference"] = "insurance:OTHER"
						}
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer verify.Close()
			t.Setenv("VERIFICATION_SERVICE_URL", verify.URL)
			insurer := &testInsurer{institution: ids.New()}
			var outcome atomic.Value
			var sends atomic.Int32
			receipt := ids.New()
			var paid atomic.Value
			confirmation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				a, ok := insurer.award.Load().(domainkit.ClaimAward)
				if !ok || r.Header.Get("Authorization") == "" {
					t.Error("premature or unsigned settlement request")
					http.Error(w, "unavailable", http.StatusServiceUnavailable)
					return
				}
				path := "/internal/v1/claim-settlements/" + a.Claim.String()
				check := domainkit.ClaimSettlementCheck{Provider: a.Provider, Digest: a.Digest()}
				paidAt := paid.Load().(time.Time)
				result := domainkit.ClaimSettlementReceipt{ID: receipt, Claim: a.Claim, Provider: a.Provider, State: "SETTLED", Digest: check.Digest, Evidence: strings.Repeat("b", 64), SettledAt: paidAt}
				switch r.Method {
				case "POST":
					sends.Add(1)
					var body domainkit.ClaimSettlementCheck
					if e := json.NewDecoder(r.Body).Decode(&body); e != nil || body != check || r.URL.Path != path+"/reconcile" || r.Header.Get("Idempotency-Key") != "claim-settlement:"+a.Claim.String() {
						t.Error("incorrect claim scope", e)
					}
				case "GET":
					if r.URL.Path != path {
						t.Error("unexpected status path")
					}
					if outcome.Load() == "STALE" {
						result.ID = ids.New()
					}
				default:
					t.Error("unexpected method")
				}
				switch outcome.Load() {
				case "OUTAGE":
					http.Error(w, "offline", http.StatusServiceUnavailable)
					return
				case "MISMATCH":
					result.Digest = strings.Repeat("a", 64)
				case "PENDING":
					result.State = "PENDING"
				case "OLD":
					result.SettledAt = paidAt.Add(-24 * time.Hour)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
			}))
			defer confirmation.Close()
			t.Setenv("PAYMENT_SERVICE_URL", confirmation.URL)
			k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
				rt.Cfg.Loader = config.New()
				if name != "pending" {
					return usecases.NewWithInsurer(rt, insurer)
				}
				return usecases.New(rt)
			})
			seed, e := catalogue.Open()
			if e != nil {
				t.Fatal(e)
			}
			if _, e = seed.Apply(ctx, k.RT.Pool); e != nil {
				t.Fatal(e)
			}
			buyer := ids.New()
			booking := seedRentalOperator(t, k, buyer, time.Now().UTC().Add(-1*time.Hour), proofs, "EMPLOYEE", "PUBLIC_LIABILITY")
			var owner, worker, workspace, member ids.ID
			if e = k.RT.Pool.QueryRow(ctx, "SELECT invited_by,account_id,workspace_id,id FROM provider_staff").Scan(&owner, &worker, &workspace, &member); e != nil {
				t.Fatal(e)
			}
			expect := func(r domaintest.Response, want int) map[string]any {
				t.Helper()
				if r.Status != want {
					t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
				}
				return r.Data()
			}
			call := func(who ids.ID, method, path string, body any) domaintest.Response {
				return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, method, "/vendor-artisan"+path, ids.New().String(), body)
			}
			actor := func(who ids.ID, path string, body any) domaintest.Response {
				return k.Actor(who, "POST", path, ids.New().String(), body)
			}
			employee, company, picture := ids.New(), ids.New(), ids.New()
			k.Media.Reply = func(c domaintest.Call) (int, any) {
				id := strings.TrimPrefix(c.Path, "/internal/v1/media/")
				kind, who, class := "USER", worker, "VERIFICATION_DOCUMENT"
				if id == company.String() {
					kind, who = "BUSINESS", workspace
				}
				if id == picture.String() {
					class = "IMAGE"
				}
				return 200, map[string]any{"media_id": id, "owner_domain": "artisan", "owner_type": kind, "owner_id": who, "media_class": class, "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
			}
			const policies = "/insurance/policies"
			authorize := func() domaintest.Response {
				return call(buyer, "POST", "/bookings/"+booking.String()+"/visit/authorize", domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 1, Code: "1234567890abcdef"}})
			}
			expect(authorize(), 409)
			in := map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": "artisan/manpower-property-support/equipment-operators", "membership_id": member, "cover_kind": "EMPLOYEE", "issuer": "Insurance Test", "policy_number": "ABC-123", "limit_minor": 30000, "currency": "NGN", "exclusions": "Off-site work", "starts_at": time.Now().UTC().Add(-24 * time.Hour), "ends_at": time.Now().UTC().AddDate(0, 1, 0), "media_id": employee}
			expect(actor(worker, policies, in), 400)
			in["role"] = "ARTISAN"
			expect(actor(owner, policies, in), 404)
			in["media_id"] = company
			expect(actor(worker, policies, in), 403)
			in["media_id"] = employee
			substitute.Store(true)
			expect(actor(worker, policies, in), 409)
			substitute.Store(false)
			emp := expect(actor(worker, policies, in), 202)["id"]
			expect(authorize(), 409)
			delete(in, "membership_id")
			in["cover_kind"] = "PUBLIC_LIABILITY"
			in["media_id"] = company
			pub := expect(actor(owner, policies, in), 202)["id"]
			expect(authorize(), 200)
			revoke.Store(true)
			denied := actor(worker, "/artisan/bookings/"+booking.String()+"/visit/check-in", map[string]any{"code": "1234567890abcdef", "version": 2})
			expect(denied, 409)
			if !strings.Contains(string(denied.Raw), "COVERAGE_REQUIRED") {
				t.Fatalf("wrong dispatch rejection: %s", denied.Raw)
			}
			revoke.Store(false)
			var caseID ids.ID
			if e = k.RT.Pool.QueryRow(ctx, "SELECT admin_case_id FROM provider_eligibility_reviews").Scan(&caseID); e != nil {
				t.Fatal(e)
			}
			oversight := "/vendor-artisan/admin/roles/" + caseID.String() + "/oversight"
			expect(k.Service(platform.MarketplaceService, ids.Nil, "GET", oversight, "", nil), 403)
			scope := k.Service(platform.AdminService, ids.Nil, "GET", oversight, "", nil)
			view := expect(scope, 200)
			if len(view["workers"].([]any)) != 1 || len(view["cover"].([]any)) != 1 || strings.Contains(string(scope.Raw), "ABC-123") || strings.Contains(string(scope.Raw), employee.String()) {
				t.Fatal(string(scope.Raw))
			}
			leak := k.Actor(owner, "GET", policies, "", nil)
			expect(leak, 200)
			if strings.Contains(string(leak.Raw), emp.(string)) {
				t.Fatal("employer saw personal policy")
			}
			report := map[string]any{"reason": "PROPERTY_DAMAGE", "detail": "Damage during lifting", "occurred_at": time.Now().UTC(), "evidence_media_ids": []ids.ID{picture}}
			staffPath := "/artisan/jobs/" + booking.String() + "/incidents"
			expect(actor(owner, staffPath, report), 403)
			staffIncident := expect(actor(worker, staffPath, report), 202)["id"]
			report["source_kind"] = "BOOKING"
			report["source_id"] = booking
			report["evidence_media_ids"] = []ids.ID{ids.New()}
			expect(call(ids.New(), "POST", "/incidents", report), 404)
			incident := expect(call(buyer, "POST", "/incidents", report), 202)["id"]
			list := call(buyer, "GET", "/complaints", nil)
			expect(list, 200)
			if strings.Contains(string(list.Raw), emp.(string)) || strings.Contains(string(list.Raw), "ABC-123") || !strings.Contains(string(list.Raw), pub.(string)) || strings.Contains(string(list.Raw), staffIncident.(string)) {
				t.Fatalf("bad disclosure: %s", list.Raw)
			}
			claim := map[string]any{"policy_id": emp, "incident_id": incident, "requested_remedy": "REPAIR", "detail": "Repair the broken window"}
			const claims = "/insurance/claims"
			expect(call(buyer, "POST", claims, claim), 404)
			claim["policy_id"] = pub
			expect(call(ids.New(), "POST", claims, claim), 404)
			revoke.Store(true)
			expect(call(buyer, "POST", claims, claim), 409)
			revoke.Store(false)
			substitute.Store(true)
			expect(call(buyer, "POST", claims, claim), 409)
			substitute.Store(false)
			id := expect(call(buyer, "POST", claims, claim), 202)["id"].(string)
			base := claims + "/" + id
			assertClosureGuard(t, k, workspace, "ARTISAN", "INSURANCE_CLAIM", id, true)
			expect(call(buyer, "POST", claims, claim), 404)
			expect(call(ids.New(), "GET", base, nil), 404)
			expect(k.Actor(owner, "GET", base, "", nil), 404)
			expect(call(buyer, "POST", base+"/evidence", map[string]any{"version": 1, "detail": "Broken glass photo", "evidence_media_ids": []ids.ID{ids.New()}}), 202)
			expect(call(buyer, "POST", base+"/refer", map[string]any{"version": 1}), 409)
			state := expect(call(buyer, "POST", base+"/refer", map[string]any{"version": 2}), 202)["state"]
			if name == "pending" && state != "EXTERNAL_ACTIVATION_PENDING" || name == "authority" && state != "REFERRED" {
				t.Fatal(state)
			}
			expect(call(buyer, "POST", base+"/record-outcome", map[string]any{"version": 3, "state": "PAID"}), 400)
			if name == "work" {
				step := func(v int, variant, want string, ok bool) map[string]any {
					t.Helper()
					insurer.reply.Store(variant)
					expect(call(buyer, "POST", base+"/record-outcome", map[string]any{"version": v}), 202)
					if err := k.App.Sweep(ctx); (err == nil) != ok {
						t.Fatalf("%s: %v", variant, err)
					}
					info := expect(call(buyer, "GET", base, nil), 200)
					if info["state"] != want || info["payment_receipt"] != nil || info["warranty_preserved"] != true {
						t.Fatal("unexpected claim change", info)
					}
					assertClosureGuard(t, k, workspace, "ARTISAN", "INSURANCE_CLAIM", id, true)
					return info
				}
				step(3, "INSPECTION", "INSPECTION", true)
				step(4, "REPAIR", "REPAIR", true)
				step(5, "STALE_WORK", "REPAIR", false)
				step(5, "BAD_REF", "REPAIR", false)
				first := step(5, "DONE", "AWAITING_CONFIRMATION", true)["work"].(map[string]any)
				if first["remedy"] != "REPAIR" || first["evidence_digest"] != nil {
					t.Fatal("incorrect work disclosure")
				}
				reply := domainkit.ClaimWorkResponse{Version: 6, Digest: first["confirmation_digest"].(string), Action: "DISPUTE"}
				path := base + "/work-response"
				expect(call(ids.New(), "POST", path, reply), 404)
				expect(actor(owner, path, reply), 404)
				if got := expect(call(buyer, "POST", path, reply), 202); got["state"] != "DISPUTED" {
					t.Fatal(got)
				}
				expect(call(buyer, "POST", path, reply), 409)
				step(7, "REPLACEMENT", "REPLACEMENT", true)
				step(8, "REUSED", "REPLACEMENT", false)
				second := step(8, "DONE", "AWAITING_CONFIRMATION", true)["work"].(map[string]any)
				reply.Version = 9
				reply.Action = "CONFIRM"
				expect(call(buyer, "POST", path, reply), 409)
				reply.Digest = second["confirmation_digest"].(string)
				if got := expect(call(buyer, "POST", path, reply), 202); got["state"] != "FULFILLED" {
					t.Fatal(got)
				}
				assertClosureGuard(t, k, workspace, "ARTISAN", "INSURANCE_CLAIM", id, false)
				expect(call(buyer, "POST", path, reply), 409)
				notice := "/vendor-artisan" + base + "/notice"
				expect(k.Service(platform.AdminService, ids.Nil, "GET", notice, "", nil), 403)
				n := expect(k.Service(platform.MarketplaceService, ids.Nil, "GET", notice, "", nil), 200)
				var event ids.ID
				if e := k.RT.Pool.QueryRow(ctx, `SELECT event_id FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.claim.changed.v1' AND payload->>'state'='FULFILLED'`, id).Scan(&event); e != nil {
					t.Fatal(e)
				}
				if n["event_id"] != event.String() || n["buyer_ref"] != buyer.String() || n["state"] != "FULFILLED" || n["version"] != 10.0 || len(n) != 5 {
					t.Fatal("unexpected private claim notice", n)
				}
				return
			}
			version := 3
			if name == "authority" {
				for _, variant := range []string{"OUTAGE", "DIGEST", "POLICY", "CLAIM", "PAID", "EMPTY", "FOREIGN_CLAIMANT", "EXCESS", "FOREIGN_ISSUER", "PENDING", "INSPECTION"} {
					insurer.reply.Store(variant)
					expect(call(buyer, "POST", base+"/record-outcome", map[string]any{"version": 3}), 202)
					e = k.App.Sweep(ctx)
					if (e == nil) != (variant == "PENDING" || variant == "INSPECTION") {
						t.Fatalf("outcome %s produced %v", variant, e)
					}
					info := expect(call(buyer, "GET", base, nil), 200)
					if variant == "INSPECTION" {
						if info["state"] != "INSPECTION" || info["decision_ref"] != "inspection-reference" {
							t.Fatal(info)
						}
					} else if info["state"] != "REFERRED" || info["version"] != 3.0 {
						t.Fatal("unconfirmed insurer disposition", variant, info)
					}
				}
				version = 4
				employeeClaim := map[string]any{"policy_id": emp, "incident_id": staffIncident, "requested_remedy": "INSPECTION", "detail": "Review staff incident"}
				private := claims + "/" + expect(actor(worker, claims, employeeClaim), 202)["id"].(string)
				expect(actor(worker, private+"/refer", map[string]any{"version": 1}), 202)
				insurer.reply.Store("DECLINED")
				if e = k.App.Sweep(ctx); e != nil {
					t.Fatal(e)
				}
				if r := expect(k.Actor(worker, "GET", private, "", nil), 200); r["state"] != "DECLINED" {
					t.Fatal(r)
				}
				expect(k.Actor(owner, "GET", private, "", nil), 404)
				expect(actor(worker, private+"/record-outcome", map[string]any{"version": 3}), 409)
				insurer.reply.Store("SETTLEMENT")
			}
			expect(call(buyer, "POST", base+"/record-outcome", map[string]any{"version": version}), 202)
			revoke.Store(true)
			if _, e = k.RT.Pool.Exec(ctx, "UPDATE provider_cover_checks SET next_check=now()"); e != nil {
				t.Fatal(e)
			}
			if e = k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			after := expect(call(buyer, "GET", base, nil), 200)
			assertClosureGuard(t, k, workspace, "ARTISAN", "INSURANCE_CLAIM", id, true)
			if name == "authority" && after["state"] != "AWAITING_PAYMENT_CONFIRMATION" || name == "pending" && after["state"] != "EXTERNAL_ACTIVATION_PENDING" {
				t.Fatal(after)
			}
			if name == "authority" {
				history := after["history"].([]any)
				if len(history) != 5 || history[3].(map[string]any)["decision_ref"] != "inspection-reference" || history[4].(map[string]any)["settlement_ref"] != "unconfirmed-settlement" {
					t.Fatal("incomplete insurer history", history)
				}
				expect(call(buyer, "POST", base+"/record-outcome", map[string]any{"version": 5}), 409)
				for _, variant := range []string{"OUTAGE", "MISMATCH", "STALE", "PENDING", "OLD", "CONFIRMED"} {
					paid.Store(time.Now().UTC().Truncate(time.Microsecond))
					outcome.Store(variant)
					if _, e = k.RT.Pool.Exec(ctx, "UPDATE provider_insurance_claims SET next_check=now() WHERE id=$1", id); e != nil {
						t.Fatal(e)
					}
					e = k.App.Sweep(ctx)
					if (e == nil) != (variant == "CONFIRMED") {
						t.Fatalf("payment mismatch %s, error %v", variant, e)
					}
					info := expect(call(buyer, "GET", base, nil), 200)
					if variant != "CONFIRMED" {
						if info["state"] != "AWAITING_PAYMENT_CONFIRMATION" || info["payment_receipt"] != nil {
							t.Fatal("unconfirmed payment affected claim", info)
						}
						continue
					}
					proof := info["payment_receipt"].(map[string]any)
					if info["state"] != "SETTLED" || info["version"] != 6.0 || proof["receipt_id"] != receipt.String() || proof["currency"] != "NGN" || proof["amount_minor"] != 12000.0 || proof["evidence_digest"] != nil {
						t.Fatal(info)
					}
				}
				expect(call(ids.New(), "GET", base, nil), 404)
				assertClosureGuard(t, k, workspace, "ARTISAN", "INSURANCE_CLAIM", id, false)
				sent := sends.Load()
				if err := k.App.Sweep(ctx); err != nil || sends.Load() != sent {
					t.Fatal("confirmed settlement re-requested", err)
				}

			}
			if strings.Contains(string(call(buyer, "GET", "/complaints", nil).Raw), pub.(string)) {
				t.Fatal("revoked policy still disclosed")
			}
		})
	}
}
