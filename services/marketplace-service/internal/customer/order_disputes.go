package customer

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
	"strings"
)

func (s *svc) orderDispute(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in domainkit.OrderDisputeInput
	var out struct{ Data domainkit.OrderDispute }
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || in.Version < 1 || in.Line.ValidateV7() != nil || in.Order.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Order review unavailable.")
		}
		if len(strings.TrimSpace(in.Detail)) < 10 || len(in.Detail) > 1500 || len(in.Evidence) > 8 || !slices.Contains([]string{"OPEN", "APPEAL", "ACKNOWLEDGE"}, in.Action) {
			return apperrors.InvalidRequest("Choose a dispute action and describe it in 10 to 1500 characters.")
		}
		buyer := domainkit.ActorID(ctx)
		for i, file := range in.Evidence {
			if file.ValidateV7() != nil || slices.Contains(in.Evidence[:i], file) {
				return apperrors.InvalidRequest("Choose distinct evidence files.")
			}
			if err := s.customerEvidence(ctx, file, "IMAGE", "DOCUMENT", "VIDEO"); err != nil {
				return err
			}
		}
		key := security.SHA256Hex([]byte("order-dispute:" + buyer.String() + ":" + id.String() + ":" + r.Header.Get("Idempotency-Key")))
		req := domainkit.BuyerOrderDispute{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, OrderDisputeInput: in}
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/order-disputes", Body: req, IdempotencyKey: key}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		d := out.Data
		target := map[string]string{"OPEN": "PENDING", "APPEAL": "APPEALED", "ACKNOWLEDGE": "RESOLVED"}[in.Action]
		if d.Order != in.Order || d.Line != in.Line || d.ID.ValidateV7() != nil || d.Version != in.CaseVersion+1 || d.State != target || d.Created.IsZero() ||
			in.Action == "OPEN" && (d.Reason != in.Reason || d.Decision != "" || d.AppealDecision != "" || in.Case != nil) ||
			in.Action != "OPEN" && (in.Case == nil || d.ID != *in.Case) ||
			in.Action == "APPEAL" && (d.Decision != "REJECTED" || d.Appealed == nil) ||
			(d.Resolved != nil) != (in.Action == "ACKNOWLEDGE") {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.order_dispute", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.order_dispute", TargetType: "commerce_checkout", TargetID: id, Changes: map[string]any{"dispute_id": out.Data.ID, "line_id": in.Line, "state": out.Data.State}}}, nil
	})
}
