package e2e

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// POJ-11 keeps the Owner booking, guest wallet and payment separate. Signed
// service fixtures issue the accepted quote and Admin decisions. Only the
// local Paystack double simulates moving funds.
func TestOwnerShortletPaymentRefundRealProcess(t *testing.T) {
	p := startOwnerPlatformWithRefunds(t, nil, true, true, true, true)
	tok, ownerID := p.activeOwner(t)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	identity := p.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("guest host "))
	proof := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/verification", map[string]any{
		"evidence": []map[string]any{{"media_id": identity, "evidence_type": "ID_DOCUMENT_FRONT"}},
	}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/verification", nil, "")
		return r.status == 200 && bytes.Contains(r.body, []byte(`"status":"VERIFIED"`))
	}, "host identity not verified")
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("host deed "))
	pid, lid := p.primaryListing(tok, "RESIDENTIAL", "APARTMENT", "SHORT_LET",
		map[string]any{"max_guests": 2, "min_nights": 1, "check_in_time": "00:00", "check_out_time": "11:00"},
		map[string]any{"currency": "NGN", "base_amount_minor": 5000000, "base_period": "NIGHT", "payment_cycle": "PER_STAY"}, 5, deed)
	recovery := p.secureOwnerFixture(tok)
	listing := "/api/v1/owner/listings/" + lid.String() + "/shortlet"
	p.checked(p.ifMatch(tok, "PUT", listing+"/settings", 0, map[string]any{
		"max_guests": 2, "min_nights": 1, "max_nights": 30, "check_in_time": "00:00", "check_out_time": "11:00",
		"instant_book": true, "guest_verification_required": false, "payment_collection": "PLATFORM",
		"cancellation_policy": "FLEXIBLE", "turnover_buffer_days": 1,
	}), 200)

	email := "stay-" + ids.New().String()[24:] + "@example.com"
	guestToken, guestID := p.domainAccount(platform.DomainMarketplace, email)
	guest := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: guestID}
	owner := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ownerID}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	post := func(s platform.Service, d serviceauth.Delegation, path string, body any) map[string]any {
		t.Helper()
		return p.checked(p.asServiceActor(s, platform.PaymentService, d, "POST", "/internal/v1/"+path, body), 200)
	}
	admin := func(path string, body any) map[string]any {
		t.Helper()
		return post(platform.AdminService, finance, path, body)
	}
	date := p.propertyLocalNow(tok, pid).AddDate(0, 0, 8)
	from, to := date.Format(time.DateOnly), date.AddDate(0, 0, 1).Format(time.DateOnly)
	const bookings = "/customer-shortlet-bookings"
	const customer = "/api/v1/marketplace/personal/shortlets"
	var b map[string]any
	var otherToken string
	if consolidatePropertyOperations() {
		otherToken, _ = p.domainAccount(platform.DomainMarketplace, "other-stay-"+ids.New().String()[24:]+"@example.com")
		quote := dataMap(t, p.asUser(guestToken, "POST", customer+"/quote", map[string]any{
			"listing_id": lid, "check_in": from, "check_out": to, "guests": 1,
		}, ids.New().String()), 201)
		expected := quote["expected_price"].(map[string]any)
		if quote["source"] != "OWNER" || quote["listing_id"] != lid.String() || quote["check_in"] != from ||
			quote["check_out"] != to || quote["guests"] != 1.0 || expected["currency"] != "NGN" || expected["total_minor"] != 5000000.0 {
			t.Fatal("Marketplace quote lost the exact source stay or price")
		}
		input := map[string]any{"quote_id": quote["quote_id"]}
		key := ids.New().String()
		mustStatus(t, p.asUser(otherToken, "POST", customer+"/bookings", input, key), 404)
		b = dataMap(t, p.asUser(guestToken, "POST", customer+"/bookings", input, key), 201)
		replay := dataMap(t, p.asUser(guestToken, "POST", customer+"/bookings", input, key), 201)
		if b["id"] != replay["id"] || b["source"] != "OWNER" || b["listing_id"] != lid.String() ||
			b["pricing_version_id"] != expected["pricing_version_id"] || b["total_minor"] != expected["total_minor"] ||
			b["check_in"] != from || b["check_out"] != to || b["guests"] != 1.0 || b["payment_collection"] != "PLATFORM" {
			t.Fatal("Marketplace booking lost the accepted quote or replay identity")
		}
		p.verifyOwnerBookingNotification(t, ownerID, from)
		bookingPath := customer + "/bookings/" + idOf(b)
		mustStatus(t, p.asUser(otherToken, "GET", bookingPath, nil, ""), 404)
		if current := dataMap(t, p.asUser(guestToken, "GET", bookingPath, nil, ""), 200); current["id"] != b["id"] || current["status"] != "PENDING_PAYMENT" {
			t.Fatal("Marketplace did not return the guest's pending booking")
		}
	} else {
		b = p.checked(p.actor(platform.MarketplaceService, guest, "POST", bookings, map[string]any{
			"listing_id": lid, "check_in": from, "check_out": to, "guests": 1,
			"guest_list": []map[string]any{{"display_name": "Test guest", "primary": true}},
		}), 201)
	}
	const amount = 5000000
	const kind = "shortlet_booking"
	id := idOf(b)
	business := kind + ":" + id
	path := "/api/v1/owner/financial-business/" + id
	get := func(suffix string) map[string]any {
		t.Helper()
		return dataMap(t, p.asUser(tok, "GET", path+suffix+"?business_type="+kind, nil, ""), 200)
	}
	stay := func() map[string]any {
		t.Helper()
		return dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/shortlet/bookings/"+id, nil, ""), 200)
	}
	party := "marketplace:" + guestID.String()
	context := get("/context")
	if b["status"] != "PENDING_PAYMENT" || stay()["customer_ref_id"] != guestID.String() || b["total_minor"] != float64(amount) ||
		context["payer_source_ref"] != party || context["owner_account_id"] != ownerID.String() ||
		context["agreement_ref"] != id || context["agreement_version"] != b["pricing_version_id"] || context["currency"] != "NGN" || context["amount_minor"] != float64(amount) {
		t.Fatal("guest or accepted stay price changed")
	}
	host := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/financial-wallet", nil, ""), 200)
	hostWallet := host["wallet"].(map[string]any)
	p.checked(p.asServiceActor(platform.IndividualOwnerService, platform.VerificationService, owner, "POST", "/internal/v1/financial-attestations", map[string]any{
		"verification_id": proof["verification_id"], "financial_identity_id": hostWallet["identity_id"],
	}), 200)
	wallet := post(platform.MarketplaceService, guest, "wallets/ensure", map[string]any{
		"account_id": guestID, "domain": "marketplace", "role": "CUSTOMER", "party_kind": "PERSON", "currency": "NGN", "legal_entity": "cosmicforge-ng", "registration_ref": party,
	})
	var ledger func(string, string, int64)
	if consolidatePropertyOperations() {
		ledger = p.stayLedger(t, owner, guest, hostWallet, wallet, proof["verification_id"].(string))
	}
	now := time.Now().UTC()
	policy, quote, aid := ids.New(), ids.New(), ids.New()
	admin("financial-policies", map[string]any{
		"policy_id": policy, "policy_key": "SHORT_LET", "version": "fixture-stay-v1", "jurisdiction": context["country"], "currency": "NGN",
		"contract_type": "SHORTLET_BOOKING", "product": "ACCOMMODATION", "effective_from": now.Add(-time.Hour), "active": true,
		"approval_ref": "test-stay", "cancellation_policy_ref": "FLEXIBLE", "refund_policy_ref": "test-return",
		"dispute_policy_ref": "test-dispute", "adjustment_policy_ref": "test-adjustment", "release_conditions": []string{"CHECK_IN"},
		"evidence_services": []string{string(platform.IndividualOwnerService)}, "schedules": []string{"ONE_TIME"},
		"withdrawal_limit_minor": 1000000000, "dual_approval_above_minor": 100000000,
	})
	post(platform.IndividualOwnerService, owner, "beneficiary-authorities", map[string]any{
		"authority_id": aid, "wallet_id": hostWallet["wallet_id"], "domain": "individual-owner", "role": "OWNER",
		"business_ref": business, "legal_party_ref": host["canonical_party_ref"], "currency": "NGN", "legal_entity": "cosmicforge-ng",
		"components": []string{"ACCOMMODATION"}, "evidence_ref": pid.String(), "ownership_bps": 10000, "max_minor": amount, "expires_at": now.Add(time.Hour),
	})
	post(platform.IndividualOwnerService, owner, "locked-quotes", map[string]any{
		"quote_id": quote, "domain": "individual-owner", "business_ref": business, "payer_wallet_id": wallet["wallet_id"],
		"payer_type": "GUEST", "payer_consent_ref": "test-booking:" + id, "legal_party_ref": party,
		"quote_version": "fixture-stay-v1", "agreement_ref": id, "agreement_version": b["pricing_version_id"], "policy_id": policy,
		"currency": "NGN", "jurisdiction": context["country"], "schedule": "ONE_TIME", "amount_minor": amount,
		"components": []map[string]any{{"component_ref": "stay", "kind": "ACCOMMODATION", "amount_minor": amount, "recurrence": "ONE_TIME", "payer_ref": party}},
	})
	key := ids.New().String()
	input := map[string]any{"business_type": kind, "quote_id": quote, "payer_email": email}
	checkout := func() map[string]any {
		t.Helper()
		return dataMap(t, p.asUser(tok, "POST", path+"/collections", input, key), 200)
	}
	intent := checkout()
	if intent["wallet_id"] != wallet["wallet_id"] || checkout()["intent_id"] != intent["intent_id"] {
		t.Fatal("checkout replay changed payer or intent")
	}
	ref, ok := strings.CutPrefix(intent["checkout_url"].(string), "https://checkout.paystack.test/")
	if !ok || ref == "" || ref != intent["reference"] {
		t.Fatal("checkout reference changed")
	}
	if consolidatePropertyOperations() {
		// POJ-24. The source has already issued a charge. Neither a provider
		// ambiguity nor adopting a personal alias can authorize another one.
		assertPending := func(state string) {
			t.Helper()
			receipt := get("/receipt")
			q := receipt["quote"].(map[string]any)
			payer := receipt["payer_context"].(map[string]any)
			if receipt["collection_state"] != state || receipt["settlement_state"] != "PENDING" || receipt["funding_confirmed"] != false ||
				receipt["intent_id"] != intent["intent_id"] || q["quote_id"] != quote.String() || q["business_ref"] != business ||
				q["domain"] != "individual-owner" || q["payer_wallet_id"] != wallet["wallet_id"] || payer["source_account_id"] != guestID.String() ||
				stay()["status"] != "PENDING_PAYMENT" {
				t.Fatalf("expected original unpaid %s collection, got %v", state, receipt["collection_state"])
			}
		}
		observe := func(status, want string) {
			t.Helper()
			if !p.paystack.pay(ref, status) {
				t.Fatal("missing original charge")
			}
			current := post(platform.IndividualOwnerService, owner, "payment-intents/"+intent["intent_id"].(string)+"/verify", nil)
			if current["state"] != want || current["reference"] != ref || current["intent_id"] != intent["intent_id"] {
				t.Fatalf("expected %s provider readback", want)
			}
			assertPending(want)
		}
		observe("unrecognized", "UNKNOWN_OUTCOME")
		observe("pending", "PENDING")
		alias := p.verifyPersonalWorkspace(tok, recovery, ownerID, pid)
		p.restartOwner()
		const personal = "/api/v1/property-operations/personal"
		detail := p.asUser(alias.access, "GET", personal+"/properties/"+alias.property.String(), nil, "")
		if detail.header.Get("X-Canonical-Property-ID") != alias.property.String() || idOf(dataMap(t, detail, 200)) != pid.String() {
			t.Fatal("adopted property lost its original binding after restart")
		}
		mustStatus(t, p.asUser(alias.access, "POST", personal+"/financial-business/"+id+"/collections", input, key), 403)
		if !reflect.DeepEqual(checkout(), intent) {
			t.Fatal("adopting a property changed the original keyed collection response")
		}
		assertPending("PENDING")
	}
	if !p.paystack.pay(ref, "success") {
		t.Fatal("missing test charge")
	}
	webhook := func() {
		t.Helper()
		if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
			t.Fatalf("shortlet webhook failed %d", r.status)
		}
	}
	webhook()
	testkit.Eventually(t, 45*time.Second, func() bool { return get("/receipt")["collection_state"] == "VERIFIED_SUCCESS" }, "guest collection unverified")
	var receiptID, journalID ids.ID
	if consolidatePropertyOperations() {
		err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT c.receipt_id,c.journal_id
			FROM collection_receipts c JOIN payment_intents i ON i.credited_journal_id=c.journal_id
			WHERE i.intent_id=$1 AND c.provider_account_id=i.provider_account_id AND c.external_ref=$2`,
			intent["intent_id"], ref).Scan(&receiptID, &journalID)
		if err != nil {
			t.Fatal(err)
		}
	}
	webhook()
	if get("/receipt")["funding_confirmed"] != false || stay()["status"] != "PENDING_PAYMENT" {
		t.Fatal("guest confirmed from collection alone")
	}
	if ledger != nil {
		ledger(intent["pool_id"].(string), "PAYMENT_PENDING", amount)
	}
	admin("transaction-funding", map[string]any{"intent_id": intent["intent_id"], "settlement_ref": p.paystack.settle(ref),
		"cash_evidence_ref": "test-stay-bank", "approvers": []string{"finance-a", "finance-b"}})
	allocation := p.ownerCommand(tok, "/financial-business/"+id+"/allocations", map[string]any{"business_type": kind, "lines": []map[string]any{
		{"component_ref": "stay", "kind": "BENEFICIARY", "amount_minor": amount, "currency": "NGN", "authority_id": aid},
	}})
	if allocation["intent_id"] != intent["intent_id"] || len(allocation["lines"].([]any)) != 1 {
		t.Fatal("unexpected stay allocation")
	}
	line := allocation["lines"].([]any)[0].(map[string]any)
	reconcile := func() map[string]any {
		t.Helper()
		var result map[string]any
		testkit.Eventually(t, 30*time.Second, func() bool {
			r := p.asUser(tok, "POST", path+"/reconcile", map[string]string{"business_type": kind}, ids.New().String())
			if bytes.Contains(r.body, []byte("CORE_READBACK_IN_PROGRESS")) {
				return false
			}
			result = dataMap(t, r, 200)
			return true
		}, "concurrent booking reconciliation never finished")
		return result
	}
	paid := reconcile()
	if current := stay(); current["status"] != "CONFIRMED" || current["paid_minor"] != float64(amount) || paid["settlement_state"] != "SETTLED" ||
		paid["payer_context"].(map[string]any)["source_account_id"] != guestID.String() || paid["funding_confirmed"] != true {
		t.Fatal("funded guest booking not confirmed")
	}

	if ledger != nil {
		ledger(intent["pool_id"].(string), "PROTECTED", amount)
	}
	var cancelled map[string]any
	if consolidatePropertyOperations() {
		cancel := func(token, key string) response {
			return p.asUser(token, "POST", customer+"/bookings/"+id+"/cancel", map[string]any{}, key)
		}
		key := ids.New().String()
		mustStatus(t, cancel(otherToken, key), 404)
		view := dataMap(t, cancel(guestToken, key), 200)
		if view["id"] != id || view["status"] != "CANCELLED" || view["cancelled_by"] != "GUEST" {
			t.Fatal("Marketplace did not return the original guest's cancellation")
		}
		cancelled = stay()
	} else {
		cancel := func(who serviceauth.Delegation) response {
			return p.actor(platform.MarketplaceService, who, "POST", bookings+"/"+id+"/action", map[string]string{"action": "CANCEL"})
		}
		mustStatus(t, cancel(serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}), 404)
		cancelled = dataMap(t, cancel(guest), 200)
	}
	if cancelled["status"] != "CANCELLED" || cancelled["cancelled_by"] != "GUEST" || cancelled["refund_due_minor"] != float64(amount) || cancelled["refunded_minor"] != 0.0 {
		t.Fatal("cancellation lost the amount due or marked it paid prematurely")
	}
	calendar := dataOf[[]struct{ Status string }](t, mustStatus(t, p.asUser(tok, "GET", listing+"/calendar?from="+from+"&to="+to, nil, ""), 200))
	if len(calendar) != 2 || calendar[0].Status != "AVAILABLE" || calendar[1].Status != "AVAILABLE" {
		t.Fatal("cancelled stay or turnover still held")
	}

	admin("remedy-policies", map[string]any{
		"policy_id": policy, "approval_ref": "test-stay-review", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600,
		"refund_seconds": 3600, "escalation_seconds": 3600, "reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60,
		"dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"ORIGINAL_INSTRUMENT"}, "evidence_services": []string{string(platform.IndividualOwnerService)},
	})
	ev, caseID := ids.New(), ids.New()
	post(platform.IndividualOwnerService, owner, "remedy-evidence", map[string]any{
		"evidence_id": ev, "business_ref": business, "reference": "guest-cancelled:" + id, "version": fmt.Sprint(cancelled["version"]),
		"actor_ref": party, "hash_ref": fmt.Sprintf("%x", sha256.Sum256([]byte(business+":"+ref))),
		"observed_at": time.Now().Add(-time.Second), "expires_at": now.Add(time.Hour),
	})
	authority := business + ":owner-decision"
	review := dataMap(t, p.asUser(tok, "POST", path+"/cases", map[string]any{
		"business_type": kind, "case_id": caseID, "line_id": line["line_id"], "kind": "REFUND_REVIEW",
		"contested_minor": amount, "reason_ref": "guest-cancellation", "evidence_ids": []ids.ID{ev},
	}, ids.New().String()), 200)
	if review["intent_id"] != intent["intent_id"] || review["case_id"] != caseID.String() || review["authority_ref"] != authority || review["respondent_ref"] != party {
		t.Fatal("financial case not bound to original guest and intent")
	}
	admin("financial-case-facts", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{ev}})
	admin("financial-case-decisions", map[string]any{
		"case_id": caseID, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority,
		"reason_ref": "return-payer", "evidence_ids": []ids.ID{ev}, "outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer",
		"executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"},
	})
	request := map[string]any{
		"case_id": caseID, "line_id": line["line_id"], "amount_minor": amount, "destination_strategy": "ORIGINAL_INSTRUMENT",
		"authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{ev},
	}
	mustStatus(t, p.asServiceActor(platform.MarketplaceService, platform.PaymentService, guest, "POST", "/internal/v1/refunds", request), 403)
	attempt := admin("refunds", request)
	if attempt["intent_id"] != intent["intent_id"] || attempt["payer_wallet_id"] != wallet["wallet_id"] || attempt["original_reference"] != ref ||
		get("/receipt")["refund_pending_minor"] != float64(amount) || stay()["refunded_minor"] != 0.0 {
		t.Fatal("refund must remain pending on the original guest instrument")
	}
	if ledger != nil {
		ledger(intent["pool_id"].(string), "REFUND_PENDING", amount)
	}
	refund := "refunds/" + attempt["refund_id"].(string)
	admin(refund+"/submit", nil)
	if admin(refund+"/resolve", nil)["state"] != "CONFIRMED_REFUNDED" {
		t.Fatal("original instrument refund not verified")
	}
	dataMap(t, p.asUser(tok, "POST", path+"/resource-links", map[string]any{
		"business_type": kind, "resource_type": "REFUND", "resource_id": attempt["refund_id"],
	}, ids.New().String()), 200)
	for range 2 {
		res := reconcile()
		current := stay()
		if res["intent_id"] != intent["intent_id"] || res["refunded_minor"] != float64(amount) || len(res["allocations"].([]any)) != 1 ||
			current["status"] != "CANCELLED" || current["paid_minor"] != float64(amount) || current["refunded_minor"] != float64(amount) || current["refund_due_minor"] != float64(amount) {
			t.Fatal("refund replay changed the original stay or payment")
		}
	}
	if consolidatePropertyOperations() {
		ledger(intent["pool_id"].(string), "REFUNDED", 0)
		// Read-only cross-checks in the two disposable databases. One binding,
		// credited journal, allocation and original-instrument remedy survive.
		var preserved bool
		err := p.ownerDB.Pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM financial_core_business_bindings
			WHERE business_type='shortlet_booking' AND business_id=$1 AND property_id=$2 AND owner_account_id=$3
			AND quote_id=$4 AND intent_id=$5 AND amount_minor=$6 AND currency='NGN')`,
			id, pid, ownerID, quote, intent["intent_id"], amount).Scan(&preserved)
		if err != nil || !preserved {
			t.Fatalf("original Owner binding missing: %v", err)
		}
		err = p.paymentDB.Pool.QueryRow(t.Context(), `SELECT COUNT(*)=1 FROM payment_intents i
			JOIN locked_quotes q ON q.quote_id=i.locked_quote_id
			JOIN collection_receipts c ON c.journal_id=i.credited_journal_id AND c.provider_account_id=i.provider_account_id
			JOIN allocation_snapshots a ON a.intent_id=i.intent_id
			JOIN allocation_lines l ON l.allocation_id=a.allocation_id
			JOIN financial_cases f ON f.line_id=l.line_id
			JOIN refund_attempts r ON r.case_id=f.case_id AND r.intent_id=i.intent_id AND r.line_id=l.line_id
			WHERE i.intent_id=$1 AND i.provider_reference=$2 AND i.source_service='individual-owner-service'
			AND q.quote_id=$3 AND q.source_service=i.source_service AND q.source_domain='individual-owner' AND q.business_ref=$4
			AND c.receipt_id=$5 AND c.journal_id=$6 AND c.external_ref=$2 AND c.amount_minor=$7 AND c.currency='NGN'
			AND c.wallet_id=q.payer_wallet_id AND c.wallet_id=r.payer_wallet_id
			AND a.allocation_id=$8 AND l.line_id=$9 AND f.case_id=$10 AND r.refund_id=$11
			AND r.original_reference=$2 AND r.state='CONFIRMED_REFUNDED' AND r.terminal_journal_id IS NOT NULL
			AND (SELECT count(*) FROM payment_intents)=1 AND (SELECT count(*) FROM collection_receipts)=1
			AND (SELECT count(*) FROM allocation_snapshots)=1 AND (SELECT count(*) FROM refund_attempts)=1`,
			intent["intent_id"], ref, quote, business, receiptID, journalID, amount, allocation["allocation_id"], line["line_id"], caseID, attempt["refund_id"]).Scan(&preserved)
		if err != nil || !preserved {
			t.Fatalf("Payment lineage or original receipt changed: %v", err)
		}
	}
	p.paystack.mu.Lock()
	defer p.paystack.mu.Unlock()
	returned := p.paystack.refunds["1"]
	if len(p.paystack.charges) != 1 || len(p.paystack.refunds) != 1 || !returned.Confirmed || returned.Charge != ref || returned.Currency != "NGN" || returned.Amount != amount {
		t.Fatal("expected one charge and one confirmed refund of that charge")
	}
}
