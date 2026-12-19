package domainkit

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ClaimAward is independently reconstructed by Provider from the approved
// insurance claim and by Payment from the direct settlement authority. Only
// its digest crosses the service boundary.
type ClaimAward struct {
	Claim          ids.ID `json:"claim_id"`
	Policy         ids.ID `json:"policy_id"`
	Verification   ids.ID `json:"verification_id"`
	Claimant       ids.ID `json:"claimant"`
	ClaimantRole   string `json:"claimant_role"`
	ReferralDigest string `json:"referral_digest"`
	DecisionRef    string `json:"decision_ref"`
	SettlementRef  string `json:"settlement_ref"`
	InsurerRef     string `json:"insurer_ref"`
	Provider       ids.ID `json:"provider_account_id"`
	Amount         int64  `json:"amount_minor"`
	Currency       string `json:"currency"`
}

func (a ClaimAward) Digest() string {
	if a.Claim.ValidateV7() != nil || a.Policy.ValidateV7() != nil || a.Verification.ValidateV7() != nil || a.Claimant.ValidateV7() != nil || a.Provider.ValidateV7() != nil ||
		(a.ClaimantRole != "BUYER" && a.ClaimantRole != "PROVIDER") || a.Amount <= 0 || len(a.Currency) != 3 || a.Currency != strings.ToUpper(a.Currency) || len(a.ReferralDigest) != 64 {
		return ""
	}
	for _, v := range []string{a.SettlementRef, a.InsurerRef, a.DecisionRef} {
		if len(v) < 3 || len(v) > 160 || strings.TrimSpace(v) != v {
			return ""
		}
	}
	raw, _ := json.Marshal(a)
	return security.SHA256Hex(raw)
}

type ClaimSettlementCheck struct {
	Provider ids.ID `json:"provider_account_id"`
	Digest   string `json:"award_digest"`
}

type ClaimSettlementReceipt struct {
	ID        ids.ID    `json:"receipt_id"`
	Claim     ids.ID    `json:"claim_id"`
	Provider  ids.ID    `json:"provider_account_id"`
	State     string    `json:"state"`
	Digest    string    `json:"award_digest"`
	Evidence  string    `json:"evidence_digest"`
	SettledAt time.Time `json:"settled_at"`
}
