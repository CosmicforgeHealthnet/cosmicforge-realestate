package fees

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Payment is payment-service as the manager's financial authority: the
// manager's (or firm's) earnings wallet, the beneficiary's view of an
// allocation, balances and payouts. Every call acts for the wallet's holder
// (actor domain property-manager, actor = account or firm). PM never starts
// a collection: the payer's source service does.
type Payment interface {
	EnsureWallet(ctx context.Context, h Holder, currency, registrationRef string) (Wallet, error)
	Allocation(ctx context.Context, h Holder, id ids.ID) (Allocation, error)
	Balances(ctx context.Context, h Holder, wallet ids.ID) (json.RawMessage, error)
	Withdraw(ctx context.Context, h Holder, in Withdrawal, key string) (Payout, error)
	Payout(ctx context.Context, h Holder, id ids.ID) (Payout, error)
}

// Verification is verification-service's financial attestation.
type Verification interface {
	Attest(ctx context.Context, verification, identity ids.ID, wallet *ids.ID, beneficiaryRef, jurisdiction *string) (Attestation, error)
}

// Holder is the wallet holder: a manager account or a firm.
type Holder struct {
	Type string // ACCOUNT or FIRM
	ID   ids.ID
}

// Role is the payment-service role of the holder.
func (h Holder) Role() string {
	if h.Type == "FIRM" {
		return "MANAGEMENT_COMPANY"
	}
	return "MANAGER"
}

func (h Holder) partyKind() string {
	if h.Type == "FIRM" {
		return "ORGANIZATION"
	}
	return "PERSON"
}

// Wallet is the holder's payment-service wallet.
type Wallet struct {
	WalletID   ids.ID `json:"wallet_id"`
	IdentityID ids.ID `json:"identity_id"`
	Role       string `json:"role"`
	Currency   string `json:"currency"`
	State      string `json:"state"`
}

// AllocationLine is a line of an allocation visible to the beneficiary.
type AllocationLine struct {
	ID            ids.ID  `json:"line_id"`
	ComponentRef  string  `json:"component_ref"`
	AuthorityID   ids.ID  `json:"authority_id"`
	Kind          string  `json:"kind"`
	AmountMinor   int64   `json:"amount_minor"`
	Currency      string  `json:"currency"`
	WalletID      *ids.ID `json:"wallet_id,omitempty"`
	State         string  `json:"state"`
	ReleasedMinor int64   `json:"released_minor"`
	ReservedMinor int64   `json:"reserved_minor"`
	PaidMinor     int64   `json:"paid_minor"`
	RefundedMinor int64   `json:"refunded_minor"`
}

// Allocation is payment-service's allocation, filtered to the holder's lines.
type Allocation struct {
	ID       ids.ID           `json:"allocation_id"`
	IntentID ids.ID           `json:"intent_id"`
	QuoteID  ids.ID           `json:"quote_id"`
	PolicyID ids.ID           `json:"policy_id"`
	Currency string           `json:"currency"`
	Lines    []AllocationLine `json:"lines"`
}

// Withdrawal requests a payout of a released line.
type Withdrawal struct {
	ApprovalID      ids.ID `json:"approval_id"`
	LineID          ids.ID `json:"line_id"`
	WalletID        ids.ID `json:"wallet_id"`
	PayoutAccountID ids.ID `json:"payout_account_id"`
	AmountMinor     int64  `json:"amount_minor"`
}

// Payout is payment-service's payout.
type Payout struct {
	PayoutAccountID ids.ID `json:"payout_account_id"`
	Currency        string `json:"currency"`
	ID              ids.ID `json:"payout_id"`
	LineID          ids.ID `json:"line_id"`
	WalletID        ids.ID `json:"wallet_id"`
	AmountMinor     int64  `json:"amount_minor"`
	State           string `json:"state"`
}

// Attestation is verification-service's financial attestation.
type Attestation struct {
	State           string  `json:"state"`
	PayoutAccountID *ids.ID `json:"payout_account_id"`
}

// HTTPPayment is the payment-service client.
type HTTPPayment struct {
	C           *httpx.Client
	LegalEntity string
}

