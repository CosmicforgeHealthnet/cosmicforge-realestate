package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func providerTestPolicy(t *testing.T, p *crossEnv, key, contract, product, component string) ids.ID {
	t.Helper()
	finance := p.policyAdmins()
	policy := hotelPolicyDraft(key+"-test-v1", time.Now().UTC().Add(-time.Hour))
	policy["policy_key"], policy["contract_type"], policy["product"] = key, contract, product
	if key == "ARTISAN_SERVICE" {
		policy["withdrawal_limit_minor"], policy["dual_approval_above_minor"] = 150000, 1
	}
	policy["release_conditions"] = []string{"ACCEPTANCE"}
	policy["evidence_services"] = []string{string(platform.MarketplaceService)}
	rule := func(bearer string, bps int) []any {
		return []any{map[string]any{"component": component, "bearer": bearer, "base": "COMPONENT_GROSS", "contract_ref": "fixture-only", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}}
	}
	policy["component_fees"], policy["component_taxes"] = rule("BENEFICIARY", 200), rule("PAYER", 100)
	policyID, version := finance.draftAndSubmit(p, policy)
	finance.approve(p, finance.approver, finance.approverMFA, policyID, version)
	mustStatus(t, finance.call(p, finance.author, "POST", "/financial-policies/"+policyID.String()+"/activate", map[string]any{}, ""), 200)
	return policyID
}

func providerRoute(t *testing.T, p *crossEnv, token, method, path string, body any, status int) map[string]any {
	t.Helper()
	key := ""
	if method == "POST" {
		key = ids.New().String()
	}
	r := p.asUser(token, method, path, body, key)
	if r.status != status {
		t.Fatalf("%s %s expected %d got %d: %s", method, path, status, r.status, r.body)
	}
	if status >= 400 {
		return nil
	}
	return p.checked(r, status)
}

// First collect and allocate. Only a separate verified settlement can make
// the payment available for release or for production to start.
func fundProviderCharge(t *testing.T, p *crossEnv, buyer, path string, consent map[string]any, beforeFunding ...func()) string {
	t.Helper()
	key := ids.New().String()
	purchase := func() map[string]any {
		t.Helper()
		return p.checked(p.asUser(buyer, "POST", path, consent, key), 200)
	}
	charge := purchase()
	intent, ok := charge["intent_id"].(string)
	url, _ := charge["checkout_url"].(string)
	if !ok || intent == "" || !strings.HasPrefix(url, "https://checkout.paystack.test/") || charge["amount_minor"] != consent["amount_minor"] || charge["currency"] != "NGN" {
		t.Fatal("hosted checkout", charge)
	}
	if purchase()["intent_id"] != intent {
		t.Fatal("checkout replay changed intent")
	}
	for _, before := range beforeFunding {
		before()
	}
	ref := strings.TrimPrefix(url, "https://checkout.paystack.test/")
	if !p.paystack.pay(ref, "success") {
		t.Fatal("test rail missing charge")
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
		t.Fatal(string(r.body))
	}
	status := func() map[string]any { return providerRoute(t, p, buyer, "POST", path+"/status", nil, 200) }
	eventually(t, 90*time.Second, "verified charge before settlement", func() bool {
		snapshot := status()
		if snapshot["state"] == "FUNDED" {
			t.Fatal("release before settlement", snapshot)
		}
		return snapshot["intent_id"] == intent && snapshot["payment_state"] == "VERIFIED_SUCCESS"
	})
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", map[string]any{"intent_id": intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-bank-" + intent, "approvers": []string{"finance-a", "finance-b"}}, ids.New().String()), 200)
	eventually(t, 90*time.Second, "funded visit or factory payment", func() bool { return status()["state"] == "FUNDED" })
	return intent
}

func exerciseBookingPayment(t *testing.T, p *crossEnv, workspace, provider, buyer, other, booking, unverifiedSession, verificationRef string) {
	t.Helper()
	t.Log("Direct repair payment after acceptance")
	providerTestPolicy(t, p, "ARTISAN_SERVICE", "VISIT", "SERVICE", "LABOUR")
	owner := platform.VendorArtisanAPIPrefix + "/artisan/bookings/" + booking
	buyerPath := "/api/v1/marketplace/service-bookings/" + booking + "/payment"
	providerRoute(t, p, provider, "POST", owner+"/earnings", map[string]int{"version": 9}, 409)
	terms := providerRoute(t, p, provider, "POST", owner+"/earnings", map[string]int{"version": 10}, 200)
	if terms["labour_minor"] != 153000.0 || terms["state"] != "READY" {
		t.Fatal("approved labour including revision", terms)
	}
	providerRoute(t, p, other, "GET", buyerPath, nil, 404)
	review := providerRoute(t, p, buyer, "GET", buyerPath, nil, 200)
	if review["payment_id"] != terms["payment_id"] || review["amount_minor"] != 154530.0 {
		t.Fatal("booking amount and payer tax", review)
	}
	consent := map[string]any{"payment_id": review["payment_id"], "amount_minor": review["amount_minor"], "terms_digest": strings.Repeat("a", 64), "authorize": true}
	providerRoute(t, p, buyer, "POST", buyerPath, consent, 409)
	consent["terms_digest"] = review["terms_digest"]
	fundProviderCharge(t, p, buyer, buyerPath, consent)
	eventually(t, 90*time.Second, "accepted job receivable reconciled", func() bool {
		d := providerRoute(t, p, provider, "GET", owner+"/payment", nil, 200)
		return d["state"] == "FUNDED" && d["terms_digest"] == consent["terms_digest"]
	})
	for range 2 {
		if v := providerRoute(t, p, buyer, "POST", buyerPath+"/release", consent, 200); v["state"] != "RELEASED" {
			t.Fatal("earnings release", v)
		}
	}
	walletPath := platform.VendorArtisanAPIPrefix + "/finance/wallet-readback?workspace_id=" + workspace + "&authority_id=" + terms["payment_id"].(string)
	wallet := providerRoute(t, p, provider, "GET", walletPath, nil, 200)
	lines, ok := wallet["lines"].([]any)
	if wallet["role"] != "SERVICE_COMPANY" || !ok || len(lines) != 1 || lines[0].(map[string]any)["released_minor"] != 149940.0 {
		t.Fatal("wrong workspace or earnings after fee", wallet)
	}
	providerRoute(t, p, provider, "POST", owner+"/earnings", map[string]int{"version": 10}, 409)
	exerciseServiceInvoice(t, p, provider, unverifiedSession, workspace, booking, verificationRef, walletPath, wallet)
	t.Log("Direct repair payment released")
	exerciseServiceWarranty(t, p, provider, buyer, other, booking)
}
