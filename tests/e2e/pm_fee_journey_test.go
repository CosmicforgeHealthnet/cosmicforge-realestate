package e2e

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// managedAgreement is an ACTIVE owner-manager agreement made through the
// real owner app and property-manager-service.
type managedAgreement struct {
	tok, mgrTok    string
	ownerID, mgrID ids.ID
	agreementID    string
	propertyID     string
	pm             func(method, path string, body any) response
	owner          func(method, path string, body any) response
}

// activeManagedAgreement: a verified owner with a published listing appoints
// a verified manager (identity verified by the real verification-service)
// at the published price; both accept; the owner binds; the agreement is
// ACTIVE in property-manager-service.
func (p *platformEnv) activeManagedAgreement(t *testing.T, tag string, rule map[string]any) managedAgreement {
	return p.createManagedAgreement(t, tag, rule, false)
}

func (p *platformEnv) createManagedAgreement(t *testing.T, tag string, rule map[string]any, browser bool) managedAgreement {
	t.Helper()
	m := p.managerListing(t, func() (string, ids.ID) {
		return p.domainAccount(platform.DomainPropertyManager, tag+"-"+ids.New().String()[24:]+"@pm.e2e")
	})
	mgrTok := m.mgrTok
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	mgrDoc := p.upload(t, mgrTok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("manager identity "))
	vc := dataMap(t, m.pm("POST", "/verification-cases", map[string]any{"verification_type": "IDENTITY"}), 201)
	vid := vc["id"].(string)
	dataMap(t, m.pm("POST", "/verification-cases/"+vid+"/evidence", map[string]any{"media_id": mgrDoc, "evidence_type": "ID_DOCUMENT_FRONT"}), 201)
	cur := dataMap(t, m.pm("GET", "/verification-cases/"+vid, nil), 200)
	dataMap(t, m.pm("POST", "/verification-cases/"+vid+"/submit", map[string]any{"version": cur["version"]}), 200)
	testkit.Eventually(t, 60*time.Second, func() bool {
		return dataMap(t, m.pm("GET", "/verification-cases/"+vid, nil), 200)["status"] == "VERIFIED"
	}, "manager identity never verified")

	dataMap(t, m.pm("PATCH", "/profile", map[string]any{"display_name": "Fee Managers " + tag, "languages": []string{"en"}}), 200)
	pkg := dataMap(t, m.pm("POST", "/packages", map[string]any{"key": "LONG_LET", "name": "Long-let management", "service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL"}), 201)["id"].(string)
	dataMap(t, m.pm("POST", "/packages/"+pkg+"/publish", nil), 200)
	dataMap(t, m.pm("POST", "/capacity-rules", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 20}), 201)
	book := dataMap(t, m.pm("POST", "/price-books", map[string]any{"package_id": pkg, "region_code": "NG-LA", "rule": rule}), 201)["id"].(string)
	dataMap(t, m.pm("POST", "/price-books/"+book+"/publish", nil), 200)
	dataMap(t, m.pm("POST", "/service-areas", map[string]any{"region_code": "NG-LA"}), 201)
	prof := dataMap(t, m.pm("GET", "/profile", nil), 200)
	dataMap(t, m.pm("POST", "/profile/publish", map[string]any{"consent": true, "version": prof["version"]}), 200)

	return p.appointPublishedManager(t, m, prof["id"].(string), book, browser)
}

