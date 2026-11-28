// Package payment is verification-service's client for payment-service. It
// is the only caller payment-service accepts for financial identity
// verification and verified payout account references: verification-service
// attests what it has verified, payment-service stays the financial
// authority.
package payment

import (
	"context"
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Client calls payment-service internal APIs.
type Client struct{ c *httpx.Client }

// New builds a client authenticated with tokens.
func New(baseURL string, tokens httpx.TokenSource, timeout time.Duration) (*Client, error) {
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: baseURL, Audience: string(platform.PaymentService), Tokens: tokens, Timeout: timeout})
	if err != nil {
		return nil, err
	}
	return &Client{c: c}, nil
}

// RecordVerification records (or revokes/expires) the verification behind a
// financial identity.
func (c *Client) RecordVerification(ctx context.Context, identity ids.ID, ref, state string, expires time.Time) error {
	return c.c.Do(ctx, httpx.Request{Method: http.MethodPut, Path: "/internal/v1/financial-identities/" + identity.String() + "/verification",
		Body: map[string]any{"verification_ref": ref, "state": state, "expires_at": expires}, IdempotencyKey: "verification:" + identity.String() + ":" + ref + ":" + state}, nil)
}

// PayoutReference is payment-service's verified payout account reference.
type PayoutReference struct {
	ID       ids.ID `json:"payout_account_id"`
	Eligible bool   `json:"eligible"`
}

// RecordPayoutReference records a verified payout account reference for a wallet.
func (c *Client) RecordPayoutReference(ctx context.Context, wallet ids.ID, beneficiaryRef, verificationRef, jurisdiction string, expires time.Time) (PayoutReference, error) {
	var out struct {
		Data PayoutReference `json:"data"`
	}
	err := c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/payout-account-references",
		Body:           map[string]any{"wallet_id": wallet, "beneficiary_ref": beneficiaryRef, "verification_ref": verificationRef, "jurisdiction": jurisdiction, "expires_at": expires},
		IdempotencyKey: "payout-ref:" + wallet.String() + ":" + beneficiaryRef}, &out)
	return out.Data, err
}
