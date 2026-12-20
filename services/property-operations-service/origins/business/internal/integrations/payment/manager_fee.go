package payment

import (
	"context"
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Manager fee collection (MANAGER_FEE family, payer BUSINESS). The
// organisation pays the agreed fee of the manager it appointed: Business
// resolves the Admin-authored policy, locks the quote for the organisation's
// wallet, collects, allocates the manager's share to an authority it issues
// for the canonical manager assignment and releases it on evidence.
// payment-service posts the policy-defined platform commission itself.

// FeePolicy is the effective MANAGER_FEE policy.
type FeePolicy struct {
	ID              ids.ID   `json:"policy_id"`
	Key             string   `json:"policy_key"`
	Version         string   `json:"version"`
	Jurisdiction    string   `json:"jurisdiction"`
	Currency        string   `json:"currency"`
	Schedules       []string `json:"schedules"`
	RequiresCustody bool     `json:"requires_custody"`
	CommissionBPS   int      `json:"owner_commission_bps"`
	Conditions      []string `json:"release_conditions"`
}

// FeeAuthority is the manager's beneficiary authority issued by Business.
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

// FeeLine is an allocation line input or result.
type FeeLine struct {
	ID           ids.ID `json:"line_id,omitempty"`
	AuthorityID  ids.ID `json:"authority_id"`
	ComponentRef string `json:"component_ref"`
	Kind         string `json:"kind"`
	AmountMinor  int64  `json:"amount_minor"`
	Currency     string `json:"currency"`
}

// FeeAllocation is the created allocation.
type FeeAllocation struct {
	ID    ids.ID    `json:"allocation_id"`
	Lines []FeeLine `json:"lines"`
}

// FeePayments is the payment-service subset of the fee flow.
type FeePayments interface {
	ResolveFeePolicy(ctx context.Context, jurisdiction, currency string, at time.Time) (FeePolicy, error)
	Lock(context.Context, Quote, string) (Quote, error)
	Collect(context.Context, IntentInput, string) (Intent, error)
	Intent(context.Context, ids.ID) (Intent, error)
	PutFeeAuthority(ctx context.Context, a FeeAuthority, key string) error
	AllocateFee(ctx context.Context, intent ids.ID, lines []FeeLine, key string) (FeeAllocation, error)
	SubmitFeeEvidence(ctx context.Context, line ids.ID, condition, ref, policyVersion string) (ids.ID, error)
	ReleaseFee(ctx context.Context, line ids.ID, amount int64, policyVersion string, evidence []ids.ID, key string) error
}

func (c *Client) ResolveFeePolicy(ctx context.Context, jurisdiction, currency string, at time.Time) (FeePolicy, error) {
	var out envelope[FeePolicy]
	e := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": "MANAGER_FEE", "jurisdiction": jurisdiction,
		"currency": currency, "contract_type": "MANAGEMENT_AGREEMENT", "product": "PROPERTY_MANAGEMENT", "effective_at": at}}, &out)
	return out.Data, e
}

func (c *Client) PutFeeAuthority(ctx context.Context, a FeeAuthority, key string) error {
	return c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/beneficiary-authorities", Body: a, IdempotencyKey: key}, nil)
}

func (c *Client) AllocateFee(ctx context.Context, intent ids.ID, lines []FeeLine, key string) (FeeAllocation, error) {
	var out envelope[FeeAllocation]
	// Inputs carry no line_id (payment-service assigns it and refuses
	// unknown fields).
	type lineInput struct {
		AuthorityID  ids.ID `json:"authority_id"`
		ComponentRef string `json:"component_ref"`
		Kind         string `json:"kind"`
		AmountMinor  int64  `json:"amount_minor"`
		Currency     string `json:"currency"`
	}
	in := make([]lineInput, len(lines))
	for i, l := range lines {
		in[i] = lineInput{l.AuthorityID, l.ComponentRef, l.Kind, l.AmountMinor, l.Currency}
	}
	e := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/allocations", IdempotencyKey: key, Body: map[string]any{"intent_id": intent, "version": 1, "lines": in}}, &out)
	return out.Data, e
}

func (c *Client) SubmitFeeEvidence(ctx context.Context, line ids.ID, condition, ref, policyVersion string) (ids.ID, error) {
	id := ids.New()
	e := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/release-evidence", Body: map[string]any{"evidence_id": id, "line_id": line, "condition": condition,
		"evidence_ref": ref, "evidence_version": "1", "policy_version": policyVersion, "expires_at": time.Now().UTC().AddDate(0, 0, 30)}}, nil)
	return id, e
}

func (c *Client) ReleaseFee(ctx context.Context, line ids.ID, amount int64, policyVersion string, evidence []ids.ID, key string) error {
	return c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/allocation-releases", IdempotencyKey: key,
		Body: map[string]any{"line_id": line, "amount_minor": amount, "policy_version": policyVersion, "evidence_ids": evidence}}, nil)
}

// OrganisationWallet is the organisation's wallet at payment-service with
// the canonical legal party a locked quote must name.
type OrganisationWallet struct {
	WalletID    ids.ID `json:"wallet_id"`
	IdentityID  ids.ID `json:"identity_id"`
	Currency    string `json:"currency"`
	LegalEntity string `json:"legal_entity"`
	State       string `json:"state"`
}

// EnsureOrganisationWallet registers (idempotently) the organisation as an
// ORGANIZATION party at payment-service and returns its wallet. The call
// carries no user actor: the wallet belongs to the organisation.
func (c *Client) EnsureOrganisationWallet(ctx context.Context, org ids.ID, currency, legalEntity string) (OrganisationWallet, error) {
	var out envelope[OrganisationWallet]
	e := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/wallets/ensure", IdempotencyKey: "business-organisation-wallet:" + org.String() + ":" + currency,
		Body: map[string]any{"domain": string(platform.DomainBusinessOperations), "account_id": org, "role": "CORPORATE_OWNER", "party_kind": "ORGANIZATION",
			"legal_entity": legalEntity, "currency": currency, "registration_ref": "business-organisation:" + org.String()}}, &out)
	return out.Data, e
}
