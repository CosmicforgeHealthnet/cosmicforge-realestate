package e2e

import (
	"bytes"
	"strconv"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// payFirstRent collects the first annual rent of a signed platform lease and
// releases it to the landlord's earnings wallet. Every service is the real
// process; the money rail, the bank settlement and the identity decision are
// local test doubles. The obligation stays unpaid until payment-service has
// settled and allocated the money: a provider callback alone is not payment.
func payFirstRent(t *testing.T, p *platformEnv, m managedListing, rent map[string]any, tenant serviceauth.Delegation, email string) {
	t.Helper()
	const kind = "rent_obligation"
	id, tenancy, amount := idOf(rent), rent["tenancy_id"].(string), rent["amount_minor"].(float64)
	business, path := kind+":"+id, "/api/v1/owner/financial-business/"+id
	read := func(suffix string) map[string]any {
		t.Helper()
		return dataMap(t, p.asUser(m.tok, "GET", path+suffix+"?business_type="+kind, nil, ""), 200)
	}
	obligation := func() map[string]any {
		t.Helper()
		all := dataOf[[]map[string]any](t, mustStatus(t, p.asUser(m.tok, "GET", "/api/v1/owner/tenancies/"+tenancy+"/rent-obligations", nil, ""), 200))
		if len(all) != 1 || idOf(all[0]) != id {
			t.Fatal("the annual rent schedule changed while it was being paid")
		}
		return all[0]
	}
	context := read("/context")
	party := "marketplace:" + tenant.ActorID.String()
	owner := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.MustParse(context["owner_account_id"].(string))}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	if context["payer_source_ref"] != party || context["amount_minor"] != amount || context["currency"] != "NGN" {
		t.Fatalf("rent context does not match the lease: %v", context)
	}
	post := func(service platform.Service, actor serviceauth.Delegation, route string, body any) map[string]any {
		t.Helper()
		return p.checked(p.asServiceActor(service, platform.PaymentService, actor, "POST", "/internal/v1/"+route, body), 200)
	}
	now := time.Now().UTC()
	verified := func(wallet map[string]any) {
		t.Helper()
		p.checked(p.asServiceActor(platform.VerificationService, platform.PaymentService, serviceauth.Delegation{}, "PUT",
			"/internal/v1/financial-identities/"+wallet["identity_id"].(string)+"/verification",
			map[string]any{"verification_ref": ids.New().String(), "state": "VERIFIED", "expires_at": now.Add(2 * time.Hour)}), 200)
	}
	payer := post(platform.MarketplaceService, tenant, "wallets/ensure", map[string]any{
		"domain": "marketplace", "role": "CUSTOMER", "account_id": tenant.ActorID, "party_kind": "PERSON", "currency": "NGN", "legal_entity": "cosmicforge-ng", "registration_ref": party,
	})
	landlord := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/financial-wallet", nil, ""), 200)
	earnings := landlord["wallet"].(map[string]any)
	verified(earnings)

	policy, quote, authority := ids.New(), ids.New(), ids.New()
	post(platform.AdminService, finance, "financial-policies", map[string]any{
		"policy_id": policy, "policy_key": "RESIDENTIAL_INITIAL", "version": "test-rent-v1", "jurisdiction": context["country"], "currency": "NGN",
		"contract_type": "RESIDENTIAL_LEASE", "product": "ANNUAL_RENT", "effective_from": now.Add(-time.Hour), "active": true,
		"approval_ref": "test-rent", "cancellation_policy_ref": "test-rent-cancellation", "refund_policy_ref": "test-rent-refund",
		"dispute_policy_ref": "test-dispute", "adjustment_policy_ref": "test-adjustment", "release_conditions": []string{"SIGNED_AGREEMENT"},
		"evidence_services": []string{string(platform.IndividualOwnerService)}, "schedules": []string{"ANNUAL"},
	})
	post(platform.IndividualOwnerService, owner, "beneficiary-authorities", map[string]any{
		"authority_id": authority, "wallet_id": earnings["wallet_id"], "domain": "individual-owner", "role": "OWNER", "business_ref": business,
		"legal_party_ref": landlord["canonical_party_ref"], "currency": "NGN", "legal_entity": "cosmicforge-ng", "components": []string{"RENT"},
		"evidence_ref": m.propertyID.String(), "ownership_bps": 10000, "max_minor": amount, "expires_at": now.Add(time.Hour),
	})
	lock := func(quote ids.ID, minor float64) {
		t.Helper()
		post(platform.IndividualOwnerService, owner, "locked-quotes", map[string]any{
			"quote_id": quote, "domain": "individual-owner", "business_ref": business, "payer_wallet_id": payer["wallet_id"],
			"payer_type": "TENANT", "payer_consent_ref": "signed-lease:" + context["agreement_ref"].(string), "legal_party_ref": party,
			"quote_version": "test-rent-v1", "agreement_ref": context["agreement_ref"], "agreement_version": context["agreement_version"],
			"policy_id": policy, "currency": "NGN", "jurisdiction": context["country"], "schedule": "ANNUAL", "amount_minor": minor,
			"components": []map[string]any{{"component_ref": "rent", "kind": "RENT", "amount_minor": minor, "recurrence": "RECURRING", "payer_ref": party}},
		})
	}
	collect := func(quote ids.ID, key string) response {
		return p.asUser(m.tok, "POST", path+"/collections", map[string]any{"business_type": kind, "quote_id": quote, "payer_email": email}, key)
	}
	// A quote that differs from the signed rent cannot be collected.
	inflated := ids.New()
	lock(inflated, amount+100)
	if r := collect(inflated, ids.New().String()); r.status < 400 || !bytes.Contains(r.body, []byte("LOCKED_QUOTE_CONTEXT_MISMATCH")) {
		t.Fatalf("a rent above the signed lease was accepted: %d %s", r.status, r.body)
	}
	lock(quote, amount)
	key := ids.New().String()
	intent := dataMap(t, collect(quote, key), 200)
	if again := dataMap(t, collect(quote, key), 200); again["intent_id"] != intent["intent_id"] || intent["wallet_id"] != payer["wallet_id"] || intent["amount_minor"] != amount {
		t.Fatal("repeating the rent request changed the payer, the amount or the charge")
	}
	ref := intent["reference"].(string)
	if !p.paystack.pay(ref, "success") {
		t.Fatal("the rent never reached the local test rail")
	}
	for range 2 {
		if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
			t.Fatalf("rent callback: HTTP %d", r.status)
		}
	}
	testkit.Eventually(t, 45*time.Second, func() bool { return read("/receipt")["collection_state"] == "VERIFIED_SUCCESS" }, "the rent collection was never verified")
	if o := obligation(); o["paid_minor"] != 0.0 || o["status"] == "PAID" {
		t.Fatal("a provider callback alone marked the rent as paid")
	}
	if denied := p.pmCommand(t, m, "TENANCY_MOVE_IN", map[string]any{"tenancy_id": tenancy}, ""); denied["reason_code"] != "INITIAL_RENT_UNPAID" {
		t.Fatalf("the tenant moved in on unsettled rent: %v", denied)
	}
	post(platform.AdminService, finance, "transaction-funding", map[string]any{
		"intent_id": intent["intent_id"], "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-rent-bank", "approvers": []string{"finance-a", "finance-b"},
	})
	allocation := p.ownerCommand(m.tok, "/financial-business/"+id+"/allocations", map[string]any{"business_type": kind, "lines": []map[string]any{
		{"component_ref": "rent", "kind": "BENEFICIARY", "amount_minor": amount, "currency": "NGN", "authority_id": authority},
	}})
	lines, _ := allocation["lines"].([]any)
	if len(lines) != 1 || allocation["intent_id"] != intent["intent_id"] {
		t.Fatalf("rent allocation %v", allocation)
	}
	line := lines[0].(map[string]any)["line_id"].(string)
	reconcile := func() {
		t.Helper()
		testkit.Eventually(t, 30*time.Second, func() bool {
			r := p.asUser(m.tok, "POST", path+"/reconcile", map[string]string{"business_type": kind}, ids.New().String())
			if bytes.Contains(r.body, []byte("CORE_READBACK_IN_PROGRESS")) {
				return false
			}
			mustStatus(t, r, 200)
			return true
		}, "rent reconciliation still busy")
	}
	reconcile()
	reconcile()
	if o := obligation(); o["status"] != "PAID" || o["paid_minor"] != amount || o["refunded_minor"] != 0.0 {
		t.Fatalf("settled rent is not PAID exactly once: %v", o)
	}

	// Release needs the owner service's own recorded fact, not the caller's word.
	evidence := ids.New()
	release := map[string]any{"business_type": kind, "line_id": line, "amount_minor": amount, "policy_version": "test-rent-v1", "evidence_ids": []ids.ID{evidence}}
	if r := p.asUser(m.tok, "POST", path+"/releases", release, ids.New().String()); r.status < 400 {
		t.Fatalf("rent was released without evidence: %s", r.body)
	}
	p.ownerCommand(m.tok, "/financial-business/"+id+"/release-evidence", map[string]any{"business_type": kind, "evidence_id": evidence, "line_id": line,
		"condition": "SIGNED_AGREEMENT", "expires_at": now.Add(time.Hour)})
	releaseKey := ids.New().String()
	first := dataMap(t, p.asUser(m.tok, "POST", path+"/releases", release, releaseKey), 200)
	if again := dataMap(t, p.asUser(m.tok, "POST", path+"/releases", release, releaseKey), 200); again["journal_id"] != first["journal_id"] {
		t.Fatal("repeating the release paid the landlord twice")
	}
	var receipts, unbalanced int
	var wallet string
	var released int64
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM collection_receipts c JOIN payment_intents i ON i.credited_journal_id=c.journal_id WHERE i.intent_id=$1),
		(SELECT count(*) FROM (SELECT journal_id FROM journal_entries GROUP BY journal_id HAVING sum(CASE WHEN side='DEBIT' THEN amount_minor ELSE -amount_minor END)<>0) b),
		l.wallet_id::text, l.released_minor FROM allocation_lines l WHERE l.line_id=$2`, intent["intent_id"], line).Scan(&receipts, &unbalanced, &wallet, &released); err != nil {
		t.Fatal(err)
	}
	if receipts != 1 || unbalanced != 0 || wallet != earnings["wallet_id"] || strconv.FormatInt(released, 10) != strconv.FormatFloat(amount, 'f', 0, 64) {
		t.Fatalf("rent ledger: %d receipts, %d unbalanced journals, %d released", receipts, unbalanced, released)
	}
}
