package e2e

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess certifies J10
// with real processes (owner, property-manager, artisan-service, one broker):
// the manager reports maintenance by delegated command and the owner triages
// it; the manager requests platform quotes by command and the request reaches
// the real artisan-service; an artisan quotes and the quote reaches the owner;
// the manager approves it within the owner's spend limit by command (a quote
// above the limit would need the owner); the artisan's job events move the
// owner's job, with completion photos the artisan uploaded to Media and
// shared with the owner service; the manager sends it back for rework by
// command, the artisan resubmits, and the manager accepts the completion by
// command: the owner's record is COMPLETED with the quoted warranty. Payment is OFF_PLATFORM here:
// no Payment readback is claimed (Payment port, S15-03/04).
func TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess(t *testing.T) {
	runPMArtisanMaintenance(t, startOwnerPlatformWith(t, maintenanceSourceFixture(), true, true), "OFF_PLATFORM")
}

func TestPMJ10MaintenanceArtisanCollectionRealProcess(t *testing.T) {
	runPMArtisanMaintenance(t, startOwnerPlatformWithRefunds(t, maintenanceSourceFixture(), true, true, true, true), "PLATFORM")
}

func TestPropertyManagerArtisanBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "artisan-browser.mjs" {
		t.Skip("different browser scenario")
	}
	exercisePMArtisanMaintenance(t, startOwnerPlatformWithRefunds(t, maintenanceSourceFixture(), true, true, true, true), "PLATFORM", true)
}

func runPMArtisanMaintenance(t *testing.T, p *platformEnv, collection string) {
	exercisePMArtisanMaintenance(t, p, collection, false)
}

