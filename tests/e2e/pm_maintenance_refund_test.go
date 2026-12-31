package e2e

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func originalInstrumentRefundConfig(provider *paystackDouble, config, approvalRef string) string {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.refunds == nil {
		provider.refunds = make(map[string]testOriginalRefund)
	}
	approved := fmt.Sprintf(`"mode":"test","refund_approved":true,"refund_approval_ref":%q`, approvalRef)
	return strings.Replace(config, `"mode":"test"`, approved, 1)
}

// The fixture signs the Verification attestation, issuer authority, source evidence
// and independent Admin decisions. Payment owns the protected allocation, case,
// original-charge refund and journals. The Artisan reads only its source receipt.
func exerciseMaintenanceRefund(t *testing.T, p *platformEnv, source platform.Service, payer serviceauth.Delegation, policy, artisan ids.ID, intent, business string, amount int64, ownerPath, ownerToken string, read func() map[string]any) func() {
	t.Helper()
	post := func(caller platform.Service, d serviceauth.Delegation, path string, body any) map[string]any {
		t.Helper()
		return p.checked(p.asServiceActor(caller, platform.PaymentService, d, "POST", "/internal/v1/"+path, body), 200)
	}
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	admin := func(path string, body any) map[string]any {
		t.Helper()
		return post(platform.AdminService, finance, path, body)
	}
	provider := serviceauth.Delegation{ActorDomain: platform.DomainArtisan, ActorID: artisan}
	party := "artisan:" + artisan.String()
	wallet := post(platform.ArtisanService, provider, "wallets/ensure", map[string]any{
		"domain": "artisan", "account_id": artisan, "role": "ARTISAN", "party_kind": "PERSON", "currency": "NGN", "legal_entity": "cosmicforge-ng", "registration_ref": party,
	})
	now := time.Now().UTC()
	evidence := "accepted-work:" + business
	p.checked(p.asServiceActor(platform.VerificationService, platform.PaymentService, serviceauth.Delegation{}, "PUT", "/internal/v1/financial-identities/"+wallet["identity_id"].(string)+"/verification", map[string]any{
		"verification_ref": ids.New().String(), "state": "VERIFIED", "expires_at": now.Add(2 * time.Hour),
	}), 200)
	aid := ids.New()
	post(platform.ArtisanService, provider, "beneficiary-authorities", map[string]any{
		"authority_id": aid, "wallet_id": wallet["wallet_id"], "domain": "artisan", "role": "ARTISAN", "business_ref": business, "legal_party_ref": party, "currency": "NGN", "legal_entity": "cosmicforge-ng", "components": []string{"LABOUR"}, "evidence_ref": evidence, "mandate_ref": business, "max_minor": amount, "expires_at": now.Add(time.Hour),
	})
	lines := []map[string]any{{"component_ref": "labour", "kind": "BENEFICIARY", "amount_minor": amount, "currency": "NGN", "authority_id": aid}}
	var allocation map[string]any
	if source == platform.IndividualOwnerService {
		allocation = dataMap(t, p.asUser(ownerToken, "POST", ownerPath+"/allocations", map[string]any{"business_type": "maintenance_job", "lines": lines}, ids.New().String()), 200)
	} else {
		allocation = post(source, payer, "allocations", map[string]any{"intent_id": intent, "version": 1, "lines": lines})
	}
	parts := allocation["lines"].([]any)
	if len(parts) != 1 || allocation["intent_id"] != intent {
		t.Fatal("maintenance payment allocation mismatch")
	}
	line := parts[0].(map[string]any)
	if line["component_ref"] != "labour" || line["amount_minor"] != float64(amount) {
		t.Fatal("unexpected labour allocation")
	}

	// Give the caller a chance to verify the funded allocation before any refund.
	return func() {
		admin("remedy-policies", map[string]any{"policy_id": policy, "approval_ref": "fixture-maintenance-review", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600, "escalation_seconds": 3600, "reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"ORIGINAL_INSTRUMENT"}, "evidence_services": []string{string(source)}})
		ev := ids.New()
		post(source, payer, "remedy-evidence", map[string]any{"evidence_id": ev, "business_ref": business, "reference": evidence, "version": "1", "actor_ref": "inspector", "hash_ref": fmt.Sprintf("%x", sha256.Sum256([]byte(business+":"+intent))), "observed_at": now.Add(-time.Minute), "expires_at": now.Add(time.Hour)})
		authority := "maintenance-refund:" + business
		share := amount / 2
		caseID := ids.New()
		if source == platform.IndividualOwnerService {
			c := dataMap(t, p.asUser(ownerToken, "POST", ownerPath+"/cases", map[string]any{"business_type": "maintenance_job", "case_id": caseID, "line_id": line["line_id"], "kind": "REFUND_REVIEW", "contested_minor": share, "reason_ref": "maintenance-remedy", "evidence_ids": []ids.ID{ev}}, ids.New().String()), 200)
			authority = business + ":owner-decision"
			if c["case_id"] != caseID.String() || c["intent_id"] != intent || c["authority_ref"] != authority || c["respondent_ref"] != party {
				t.Fatal("Owner refund review did not use the original accepted provider")
			}
		} else {
			admin("financial-cases", map[string]any{"case_id": caseID, "line_id": line["line_id"], "kind": "REFUND_REVIEW", "contested_minor": share, "claimant_ref": "payer", "respondent_ref": party, "authority_ref": authority, "reason_ref": "maintenance-remedy", "evidence_ids": []ids.ID{ev}})
		}
		admin("financial-case-facts", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{ev}})
		admin("financial-case-decisions", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer", "evidence_ids": []ids.ID{ev}, "outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
		request := map[string]any{"case_id": caseID, "line_id": line["line_id"], "amount_minor": share, "destination_strategy": "ORIGINAL_INSTRUMENT", "authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{ev}}
		mustStatus(t, p.asServiceActor(platform.PropertyManagerService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/refunds", request), 403)
		attempt := admin("refunds", request)
		path := "refunds/" + attempt["refund_id"].(string)
		assertReceipt := func(pending bool, confirmed int64) {
			t.Helper()
			view := read()
			at, ok := view["refund_observed_at"].(string)
			if !ok || at == "" || view["refund_pending"] != pending || view["confirmed_refund_minor"] != float64(confirmed) || view["settlement_state"] != "SETTLED" || view["funding_confirmed"] != true {
				t.Fatalf("incorrect refund projection pending=%v confirmed=%v", view["refund_pending"], view["confirmed_refund_minor"])
			}
			for _, field := range []string{"intent_id", "wallet_id", "payer_wallet_id", "beneficiary_id", "refund_id", "approvers", "case_id", "provider_reference"} {
				if _, exists := view[field]; exists {
					t.Fatal("sensitive Payment field", field)
				}
			}
		}
		assertReceipt(true, 0)
		admin(path+"/submit", nil)
		if result := admin(path+"/resolve", nil); result["state"] != "CONFIRMED_REFUNDED" {
			t.Fatal("maintenance refund not confirmed", result["state"])
		}
		assertReceipt(false, share)
		if source == platform.IndividualOwnerService {
			dataMap(t, p.asUser(ownerToken, "POST", ownerPath+"/resource-links", map[string]any{"business_type": "maintenance_job", "resource_type": "REFUND", "resource_id": attempt["refund_id"]}, ids.New().String()), 200)
		}
		assertReceipt(false, share)
		t.Log("J10 authorized maintenance refund confirmed once on original instrument, assigned provider readback redacted")
	}
}