// NewHTTPPayment builds the client (PAYMENT_SERVICE_URL, PAYMENT_LEGAL_ENTITY).
func NewHTTPPayment(base string, tokens httpx.TokenSource, legalEntity string) (*HTTPPayment, error) {
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: base, Audience: string(platform.PaymentService), Tokens: tokens, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 1 << 20})
	if err != nil {
		return nil, err
	}
	return &HTTPPayment{C: c, LegalEntity: legalEntity}, nil
}

func holderContext(ctx context.Context, h Holder) context.Context {
	return requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainPropertyManager), ID: h.ID})
}

// Doer is an authenticated internal HTTP client.
type Doer interface {
	Do(ctx context.Context, req httpx.Request, out any) error
}

func call[T any](c Doer, ctx context.Context, method, path, key string, body any) (T, error) {
	var env struct {
		Data T `json:"data"`
	}
	err := c.Do(ctx, httpx.Request{Method: method, Path: "/internal/v1" + path, IdempotencyKey: key, Body: body}, &env)
	return env.Data, err
}

// EnsureWallet registers (idempotently) the holder's earnings wallet.
func (p *HTTPPayment) EnsureWallet(ctx context.Context, h Holder, currency, ref string) (Wallet, error) {
	return call[Wallet](p.C, holderContext(ctx, h), http.MethodPost, "/wallets/ensure", ref, map[string]any{"domain": platform.DomainPropertyManager, "account_id": h.ID,
		"role": h.Role(), "party_kind": h.partyKind(), "legal_entity": p.LegalEntity, "currency": currency, "registration_ref": ref})
}

// Allocation reads an allocation as its beneficiary (only the holder's lines).
func (p *HTTPPayment) Allocation(ctx context.Context, h Holder, id ids.ID) (Allocation, error) {
	a, err := call[Allocation](p.C, holderContext(ctx, h), http.MethodGet, "/allocations/"+id.String(), "", nil)
	if err == nil && a.ID != id {
		err = errors.New("payment allocation readback context mismatch")
	}
	return a, err
}

// Balances reads the holder's wallet balances.
func (p *HTTPPayment) Balances(ctx context.Context, h Holder, wallet ids.ID) (json.RawMessage, error) {
	return call[json.RawMessage](p.C, holderContext(ctx, h), http.MethodGet, "/wallets/"+wallet.String()+"/balances", "", nil)
}

// Withdraw asks payment-service to pay out an approved, released line.
func (p *HTTPPayment) Withdraw(ctx context.Context, h Holder, in Withdrawal, key string) (Payout, error) {
	v, err := call[Payout](p.C, holderContext(ctx, h), http.MethodPost, "/withdrawals", key, in)
	if err == nil && (v.ID.IsZero() || v.LineID != in.LineID || v.WalletID != in.WalletID || v.PayoutAccountID != in.PayoutAccountID || v.AmountMinor != in.AmountMinor) {
		err = errors.New("payment payout context mismatch")
	}
	return v, err
}

// Payout reads a payout back.
func (p *HTTPPayment) Payout(ctx context.Context, h Holder, id ids.ID) (Payout, error) {
	v, err := call[Payout](p.C, holderContext(ctx, h), http.MethodGet, "/withdrawals/"+id.String(), "", nil)
	if err == nil && v.ID != id {
		err = errors.New("payment payout readback context mismatch")
	}
	return v, err
}

// HTTPVerification is the verification-service attestation client.
type HTTPVerification struct{ C Doer }

// Attest asks verification-service to attest the holder's financial identity.
func (v HTTPVerification) Attest(ctx context.Context, verification, identity ids.ID, wallet *ids.ID, beneficiaryRef, jurisdiction *string) (Attestation, error) {
	body := map[string]any{"verification_id": verification, "financial_identity_id": identity}
	if wallet != nil {
		body["wallet_id"] = wallet
	}
	if beneficiaryRef != nil {
		body["beneficiary_ref"], body["jurisdiction"] = beneficiaryRef, jurisdiction
	}
	return call[Attestation](v.C, ctx, http.MethodPost, "/financial-attestations", "", body)
}