func (p *platformEnv) managerListing(t *testing.T, register func() (string, ids.ID)) managedAgreement {
	t.Helper()
	tok, ownerID := p.activeOwner(t)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	mgrTok, mgrID := register()
	m := managedAgreement{tok: tok, mgrTok: mgrTok, ownerID: ownerID, mgrID: mgrID}
	m.pm = func(method, path string, body any) response {
		return p.asUser(mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}
	m.owner = func(method, path string, body any) response {
		return p.asUser(tok, method, "/api/v1/owner"+path, body, ids.New().String())
	}
	idDoc := p.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity "))
	dataMap(t, m.owner("POST", "/verification", map[string]any{"evidence": []map[string]any{{"media_id": idDoc, "evidence_type": "ID_DOCUMENT_FRONT"}}}), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/verification", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	}, "owner identity never verified")
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed "))
	propertyID, _ := p.primaryListing(tok, "RESIDENTIAL", "APARTMENT", "RENT_LONG_TERM", map[string]any{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}, 3, deed)
	m.propertyID = propertyID.String()
	p.secureOwnerFixture(tok)

	return m
}

func (p *platformEnv) appointPublishedManager(t *testing.T, m managedAgreement, profile, book string, browser bool) managedAgreement {
	t.Helper()
	quote := dataMap(t, m.owner("POST", "/manager-quotes", map[string]any{"profile_id": profile, "price_book_id": book, "property_id": m.propertyID,
		"billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12}), 201)
	appt := dataMap(t, m.owner("POST", "/manager-appointments", map[string]any{"quote_id": quote["id"]}), 201)
	var request map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		request = firstItem(t, m.pm("GET", "/appointment-requests", nil))
		return request != nil && request["id"] == appt["id"]
	}, "appointment request never reached the manager")
	if browser {
		email := dataMap(t, m.pm("GET", "/me", nil), 200)["email"].(string)
		alternative := func(months int) string {
			q := dataMap(t, m.owner("POST", "/manager-quotes", map[string]any{"profile_id": profile, "price_book_id": book, "property_id": m.propertyID, "billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": months}), 201)
			return dataMap(t, m.owner("POST", "/manager-appointments", map[string]any{"quote_id": q["id"]}), 201)["id"].(string)
		}
		decline, scope := alternative(6), alternative(9)
		runManagerClient(t, p, email, freeAddr(t), "appointment-browser.mjs", "PM_TEST_REQUEST="+appt["id"].(string), "PM_TEST_DECLINE="+decline, "PM_TEST_SCOPE="+scope)
		for id, state := range map[string]string{decline: "DECLINED", scope: "REQUOTE_REQUIRED"} {
			result := dataMap(t, m.pm("GET", "/appointment-requests/"+id, nil), 200)
			if result["state"] != state || result["agreement_id"] != nil || result["reason"] == nil {
				t.Fatalf("alternative decision %v", result["state"])
			}
			mustStatus(t, m.pm("POST", "/appointment-requests/"+id+"/accept", map[string]any{"version": result["version"]}), 409)
		}
		agreement := firstItem(t, m.pm("GET", "/agreements", nil))
		if agreement == nil || agreement["state"] != "PENDING_SIGNATURES" {
			t.Fatal("manager signature alone must not activate a mandate")
		}
		m.agreementID = agreement["id"].(string)
	} else {
		accepted := dataMap(t, m.pm("POST", "/appointment-requests/"+appt["id"].(string)+"/accept", map[string]any{"version": request["version"]}), 200)
		m.agreementID = accepted["agreement_id"].(string)
	}
	agreement := dataMap(t, m.pm("GET", "/agreements/"+m.agreementID, nil), 200)
	if browser {
		receipts, ok := agreement["acceptances"].([]any)
		if !ok || len(receipts) != 1 || receipts[0].(map[string]any)["party"] != "MANAGER" || receipts[0].(map[string]any)["digest"] != agreement["digest"] {
			t.Fatal("manager consent must match the pending agreement digest")
		}
	} else {
		dataMap(t, m.pm("POST", "/agreements/"+m.agreementID+"/accept", map[string]any{"digest": agreement["digest"]}), 200)
	}
	dataMap(t, m.owner("POST", "/manager-agreements/"+m.agreementID+"/accept", map[string]any{"digest": agreement["digest"]}), 200)
	testkit.Eventually(t, 60*time.Second, func() bool {
		return dataMap(t, m.pm("GET", "/agreements/"+m.agreementID, nil), 200)["state"] == "ACTIVE"
	}, "the agreement never became ACTIVE")
	return m
}

// managerFeePolicy is the Admin-authored MANAGER_FEE policy (10% platform
// commission under a commission contract). Admin authoring with
// maker-checker and MFA through admin-service is certified by
// TestAdminFinancialPolicyAuthoringAcrossServices; here the approved policy
// is recorded at payment-service as admin-service.
func (p *platformEnv) managerFeePolicy(t *testing.T) string {
	t.Helper()
	id := ids.New()
	body := map[string]any{"policy_id": id, "policy_key": "MANAGER_FEE", "version": "e2e-manager-fee-v1", "jurisdiction": "NG", "currency": "NGN",
		"contract_type": "MANAGEMENT_AGREEMENT", "product": "PROPERTY_MANAGEMENT", "effective_from": time.Now().UTC().Add(-time.Hour), "active": true,
		"approval_ref": "e2e-admin-approved-manager-fee", "cancellation_policy_ref": "approved-cancellation", "refund_policy_ref": "approved-refund",
		"dispute_policy_ref": "approved-dispute", "adjustment_policy_ref": "approved-adjustment", "release_conditions": []string{"MANDATE", "FEE_AGREEMENT", "SERVICE_PERIOD"},
		"evidence_services": []string{string(platform.IndividualOwnerService), string(platform.BusinessOperationsService)}, "schedules": []string{"ONE_TIME", "MONTHLY"},
		"owner_commission_bps": 1000, "commission_contract_ref": "e2e-platform-commission-contract", "withdrawal_limit_minor": 1000000000, "dual_approval_above_minor": 100000000}
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/internal/v1/financial-policies", body), 200)
	return id.String()
}

// TestPMJ15ManagerFeePaidByOwnerRealProcess certifies J15 with real
// processes (owner, property-manager, payment, verification, media,
// notification, gateway) and a provider double: PM bills the fee from the
// accepted agreement; the owner's invoice is not payable until the manager's
// earnings wallet is registered at payment-service and attested by
// verification-service; the owner pays through the owner app (quote locked
// for the owner's wallet under the MANAGER_FEE policy, provider checkout);
// after the provider's signed webhook the owner service allocates the
// manager's share (payment-service posts the 10% Admin-policy commission)
// and PM reads the allocation back as the beneficiary - collected, not yet
// earned; finance attests the provider settlement; the owner service
// releases on mandate, agreement and service-period evidence and PM settles
// the fee from payment-service's line state, with the manager's net earnings
// in its payment-service wallet. Another owner cannot read the invoice. J21
// final fee: after termination the settled fee lets the BALANCES item
// resolve and the handover complete.
func TestPMJ15ManagerFeePaidByOwnerRealProcess(t *testing.T) {
	managerFeePaidByOwner(t, false)
}
func managerFeePaidByOwner(t *testing.T, browser bool) {
	t.Helper()
	var p *platformEnv
	var full *crossEnv
	if browser {
		full = startManagerTransfer(t)
		p = full.platformEnv
	} else {
		p = startOwnerPlatformOpts(t, map[string]string{pmCanonicalFixture: "1"}, true, true, true)
	}
	p.managerFeePolicy(t)
	m := p.activeManagedAgreement(t, "j15", map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000})

	var fee map[string]any
	testkit.Eventually(t, 60*time.Second, func() bool {
		fee = firstItem(t, m.pm("GET", "/fees", nil))
		return fee != nil && fee["state"] == "DUE"
	}, "no fee obligation was billed")
	fid := fee["id"].(string)
	amount := int64(fee["amount_minor"].(float64))
	if inv := dataMap(t, m.owner("GET", "/manager-fees/"+fid, nil), 200); inv["payable"] != false || inv["reason"] != "BENEFICIARY_NOT_VERIFIED" {
		t.Fatalf("payable before the earnings wallet: %v", inv)
	}
	if r := m.owner("POST", "/manager-fees/"+fid+"/checkout", map[string]any{"payer_email": "owner@example.com"}); r.status != 409 {
		t.Fatalf("checkout before the earnings wallet: %d %s", r.status, r.body)
	}
	other, _ := p.activeOwner(t)
	if r := p.asUser(other, "GET", "/api/v1/owner/manager-fees/"+fid, nil, ""); r.status < 400 {
		t.Fatalf("another owner read the invoice: %d", r.status)
	}

	ref := p.payManagerFee(t, m, fid)

	// Collected and allocated: VERIFIED at PM (not yet earned), net of the
	// policy commission.
	var ob map[string]any
	testkit.Eventually(t, 90*time.Second, func() bool {
		ob = dataMap(t, m.pm("GET", "/fees/"+fid, nil), 200)["obligation"].(map[string]any)
		return ob["state"] == "VERIFIED"
	}, "PM never read the allocation back")
	collection := ob["collection"].(map[string]any)
	if net := int64(collection["net_minor"].(float64)); net != amount-amount/10 || int64(collection["commission_minor"].(float64)) != amount/10 {
		t.Fatalf("net and commission %v", collection)
	}

	// Finance attests the provider settlement; the owner service releases
	// on evidence and PM settles from payment-service's line state.
	settlement := p.paystack.settle(ref)
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/internal/v1/transaction-funding",
		map[string]any{"intent_id": collection["intent_id"], "settlement_ref": settlement, "cash_evidence_ref": "e2e-bank-reconciled", "approvers": []string{"finance-a", "finance-b"}}), 200)
	testkit.Eventually(t, 120*time.Second, func() bool {
		return dataMap(t, m.pm("GET", "/fees/"+fid, nil), 200)["obligation"].(map[string]any)["state"] == "SETTLED"
	}, "the fee never settled after release")
	earnings := dataMap(t, m.pm("GET", "/earnings", nil), 200)
	if earnings["balances_status"] != "AVAILABLE" || len(earnings["fees"].([]any)) != 1 {
		t.Fatalf("earnings %v", earnings)
	}
	if !strings.Contains(string(m.owner("GET", "/manager-fees/"+fid, nil).body), `"state":"RELEASED"`) {
		t.Fatalf("the owner's payment record is not RELEASED")
	}

	// J21 final fee: the owner terminates; with the fee settled by
	// payment-service the BALANCES item resolves and the handover completes.
	ended := dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-agreements/"+m.agreementID+"/terminate", map[string]any{"reason": "Owner takes the property back"}, ids.New().String()), 200)
	if len(ended["revoked_assignment_ids"].([]any)) != 1 {
		t.Fatalf("termination revokes the assignment: %v", ended)
	}
	var handover map[string]any
	testkit.Eventually(t, 60*time.Second, func() bool {
		handover = firstItem(t, m.pm("GET", "/handover-cases", nil))
		return handover != nil && handover["agreement_id"] == m.agreementID && handover["state"] == "OPEN"
	}, "PM never opened the handover")
	hid := handover["id"].(string)
	if browser {
		runManagerFinance(t, full, m, fid, hid, amount-amount/10)
		return
	}
	for _, it := range []string{"KEYS", "DOCUMENTS", "OPEN_TASKS"} {
		dataMap(t, m.pm("POST", "/handover-cases/"+hid+"/items", map[string]any{"item": it, "state": "DONE"}), 200)
	}
	if r := m.pm("POST", "/handover-cases/"+hid+"/items", map[string]any{"item": "BALANCES", "state": "DONE"}); r.status != 200 {
		t.Fatalf("BALANCES with the final fee settled by payment-service: %d %s", r.status, r.body)
	}
	if done := dataMap(t, m.pm("POST", "/handover-cases/"+hid+"/complete", nil), 200); done["state"] != "COMPLETED" {
		t.Fatalf("handover %v", done)
	}
}

