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

// This is the deposit disclosed on managedListing's annual lease. Only the
// candidate's PLATFORM branch funds it. Rent is a separate debt (payFirstRent).
const ownerDepositFixture = "CF_TEST_OWNER_DEPOSIT"
const residentialDepositMinor = 50_000_000

// The lease, wallet, checkout, payment journal and source readback run in the
// actual services. Verification, finance approvals and provider settlement use
// signed fixtures and the local rail double. No landlord release is requested.
func checkOwnerDeposit(t *testing.T, p *platformEnv, m managedListing, tenancy string, agreement map[string]any, tenant serviceauth.Delegation, email string) {
	t.Helper()
	const kind = "deposit_obligation"
	const family = "RESIDENTIAL_DEPOSIT"
	const amount = float64(residentialDepositMinor)
	read := func(path string) map[string]any {
		t.Helper()
		return dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner"+path, nil, ""), 200)
	}
	deposit := func() map[string]any { return read("/tenancies/" + tenancy + "/deposit") }
	initial := deposit()
	id := idOf(initial)
	business := kind + ":" + id
	path := "/financial-business/" + id
	context := func() map[string]any { return read(path + "/context?business_type=" + kind) }
	receipt := func() map[string]any { return read(path + "/receipt?business_type=" + kind) }
	c := context()
	version := agreement["current_version"].(map[string]any)
	terms := version["terms"].(map[string]any)
	accepted := strconv.Itoa(int(version["version_no"].(float64)))
	party := "marketplace:" + tenant.ActorID.String()
	ownerID := read("/me")["account_id"].(string)
	if terms["deposit_handling"] != "PLATFORM" || terms["deposit_minor"] != amount || initial["amount_minor"] != amount ||
		initial["status"] != "REQUIRED" || initial["funded_minor"] != 0.0 || c["business_id"] != id || c["business_type"] != kind ||
		c["property_id"] != m.propertyID.String() || c["owner_account_id"] != ownerID || c["payer_source_ref"] != party ||
		c["agreement_ref"] != idOf(agreement) || c["agreement_version"] != accepted || c["amount_minor"] != amount || c["currency"] != "NGN" {
		t.Fatal("deposit context did not match the signed lease, property, payer and owner")
	}
	owner := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.MustParse(ownerID)}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	post := func(service platform.Service, actor serviceauth.Delegation, route string, body any) map[string]any {
		t.Helper()
		return p.checked(p.asServiceActor(service, platform.PaymentService, actor, "POST", "/internal/v1/"+route, body), 200)
	}
	wallet := post(platform.MarketplaceService, tenant, "wallets/ensure", map[string]any{
		"domain": "marketplace", "role": "CUSTOMER", "account_id": tenant.ActorID, "party_kind": "PERSON", "currency": "NGN", "legal_entity": "cosmicforge-ng", "registration_ref": party,
	})
	now := time.Now().UTC()
	p.checked(p.asServiceActor(platform.VerificationService, platform.PaymentService, serviceauth.Delegation{}, "PUT", "/internal/v1/financial-identities/"+wallet["identity_id"].(string)+"/verification", map[string]any{
		"verification_ref": ids.New().String(), "state": "VERIFIED", "expires_at": now.Add(2 * time.Hour),
	}), 200)
	policy, quote, authority := ids.New(), ids.New(), ids.New()
	post(platform.AdminService, finance, "financial-policies", map[string]any{
		"policy_id": policy, "policy_key": family, "version": "test-deposit-v1", "jurisdiction": c["country"], "currency": "NGN",
		"contract_type": "RESIDENTIAL_LEASE", "product": "SECURITY_DEPOSIT", "effective_from": now.Add(-time.Hour), "active": true,
		"approval_ref": "test-deposit", "cancellation_policy_ref": "test-deposit-cancellation", "refund_policy_ref": "test-deposit-refund",
		"dispute_policy_ref": "test-dispute", "adjustment_policy_ref": "test-adjustment", "release_conditions": []string{"MOVE_OUT", "APPROVED_CLAIM", "DISPUTE_DECISION"},
		"evidence_services": []string{string(platform.IndividualOwnerService)}, "schedules": []string{"ONE_TIME"},
	})
	consent := "signed-lease:" + idOf(agreement) + ":" + accepted
	post(platform.MarketplaceService, tenant, "beneficiary-authorities", map[string]any{
		"authority_id": authority, "wallet_id": wallet["wallet_id"], "domain": "marketplace", "role": "CUSTOMER", "business_ref": business,
		"legal_party_ref": party, "currency": "NGN", "legal_entity": "cosmicforge-ng", "components": []string{"DEPOSIT"},
		"evidence_ref": consent, "max_minor": residentialDepositMinor, "expires_at": now.Add(time.Hour),
	})
	post(platform.IndividualOwnerService, owner, "locked-quotes", map[string]any{
		"quote_id": quote, "domain": "individual-owner", "business_ref": business, "payer_wallet_id": wallet["wallet_id"],
		"payer_type": "TENANT", "payer_consent_ref": consent, "legal_party_ref": party, "quote_version": "test-deposit-v1",
		"agreement_ref": idOf(agreement), "agreement_version": accepted, "policy_id": policy, "currency": "NGN", "jurisdiction": c["country"],
		"schedule": "ONE_TIME", "amount_minor": residentialDepositMinor,
		"components": []map[string]any{{"component_ref": "deposit", "kind": "DEPOSIT", "amount_minor": residentialDepositMinor, "recurrence": "REFUNDABLE_DEPOSIT", "payer_ref": party}},
	})
	key := ids.New().String()
	checkout := func() map[string]any {
		return dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner"+path+"/collections", map[string]any{"business_type": kind, "quote_id": quote, "payer_email": email}, key), 200)
	}
	intent := checkout()
	ref := intent["reference"].(string)
	if ref == "" || intent["wallet_id"] != wallet["wallet_id"] || intent["amount_minor"] != amount || checkout()["intent_id"] != intent["intent_id"] {
		t.Fatal("deposit collection did not retain the tenant wallet, amount and intent")
	}
	if !p.paystack.pay(ref, "success") {
		t.Fatal("deposit was not submitted to the local test rail")
	}
	for i := 0; i < 2; i++ {
		if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
			t.Fatalf("deposit callback: HTTP %d", r.status)
		}
	}
	testkit.Eventually(t, 45*time.Second, func() bool { return receipt()["collection_state"] == "VERIFIED_SUCCESS" }, "tenant collection never verified")
	if receipt()["funding_confirmed"] != false || deposit()["funded_minor"] != 0.0 {
		t.Fatal("collection alone funded a tenant deposit")
	}
	post(platform.AdminService, finance, "transaction-funding", map[string]any{
		"intent_id": intent["intent_id"], "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-deposit-bank", "approvers": []string{"finance-a", "finance-b"},
	})
	allocate := func(lineKind string) response {
		return p.asUser(m.tok, "POST", "/api/v1/owner"+path+"/allocations", map[string]any{
			"business_type": kind, "lines": []map[string]any{{"component_ref": "deposit", "kind": lineKind, "amount_minor": residentialDepositMinor, "currency": "NGN", "authority_id": authority}},
		}, ids.New().String())
	}
	if r := allocate("BENEFICIARY"); r.status != 422 || !bytes.Contains(r.body, []byte("SEPARATE_DEPOSIT_REQUIRED")) {
		t.Fatalf("ordinary beneficiary allocation was not refused by source: %d %s", r.status, r.body)
	}
	allocation := dataMap(t, allocate("DEPOSIT"), 200)
	lines, _ := allocation["lines"].([]any)
	if len(lines) != 1 || allocation["intent_id"] != intent["intent_id"] || allocation["quote_id"] != quote.String() {
		t.Fatal("expected exactly one allocation against the deposit payment")
	}
	line := lines[0].(map[string]any)
	if line["kind"] != "DEPOSIT" || line["state"] != "PROTECTED" || line["wallet_id"] != wallet["wallet_id"] ||
		line["amount_minor"] != amount || line["released_minor"] != 0.0 || line["authority_id"] != authority.String() {
		t.Fatal("deposit left the tenant's protected allocation")
	}
	testkit.Eventually(t, 30*time.Second, func() bool {
		r := p.asUser(m.tok, "POST", "/api/v1/owner"+path+"/reconcile", map[string]string{"business_type": kind}, ids.New().String())
		if bytes.Contains(r.body, []byte("CORE_READBACK_IN_PROGRESS")) {
			return false
		}
		paid := dataMap(t, r, 200)
		payer, _ := paid["payer_context"].(map[string]any)
		if paid["intent_id"] != intent["intent_id"] || paid["funding_confirmed"] != true || paid["settlement_state"] != "SETTLED" || payer["source_account_id"] != tenant.ActorID.String() {
			t.Fatal("deposit readback does not match the tenant's settled charge")
		}
		return true
	}, "deposit reconciliation still busy")
	held := deposit()
	if idOf(held) != id || held["status"] != "HELD" || held["funded_minor"] != amount || held["released_minor"] != 0.0 || context()["payment_intent_ref"] != intent["intent_id"] {
		t.Fatal("owner did not retain the held deposit with the original Payment reference")
	}
	var count int
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT count(*) FROM collection_receipts c JOIN payment_intents i ON i.credited_journal_id=c.journal_id
     WHERE i.intent_id=$1 AND c.provider_account_id=i.provider_account_id AND c.external_ref=$2`, intent["intent_id"], ref).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one credited receipt after duplicate callbacks: %d %v", count, err)
	}
}
