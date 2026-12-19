package customer

import (
	"context"
	"net/http"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) customerPreference(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.CustomerPreference
	var output struct {
		Data domainkit.CustomerPreferenceStatus
	}
	load := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.Quote == nil || input.Order.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Order preferences are unavailable.")
		}
		path := "/internal/v1/vendor-artisan/commerce/order-preferences/" + input.Order.String()
		buyer := domainkit.ActorID(ctx)
		if r.Method == http.MethodGet {
			query := url.Values{"checkout_ref": {id.String()}, "quote_id": {c.Quote.ID.String()}, "quote_digest": {c.Quote.Digest}}
			if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: path, Query: query}, &output); e != nil {
				return httpx.ToAppError(e)
			}
			if output.Data.Order != input.Order || !output.Data.Valid(s.rt.Now()) {
				return checkoutChanged()
			}
			return nil
		}
		if !input.Valid(s.rt.Now()) || input.Decision == "GRANT" && c.State != "PAID" {
			return checkoutChanged()
		}
		key := security.SHA256Hex([]byte("aftercare:" + buyer.String() + ":" + id.String() + ":" + r.Header.Get("Idempotency-Key")))
		body := domainkit.BuyerPreferenceCommand{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, CustomerPreference: input}
		if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: body, IdempotencyKey: key}, &output); e != nil {
			return httpx.ToAppError(e)
		}
		if !output.Data.Matches(input) {
			return checkoutChanged()
		}
		return nil
	}
	if r.Method == http.MethodGet {
		input.Order, _ = ids.ParseV7(r.URL.Query().Get("order_id"))
		if err = load(r.Context()); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, output.Data)
		return
	}
	s.rt.CommandWithPre(w, r, "commerce.preference", &input, load, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: output.Data, Audit: &audit.Event{Action: "commerce.preference", TargetType: "commerce_checkout", TargetID: id, Changes: map[string]any{"order_id": input.Order, "version": output.Data.Version}}}, nil
	})
}
