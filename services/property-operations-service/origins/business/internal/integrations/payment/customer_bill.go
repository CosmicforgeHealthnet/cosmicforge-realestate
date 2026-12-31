package payment

import (
	"context"
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// What a customer owes a company is collected by payment-service. The company
// side resolves the policy, locks the quote for the customer's own wallet and
// names the company as beneficiary. It never sees a card or a balance.

// PolicyChoice selects one policy that finance staff approved.
type PolicyChoice struct {
	Key          string    `json:"policy_key"`
	Jurisdiction string    `json:"jurisdiction"`
	Currency     string    `json:"currency"`
	Contract     string    `json:"contract_type"`
	Product      string    `json:"product"`
	At           time.Time `json:"effective_at"`
}

// CompanyAuthority names the company as beneficiary of one bill.
type CompanyAuthority struct {
	ID            ids.ID    `json:"authority_id"`
	Domain        string    `json:"domain"`
	BusinessRef   string    `json:"business_ref"`
	WalletID      ids.ID    `json:"wallet_id"`
	LegalPartyRef string    `json:"legal_party_ref"`
	Role          string    `json:"role"`
	Currency      string    `json:"currency"`
	LegalEntity   string    `json:"legal_entity"`
	Components    []string  `json:"components"`
	EvidenceRef   string    `json:"evidence_ref"`
	OwnershipBPS  int       `json:"ownership_bps"`
	MaxMinor      int64     `json:"max_minor"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// CustomerBills is the payment-service subset of the flow.
type CustomerBills interface {
	API
	BeneficiaryReader
	ResolvePolicy(ctx context.Context, in PolicyChoice) (Policy, error)
	CompanyWallet(ctx context.Context, org ids.ID, role, currency, legalEntity string) (OrganisationWallet, error)
	PutCompanyAuthority(ctx context.Context, a CompanyAuthority, key string) error
	AllocateFee(ctx context.Context, intent ids.ID, lines []FeeLine, key string) (FeeAllocation, error)
}

// ResolvePolicy reads the policy in force for a choice.
func (c *Client) ResolvePolicy(ctx context.Context, in PolicyChoice) (Policy, error) {
	var out envelope[Policy]
	e := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-policies/resolve", Body: in}, &out)
	return out.Data, e
}

// CompanyWallet finds or registers the wallet that receives a company's
// money in one role. The wallet is the organisation's, so no person is named.
func (c *Client) CompanyWallet(ctx context.Context, org ids.ID, role, currency, legalEntity string) (OrganisationWallet, error) {
	var out envelope[OrganisationWallet]
	e := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/wallets/ensure", IdempotencyKey: "business-company-wallet:" + org.String() + ":" + role + ":" + currency,
		Body: map[string]any{"domain": string(platform.DomainBusinessOperations), "account_id": org, "role": role, "party_kind": "ORGANIZATION",
			"legal_entity": legalEntity, "currency": currency, "registration_ref": "business-organisation:" + org.String()}}, &out)
	return out.Data, e
}

// PutCompanyAuthority names the company as beneficiary.
func (c *Client) PutCompanyAuthority(ctx context.Context, a CompanyAuthority, key string) error {
	return c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/beneficiary-authorities", Body: a, IdempotencyKey: key}, nil)
}
