package payment

import (
	"context"
	"fmt"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// What a customer owes an owner is collected by payment-service: the owner
// side resolves the policy, locks the quote for the customer's own wallet and
// names the owners as beneficiaries. It never sees a card or a balance.

// PolicyChoice selects one policy that finance staff approved.
type PolicyChoice struct {
	Key          string    `json:"policy_key"`
	Jurisdiction string    `json:"jurisdiction"`
	Currency     string    `json:"currency"`
	Contract     string    `json:"contract_type"`
	Product      string    `json:"product"`
	At           time.Time `json:"effective_at"`
}

// ResolvePolicy reads the policy in force for a choice.
func (p *WalletProvisioner) ResolvePolicy(ctx context.Context, account ids.ID, in PolicyChoice) (FeePolicy, error) {
	v, e := coreCall[FeePolicy](p, coreActor(ctx, account), "POST", "/financial-policies/resolve", "", in)
	if e == nil && (v.Key != in.Key || v.Currency != in.Currency) {
		e = fmt.Errorf("policy resolve context mismatch")
	}
	return v, e
}

// PutOwnerAuthority names an owner as beneficiary of one business.
func (p *WalletProvisioner) PutOwnerAuthority(ctx context.Context, account ids.ID, a CoreAuthority, key string) error {
	_, e := coreCall[map[string]any](p, coreActor(ctx, account), "POST", "/beneficiary-authorities", key, map[string]any{
		"authority_id": a.ID, "domain": a.Domain, "business_ref": a.BusinessRef, "wallet_id": a.WalletID, "legal_party_ref": a.LegalPartyRef,
		"role": a.Role, "currency": a.Currency, "legal_entity": a.LegalEntity, "components": a.Components, "evidence_ref": a.EvidenceRef,
		"ownership_bps": a.OwnershipBPS, "max_minor": a.MaxMinor, "expires_at": a.ExpiresAt,
	})
	return e
}
