package payment

import (
	"context"
	"fmt"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Manager fee collection (MANAGER_FEE policy family): the owner is the
// payer. The owner service resolves the Admin-authored policy, locks the
// quote for the owner's wallet, collects, allocates the manager's share to
// an authority it issues for the mandate, and releases on evidence.
// payment-service posts the policy-defined platform commission itself.

// ManagerFeeContractType and ManagerFeeProduct select the MANAGER_FEE
// policy authored in admin-service.
const (
	ManagerFeeContractType = "MANAGEMENT_AGREEMENT"
	ManagerFeeProduct      = "PROPERTY_MANAGEMENT"
)

// FeePolicy is the effective policy a fee is collected under.
type FeePolicy struct {
	ID               ids.ID   `json:"policy_id"`
	Key              string   `json:"policy_key"`
	Version          string   `json:"version"`
	Jurisdiction     string   `json:"jurisdiction"`
	Currency         string   `json:"currency"`
	Conditions       []string `json:"release_conditions"`
	EvidenceServices []string `json:"evidence_services"`
	Schedules        []string `json:"schedules"`
	HumanReview      bool     `json:"human_review"`
	RequiresCustody  bool     `json:"requires_custody"`
	CommissionBPS    int      `json:"owner_commission_bps"`
}

// FeeQuote is the locked quote request.
type FeeQuote struct {
	ID               ids.ID          `json:"quote_id"`
	Domain           string          `json:"domain"`
	BusinessRef      string          `json:"business_ref"`
	WalletID         ids.ID          `json:"payer_wallet_id"`
	PayerType        string          `json:"payer_type"`
	PayerConsentRef  string          `json:"payer_consent_ref"`
	LegalPartyRef    string          `json:"legal_party_ref"`
	QuoteVersion     string          `json:"quote_version"`
	AgreementRef     string          `json:"agreement_ref"`
	AgreementVersion string          `json:"agreement_version"`
	PolicyID         ids.ID          `json:"policy_id"`
	Currency         string          `json:"currency"`
	Jurisdiction     string          `json:"jurisdiction"`
	Schedule         string          `json:"schedule"`
	AmountMinor      int64           `json:"amount_minor"`
	Components       []CoreComponent `json:"components"`
}

// FeeAuthority is a beneficiary authority the owner issues for the manager.
type FeeAuthority struct {
	ID            ids.ID    `json:"authority_id"`
	Domain        string    `json:"domain"`
	BusinessRef   string    `json:"business_ref"`
	WalletID      *ids.ID   `json:"wallet_id,omitempty"`
	LegalPartyRef string    `json:"legal_party_ref"`
	Role          string    `json:"role"`
	Currency      string    `json:"currency"`
	LegalEntity   string    `json:"legal_entity"`
	Components    []string  `json:"components"`
	EvidenceRef   string    `json:"evidence_ref"`
	MandateRef    string    `json:"mandate_ref"`
	MaxMinor      int64     `json:"max_minor"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// ResolveFeePolicy reads the effective MANAGER_FEE policy.
func (p *WalletProvisioner) ResolveFeePolicy(ctx context.Context, account ids.ID, jurisdiction, currency string, at time.Time) (FeePolicy, error) {
	v, e := coreCall[FeePolicy](p, coreActor(ctx, account), "POST", "/financial-policies/resolve", "", map[string]any{"policy_key": "MANAGER_FEE", "jurisdiction": jurisdiction,
		"currency": currency, "contract_type": ManagerFeeContractType, "product": ManagerFeeProduct, "effective_at": at})
	if e == nil && (v.Key != "MANAGER_FEE" || v.Currency != currency) {
		e = fmt.Errorf("policy resolve context mismatch")
	}
	return v, e
}

// LockFeeQuote locks the payer's quote (idempotent by key).
func (p *WalletProvisioner) LockFeeQuote(ctx context.Context, account ids.ID, q FeeQuote, key string) (AcceptedQuote, error) {
	v, e := coreCall[AcceptedQuote](p, coreActor(ctx, account), "POST", "/locked-quotes", key, q)
	if e == nil && (v.ID != q.ID || v.AmountMinor != q.AmountMinor || v.BusinessRef != q.BusinessRef) {
		e = fmt.Errorf("locked quote context mismatch")
	}
	return v, e
}

// PutFeeAuthority issues the manager's beneficiary authority.
func (p *WalletProvisioner) PutFeeAuthority(ctx context.Context, account ids.ID, a FeeAuthority, key string) error {
	_, e := coreCall[map[string]any](p, coreActor(ctx, account), "POST", "/beneficiary-authorities", key, a)
	return e
}

// LegalEntityName is the configured payment legal entity.
func (p *WalletProvisioner) LegalEntityName() string { return p.LegalEntity }
