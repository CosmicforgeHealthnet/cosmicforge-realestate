package customer

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) requestLineCancellation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in domainkit.LineCancellationInput
	var out struct{ Data domainkit.LineCancellation }
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || c.Quote.Visit != nil || in.Version < 1 || in.Line.ValidateV7() != nil || in.Order.ValidateV7() != nil || in.Amount <= 0 {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Order review unavailable.")
		}
		buyer := domainkit.ActorID(ctx)
		key := security.SHA256Hex([]byte("line-cancellation:" + buyer.String() + ":" + id.String() + ":" + r.Header.Get("Idempotency-Key")))
		req := domainkit.BuyerLineCancellation{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, LineCancellationInput: in}
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/line-cancellations", Body: req, IdempotencyKey: key}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		d := out.Data
		if d.Order != in.Order || d.Line != in.Line || d.ID.ValidateV7() != nil || d.Reason != in.Reason || d.Amount != in.Amount || d.Version != 1 || d.State != "REQUESTED" || d.Refunded != 0 || d.Released != nil || d.Decision != "" {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.line_cancellation", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.line_cancellation", TargetType: "commerce_checkout", TargetID: id, Changes: map[string]any{"cancellation_id": out.Data.ID, "line_id": in.Line}}}, nil
	})
}