// payManagerFee registers the manager's earnings wallet and pays the fee
// through the owner app and the provider double; it returns the provider
// reference once the provider's signed webhook was delivered.
func (p *platformEnv) payManagerFee(t *testing.T, m managedAgreement, fid string) string {
	t.Helper()
	// The manager's earnings wallet at payment-service, attested by
	// verification-service from the verified identity.
	ben := dataMap(t, m.pm("PUT", "/payout-beneficiary", map[string]any{"currency": "NGN"}), 200)
	if ben["state"] != "VERIFIED" {
		t.Fatalf("beneficiary %v", ben)
	}

	// The owner pays through the owner app.
	pay := dataMap(t, m.owner("POST", "/manager-fees/"+fid+"/checkout", map[string]any{"payer_email": "owner@example.com"}), 200)
	checkout, _ := pay["checkout_url"].(string)
	if pay["state"] != "CHECKOUT_PENDING" || !strings.HasPrefix(checkout, "https://checkout.paystack.test/") {
		t.Fatalf("checkout %v", pay)
	}
	if s := dataMap(t, m.pm("GET", "/fees/"+fid, nil), 200)["obligation"].(map[string]any)["state"]; s != "COLLECTION_PENDING" {
		t.Fatalf("PM fee while collecting: %v", s)
	}
	ref := strings.TrimPrefix(checkout, "https://checkout.paystack.test/")
	if !p.paystack.pay(ref, "success") {
		t.Fatalf("unknown provider reference %s", ref)
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
		t.Fatalf("webhook %d %s", r.status, r.body)
	}
	return ref
}

