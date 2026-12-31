package verification

import (
	"context"
	"net/http"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Attest asks verification-service to tell payment-service that the company
// behind a financial identity is verified. It is refused unless the
// verification is current.
func (c *Client) Attest(ctx context.Context, verification, identity ids.ID, key string) error {
	return c.c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/financial-attestations", IdempotencyKey: key,
		Body: map[string]any{"verification_id": verification, "financial_identity_id": identity}}, nil)
}