// The browser and the API driver use the same counterparties, gateway and
// source assertions. A browser phase accepts no IDs, amounts or authority.
func exercisePMArtisanMaintenance(t *testing.T, p *platformEnv, collection string, browser bool) {
	t.Helper()
	m, adopt := p.managedListingIdentity(t, "j10", "RENT_LONG_TERM", []string{"property.view", "maintenance.request", "maintenance.approve"}, 5000000)
	artTok, artID := p.domainAccount(platform.DomainArtisan, "j10-"+ids.New().String()[24:]+"@artisan.e2e")
	if browser {
		// Exercise an actual region-only listing, which a country-only query loses.
		const profile = "/api/v1/artisan/profile"
		dataMap(t, p.asUser(artTok, "PUT", profile, map[string]any{"display_name": "Courtyard Plumbing", "trades": []string{"PLUMBING"}, "regions": []string{"NG-LA"}, "skills": []string{"pipe-fitting"}, "availability": "AVAILABLE", "callout_fee_minor": 450000, "fee_currency": "NGN", "listed": true}, ids.New().String()), 200)
		proof := p.upload(t, artTok, "VERIFICATION_DOCUMENT", "application/pdf", "PROFESSIONAL_LICENSE", append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("trade credential "), 200)...))
		mustStatus(t, p.asUser(artTok, "POST", profile+"/verification", map[string]any{"media_id": proof}, ids.New().String()), 202)
		testkit.Eventually(t, 60*time.Second, func() bool {
			r := p.asUser(artTok, "POST", profile+"/verification/refresh", nil, ids.New().String())
			if r.status != 200 {
				return false
			}
			var out struct{ Profile struct{ State string } }
			r.data(t, &out)
			return out.Profile.State == "VERIFIED"
		}, "artisan verification did not finish")
	}
	committed := func(action string, payload map[string]any) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, "")
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}

	request := map[string]any{"title": "Leaking kitchen pipe", "description": "Water under the sink", "category": "PLUMBING", "priority": "HIGH"}
	var assetID string
	if collection == "OFF_PLATFORM" {
		asset := dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/properties/"+m.propertyID.String()+"/assets", map[string]any{
			"asset_type": "PLUMBING", "name": "Sink plumbing", "model": "HX-4", "serial_number": "J32-HX-301", "installed_on": "2024-06-02"}, ids.New().String()), 201)
		assetID = asset["id"].(string)
		request["asset_id"] = assetID
	}
	var rid, wid, quoteID, jobID, otherTok string
	triage := func() string {
		t.Helper()
		if browser {
			receipt := firstItem(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/delegated-commands?action=MAINTENANCE_CREATE&workspace=PERSONAL", nil, ""))
			if receipt == nil || receipt["state"] != "COMMITTED" {
				t.Fatal("no committed request")
			}
			rid = receipt["result"].(map[string]any)["id"].(string)
		}
		mr := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
		dataMap(t, p.ifMatch(m.tok, "PATCH", "/api/v1/owner/maintenance/"+rid, versionOf(mr), map[string]any{"priority": "HIGH", "responsibility": "OWNER", "budget_minor": 6500000}), 200)
		if browser {
			// A second authorised session is still looking at the pre-triage record.
			stale := p.pmCommand(t, m, "MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": rid, "sourcing": "PLATFORM", "version": versionOf(mr)}, "")
			if stale["state"] != "CONFLICT" || stale["reason_code"] != "REPAIR_CHANGED" {
				t.Fatal("outdated request did not fail before publishing to artisans", stale["state"], stale["reason_code"])
			}
		}
		return ""
	}
	bid := func() string {
		t.Helper()

		var work map[string]any
		testkit.Eventually(t, 45*time.Second, func() bool {
			work = firstItem(t, p.asUser(artTok, "GET", "/api/v1/artisan/owner-work-requests", nil, ""))
			return work != nil && work["owner_request_id"] == rid && work["accepting_quotes"] == true
		}, "the request never reached artisan-service")
		wid = work["id"].(string)
		if assetID != "" {
			mustStatus(t, p.asUser(artTok, "GET", providerAssetPath(wid), nil, ""), 404)
		}
		dataMap(t, p.asUser(artTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/quotes", map[string]any{"scope": "Replace trap and seal", "amount_minor": 1500000,
			"currency": "NGN", "warranty_days": 90, "valid_until": time.Now().UTC().Add(72 * time.Hour)}, ids.New().String()), 201)
		testkit.Eventually(t, 45*time.Second, func() bool {
			r := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
			quotes, _ := r["quotes"].([]any)
			if len(quotes) != 1 {
				return false
			}
			q := quotes[0].(map[string]any)
			quoteID = q["id"].(string)
			return q["provider_ref"] == artID.String() && r["status"] == "APPROVAL_PENDING"
		}, "the artisan's quote never reached the owner")

		// A second independent bidder is within the property's budget, but
		// above the manager's mandate. Owner must refuse the command.
		if collection == "OFF_PLATFORM" {
			var otherID ids.ID
			otherTok, otherID = p.domainAccount(platform.DomainArtisan, "j10-other-"+ids.New().String()[24:]+"@artisan.e2e")
			dataMap(t, p.asUser(otherTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/quotes", map[string]any{"scope": "Replace sink and waste line", "amount_minor": 5500000, "currency": "NGN", "warranty_days": 30, "valid_until": time.Now().UTC().Add(48 * time.Hour)}, ids.New().String()), 201)
			var expensive string
			testkit.Eventually(t, 45*time.Second, func() bool {
				r := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
				for _, raw := range r["quotes"].([]any) {
					q := raw.(map[string]any)
					if q["provider_ref"] == otherID.String() && q["amount_minor"] == 5500000.0 {
						expensive = q["id"].(string)
					}
				}
				return expensive != "" && r["status"] == "APPROVAL_PENDING"
			}, "the competing quote never reached the Owner")
			denied := p.pmCommand(t, m, "MAINTENANCE_APPROVE", map[string]any{"request_id": rid, "decision": "APPROVE", "quote_id": expensive, "payment_collection": collection}, "")
			if denied["state"] != "DENIED" || denied["reason_code"] != "APPROVAL_LIMIT_EXCEEDED" {
				t.Fatal("owner did not enforce the delegated spending limit", denied)
			}
			unchanged := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
			if unchanged["job"] != nil || unchanged["status"] != "APPROVAL_PENDING" {
				t.Fatal("unauthorized approval changed the job")
			}
			t.Log("J28 Owner refused the above-mandate estimate")
		}
		return ""
	}
	var event func(string, ...ids.ID)
	var status func(string, string)
	jpeg := func(s string) []byte { return append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte(s), 300)...) }
	perform := func() string {
		t.Helper()
		testkit.Eventually(t, 45*time.Second, func() bool {
			w := dataMap(t, p.asUser(artTok, "GET", "/api/v1/artisan/owner-work-requests/"+wid, nil, ""), 200)["work_request"].(map[string]any)
			jobID, _ = w["job_id"].(string)
			return w["assigned_to_me"] == true && jobID != ""
		}, "the job never reached the artisan")
		if otherTok != "" {
			losing := "/api/v1/artisan/owner-work-requests/" + wid
			w := dataMap(t, p.asUser(otherTok, "GET", losing, nil, ""), 200)["work_request"].(map[string]any)
			if w["assigned_elsewhere"] != true || w["job_id"] != nil || strings.Contains(string(p.asUser(otherTok, "GET", losing, nil, "").body), "Replace trap and seal") {
				t.Fatal("winning assignment leaked to the other bidder")
			}
			mustStatus(t, p.asUser(otherTok, "POST", losing+"/job-events", map[string]any{"event_type": "ATTENDED"}, ids.New().String()), 403)
			mustStatus(t, p.asUser(otherTok, "GET", losing+"/payment", nil, ""), 404)
			mustStatus(t, p.asUser(otherTok, "GET", providerAssetPath(wid), nil, ""), 404)
		}
		event = func(kind string, media ...ids.ID) {
			t.Helper()
			body := map[string]any{"event_type": kind, "note": "J10 " + kind}
			if len(media) > 0 {
				body["evidence_media_ids"] = media
			}
			dataMap(t, p.asUser(artTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/job-events", body, ids.New().String()), 201)
		}
		status = func(want, msg string) {
			t.Helper()
			testkit.Eventually(t, 45*time.Second, func() bool {
				return dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)["status"] == want
			}, "%s", msg)
		}
		event("ATTENDED")
		// The artisan's completion photo is its own file at Media, shared with the owner service.
		event("COMPLETION_SUBMITTED", p.upload(t, artTok, "IMAGE", "image/jpeg", "", jpeg("new trap fitted ")))
		status("COMPLETION_REVIEW", "the artisan's completion never reached the owner")

		return ""
	}
	resubmit := func() string {
		t.Helper()
		event("PROGRESS")
		status("IN_PROGRESS", "the rework never reached the owner's job")
		event("COMPLETION_SUBMITTED", p.upload(t, artTok, "IMAGE", "image/jpeg", "", jpeg("joint resealed ")))
		status("COMPLETION_REVIEW", "the resubmitted completion never reached the owner")

		return ""
	}
	var final map[string]any
	var afterReview func()
	verifyAndCollect := func() string {
		t.Helper()
		final = dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
		if final["status"] != "COMPLETED" {
			t.Fatalf("the owner's record after the manager accepted: %v", final["status"])
		}
		job, ok := final["job"].(map[string]any)
		if !ok || job["id"] != jobID || job["quote_id"] != quoteID || job["provider_ref"] != artID.String() || job["amount_minor"] != 1500000.0 || job["rework_count"] != 1.0 {
			t.Fatal("approved quote, assignment or rework count drifted", job)
		}
		if w, _ := final["warranty"].(map[string]any); w == nil || w["status"] != "ACTIVE" {
			t.Fatalf("the quoted warranty is active: %v", final["warranty"])
		}
		paymentPath := "/api/v1/vendor-artisan/owner-work-requests/" + wid + "/payment"
		payment := dataMap(t, p.asUser(artTok, "GET", paymentPath, nil, ""), 200)
		if payment["request_id"] != rid || payment["collection_mode"] != collection || payment["funding_confirmed"] != false {
			t.Fatalf("unexpected provider payment readback: %v", payment)
		}
		if collection == "PLATFORM" {
			allocate := p.collectOwnerMaintenanceJob(t, m.tok, jobID)
			testkit.Eventually(t, 45*time.Second, func() bool {
				data := dataMap(t, p.asUser(artTok, "GET", paymentPath, nil, ""), 200)
				return data["request_id"] == rid && data["collection_state"] == "VERIFIED_SUCCESS" && data["funding_confirmed"] == true && data["settlement_state"] == "SETTLED"
			}, "the assigned Artisan did not see the settled Payment receipt")
			if browser {
				dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/financial-business/"+jobID+"/receipt?business_type=maintenance_job", nil, ""), 200)
				waiting := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)["job"].(map[string]any)
				if waiting["paid_minor"] != 0.0 || waiting["payment_status"] == "SUCCEEDED" {
					t.Fatal("job marked paid before beneficiary allocation")
				}
			}
			afterReview = allocate(artID, func() map[string]any { return dataMap(t, p.asUser(artTok, "GET", paymentPath, nil, ""), 200) })
			if browser {
				// The provider and the owner have distinct readbacks. Wait for
				// the owner's verified payment projection before revisiting it.
				testkit.Eventually(t, 45*time.Second, func() bool {
					r := p.asUser(m.tok, "GET", "/api/v1/owner/financial-business/"+jobID+"/receipt?business_type=maintenance_job", nil, "")
					if r.status != 200 || !strings.Contains(string(r.body), `"settlement_state":"SETTLED"`) {
						return false
					}
					record := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/maintenance/"+rid, nil, ""), 200)
					paid := record["job"].(map[string]any)
					return paid["payment_status"] == "SUCCEEDED" && paid["paid_minor"] == 1500000.0 && paid["currency"] == "NGN"
				}, "owner repair record did not confirm the provider payment")
			}
		}
		return ""
	}
	if browser {
		runWithCounterparties(t, p, m.mgrEmail, freeAddr(t), "artisan-browser.mjs", []counterparty{
			{"triage", triage}, {"bid", bid}, {"perform", perform}, {"resubmit", resubmit}, {"settle", verifyAndCollect},
		}, "PM_TEST_PROPERTY="+m.propertyID.String())
	} else {
		created := committed("MAINTENANCE_CREATE", request)
		rid = created["id"].(string)
		triage()
		committed("MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": rid, "sourcing": "PLATFORM"})
		bid()
		committed("MAINTENANCE_APPROVE", map[string]any{"request_id": rid, "decision": "APPROVE", "quote_id": quoteID, "payment_collection": collection})
		perform()
		committed("MAINTENANCE_REWORK", map[string]any{"request_id": rid, "reason": "Still dripping at the joint"})
		resubmit()
		committed("MAINTENANCE_COMPLETE", map[string]any{"request_id": rid, "decision": "ACCEPT", "note": "Checked on site"})
		verifyAndCollect()
	}
	revoke := func() {
		t.Helper()
		dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
		late := p.pmCommand(t, m, "MAINTENANCE_CREATE", map[string]any{"title": "Another repair", "description": "No remaining delegation", "category": "PLUMBING", "priority": "LOW"}, "")
		if late["local_denial"] != true && late["state"] != "DENIED" {
			t.Fatal("revoked manager retained maintenance authority", late)
		}
	}
	exerciseExpiry := assetID != "" && consolidatePropertyOperations()
	if assetID != "" {
		path := "/api/v1/owner/maintenance/" + rid
		exerciseAssignedAsset(t, p, artTok, wid, rid, assetID, func() response { return p.asUser(m.tok, "GET", path+"/asset-service", nil, "") })
		var afterClaim func(map[string]any)
		if exerciseExpiry {
			alias := adopt()
			revoke()
			afterClaim = p.checkMaintenanceContinuity(t, m, alias, artTok, otherTok, wid, final)
		}
		claim := map[string]any{"description": "Leaking joint after repair", "evidence_media_ids": []ids.ID{p.upload(t, m.tok, "IMAGE", "image/jpeg", "", jpeg("leaking joint "))}}
		linked := dataMap(t, p.asUser(m.tok, "POST", path+"/warranty-claim", claim, ids.New().String()), 201)
		if linked["responsibility"] != "WARRANTY" || linked["warranty_of_request_id"] != rid {
			t.Fatal("wrong warranty link", linked)
		}
		mustStatus(t, p.asUser(m.tok, "POST", path+"/warranty-claim", claim, ids.New().String()), 409)
		history := dataMap(t, p.asUser(artTok, "GET", providerAssetPath(wid), nil, ""), 200)
		if history["claim_state"] != linked["status"] || history["warranty_state"] != "CLAIMED" {
			t.Fatal("missing linked claim", history)
		}
		if exerciseExpiry {
			afterClaim(linked)
		}
	}
	if afterReview != nil {
		afterReview()
	}
	if !exerciseExpiry {
		revoke()
	}
}