// TestPMJ15ManagerFeeRefundedToOwnerRealProcess: a settled fee returns to the
// owner only through payment-service's reviewed refund. Nobody can record the
// refund at property-manager-service before the provider confirmed it; once it
// is confirmed PM reads it back from payment-service and the fee is REFUNDED,
// and the returned earnings cannot be paid out.
func TestPMJ15ManagerFeeRefundedToOwnerRealProcess(t *testing.T) {
	p := startOwnerPlatformWithRefunds(t, map[string]string{pmCanonicalFixture: "1"}, true, true, true, true)
	policy := p.managerFeePolicy(t)
	m := p.activeManagedAgreement(t, "j15r", map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000})
	var fee map[string]any
	testkit.Eventually(t, 60*time.Second, func() bool {
		fee = firstItem(t, m.pm("GET", "/fees", nil))
		return fee != nil && fee["state"] == "DUE"
	}, "no fee obligation was billed")
	fid := fee["id"].(string)
	ref := p.payManagerFee(t, m, fid)
	obligation := func() map[string]any {
		t.Helper()
		return dataMap(t, m.pm("GET", "/fees/"+fid, nil), 200)["obligation"].(map[string]any)
	}
	testkit.Eventually(t, 90*time.Second, func() bool { return obligation()["state"] == "VERIFIED" }, "PM never read the allocation back")
	collection := obligation()["collection"].(map[string]any)
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	admin := func(path string, body any) map[string]any {
		t.Helper()
		return p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/"+path, body), 200)
	}
	admin("transaction-funding", map[string]any{"intent_id": collection["intent_id"], "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "e2e-bank-reconciled", "approvers": []string{"finance-a", "finance-b"}})
	testkit.Eventually(t, 120*time.Second, func() bool { return obligation()["state"] == "SETTLED" }, "the fee never settled after release")

	record := func() response {
		return p.asServiceActor(platform.AdminService, platform.PropertyManagerService, finance, "POST", "/internal/v1/fee-obligations/"+fid+"/remedy",
			map[string]any{"action": "RECORD_REFUND", "reason_code": "GOODWILL", "case_ref": "e2e-refund"})
	}
	if r := record(); r.status != 409 || !strings.Contains(string(r.body), "REFUND_NOT_CONFIRMED") {
		t.Fatalf("a refund that never happened was recorded: %d %s", r.status, r.body)
	}

	// The refund is reviewed and decided by separate people at payment-service.
	var business string
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT q.business_ref FROM locked_quotes q JOIN payment_intents i ON i.locked_quote_id=q.quote_id WHERE i.intent_id=$1`, collection["intent_id"]).Scan(&business); err != nil {
		t.Fatal(err)
	}
	now, line, net := time.Now().UTC(), collection["line_id"], collection["net_minor"]
	admin("remedy-policies", map[string]any{"policy_id": policy, "approval_ref": "e2e-fee-review", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600,
		"escalation_seconds": 3600, "reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true,
		"refund_strategies": []string{"ORIGINAL_INSTRUMENT"}, "evidence_services": []string{string(platform.IndividualOwnerService)}})
	evidence, caseID, authority := ids.New(), ids.New(), "manager-fee-refund:"+fid
	p.checked(p.asServiceActor(platform.IndividualOwnerService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: m.ownerID}, "POST", "/internal/v1/remedy-evidence",
		map[string]any{"evidence_id": evidence, "business_ref": business, "reference": "service-not-rendered:" + fid, "version": "1", "actor_ref": "inspector",
			"hash_ref": fmt.Sprintf("%x", sha256.Sum256([]byte(business+":"+ref))), "observed_at": now.Add(-time.Minute), "expires_at": now.Add(time.Hour)}), 200)
	admin("financial-cases", map[string]any{"case_id": caseID, "line_id": line, "kind": "REFUND_REVIEW", "contested_minor": net, "claimant_ref": "payer",
		"respondent_ref": "property-manager:" + m.mgrID.String(), "authority_ref": authority, "reason_ref": "service-not-rendered", "evidence_ids": []ids.ID{evidence}})
	admin("financial-case-facts", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{evidence}})
	admin("financial-case-decisions", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer",
		"evidence_ids": []ids.ID{evidence}, "outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
	request := map[string]any{"case_id": caseID, "line_id": line, "amount_minor": net, "destination_strategy": "ORIGINAL_INSTRUMENT", "authority_ref": authority,
		"approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{evidence}}
	mustStatus(t, p.asServiceActor(platform.PropertyManagerService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/refunds", request), 403)
	attempt := admin("refunds", request)
	if s := dataMap(t, m.pm("POST", "/fees/"+fid+"/readback", nil), 200)["state"]; s == "REFUNDED" {
		t.Fatal("a refund that the provider has not confirmed was reported as done")
	}
	admin("refunds/"+attempt["refund_id"].(string)+"/submit", nil)
	if s := admin("refunds/"+attempt["refund_id"].(string)+"/resolve", nil)["state"]; s != "CONFIRMED_REFUNDED" {
		t.Fatalf("provider refund %v", s)
	}
	for range 2 {
		if o := dataMap(t, m.pm("POST", "/fees/"+fid+"/readback", nil), 200); o["state"] != "REFUNDED" || o["collection"].(map[string]any)["refunded_minor"] != net {
			t.Fatalf("PM did not read the confirmed refund: %v", o)
		}
	}
	if r := m.pm("POST", "/payouts", map[string]any{"obligation_id": fid}); r.status < 400 {
		t.Fatalf("refunded earnings were paid out: %s", r.body)
	}
	p.paystack.mu.Lock()
	defer p.paystack.mu.Unlock()
	if len(p.paystack.charges) != 1 || len(p.paystack.refunds) != 1 {
		t.Fatalf("%d charges and %d refunds at the provider", len(p.paystack.charges), len(p.paystack.refunds))
	}
}