func (p *platformEnv) collectOwnerMaintenanceJob(t *testing.T, ownerToken, jobID string) func(ids.ID, func() map[string]any) func() {
	t.Helper()
	ownerPath := "/api/v1/owner/financial-business/" + jobID
	accepted := dataMap(t, p.asUser(ownerToken, "GET", ownerPath+"/context?business_type=maintenance_job", nil, ""), 200)
	wallet := dataMap(t, p.asUser(ownerToken, "GET", "/api/v1/owner/financial-wallet", nil, ""), 200)
	ownerID, err := ids.ParseV7(accepted["owner_account_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	policy := ids.New()
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/financial-policies", map[string]any{
		"policy_id": policy, "policy_key": "MAINTENANCE", "version": "test-maintenance-v1", "jurisdiction": accepted["country"], "currency": accepted["currency"],
		"contract_type": "MAINTENANCE_JOB", "product": "PROPERTY_MAINTENANCE", "effective_from": time.Now().Add(-time.Hour), "active": true,
		"approval_ref": "test-maintenance-policy", "cancellation_policy_ref": "test-cancellation", "refund_policy_ref": "test-refund",
		"dispute_policy_ref": "test-dispute", "adjustment_policy_ref": "test-adjustment", "release_conditions": []string{"ACCEPTANCE"},
		"evidence_services": []string{string(platform.IndividualOwnerService)}, "schedules": []string{"ONE_TIME"},
		"withdrawal_limit_minor": 1000000000, "dual_approval_above_minor": 100000000,
	}), 200)
	quote := ids.New()
	owner := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ownerID}
	p.checked(p.asServiceActor(platform.IndividualOwnerService, platform.PaymentService, owner, "POST", "/internal/v1/locked-quotes", map[string]any{
		"quote_id": quote, "domain": string(platform.DomainIndividualOwner), "business_ref": "maintenance_job:" + jobID,
		"payer_wallet_id": wallet["wallet"].(map[string]any)["wallet_id"], "payer_type": "OWNER", "payer_consent_ref": "test-owner-accepted-quote:" + jobID,
		"legal_party_ref": wallet["canonical_party_ref"], "quote_version": "test-v1", "agreement_ref": accepted["agreement_ref"], "agreement_version": accepted["agreement_version"],
		"policy_id": policy, "currency": accepted["currency"], "jurisdiction": accepted["country"], "schedule": "ONE_TIME", "amount_minor": accepted["amount_minor"],
		"components": []map[string]any{{"component_ref": "labour", "kind": "LABOUR", "amount_minor": accepted["amount_minor"], "recurrence": "EVENT_DRIVEN", "payer_ref": wallet["canonical_party_ref"]}},
	}), 200)
	intent := dataMap(t, p.asUser(ownerToken, "POST", ownerPath+"/collections", map[string]any{
		"business_type": "maintenance_job", "quote_id": quote, "payer_email": "owner@example.test",
	}, ids.New().String()), 200)
	checkout, _ := intent["checkout_url"].(string)
	reference, ok := strings.CutPrefix(checkout, "https://checkout.paystack.test/")
	if !ok || !p.paystack.pay(reference, "success") {
		t.Fatal("expected the actual Payment service to initialize provider checkout")
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", reference); r.status >= 300 {
		t.Fatalf("provider webhook: %d %s", r.status, r.body)
	}
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(ownerToken, "GET", ownerPath+"/receipt?business_type=maintenance_job", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), `"collection_state":"VERIFIED_SUCCESS"`)
	}, "Payment never verified the provider charge")
	settlement := p.paystack.settle(reference)
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", map[string]any{
		"intent_id": intent["intent_id"], "settlement_ref": settlement, "cash_evidence_ref": "test-maintenance-bank-reconciled", "approvers": []string{"test-finance-a", "test-finance-b"},
	}), 200)
	return func(artisan ids.ID, read func() map[string]any) func() {
		return exerciseMaintenanceRefund(t, p, platform.IndividualOwnerService, owner, policy, artisan, intent["intent_id"].(string), "maintenance_job:"+jobID, int64(accepted["amount_minor"].(float64)), ownerPath, ownerToken, read)
	}
}
