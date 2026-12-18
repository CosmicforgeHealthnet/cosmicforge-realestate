package customer

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type commerceCheckout struct {
	Hold    *ids.ID                  `json:"hold_ref,omitempty"`
	Pending string                   `json:"pending_action,omitempty"`
	ID      ids.ID                   `json:"id"`
	State   string                   `json:"state"`
	Version int64                    `json:"version"`
	Lines   []domainkit.CommerceLine `json:"lines"`
	Quote   *domainkit.CommerceQuote `json:"quote,omitempty"`
}

func (s *svc) startCommerce(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []ids.ID `json:"cart_line_ids"`
	}
	s.rt.Command(w, r, "commerce.start", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(in.Items) == 0 || len(in.Items) > 50 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose between 1 and 50 cart items.")
		}
		actor := domainkit.ActorID(ctx)
		rows, err := tx.Query(ctx, `SELECT product_id,product_version,variant_id,trim_scale(quantity)::text,unit,requested_unit,requested_quantity FROM commerce_selections WHERE account_id=$1 AND kind='CART' AND id=ANY($2::uuid[]) ORDER BY id FOR SHARE`, actor, in.Items)
		if err != nil {
			return domainkit.Change{}, err
		}
		lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.CommerceLine])
		if err != nil {
			return domainkit.Change{}, err
		}
		if len(lines) != len(in.Items) {
			return domainkit.Change{}, apperrors.Conflict("CART_CHANGED", "Check the selected cart items.")
		}
		result := commerceCheckout{ID: ids.New(), State: "DRAFT", Version: 1, Lines: lines}
		_, err = tx.Exec(ctx, `INSERT INTO commerce_checkouts(id,account_id,lines,state) VALUES($1,$2,$3,'DRAFT')`, result.ID, actor, lines)
		return domainkit.Change{Status: 201, Body: result, Audit: &audit.Event{Action: "commerce.started", TargetType: "commerce_checkout", TargetID: result.ID}}, err
	})
}

// Only open quotes and holds are resumable. An edited cart is independent
// of the immutable selections in each checkout.
func (s *svc) listCommerce(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,state,version,lines,quote,hold_ref,coalesce(pending_action,'')
 FROM commerce_checkouts WHERE account_id=$1 AND ((state IN ('QUOTED','HELD') AND (quote->>'expires_at')::timestamptz>now()) OR state IN ('PAYMENT_PENDING','PAID','PAYMENT_FAILED'))
 ORDER BY (state='HELD' OR pending_action IS NOT NULL) DESC,id DESC LIMIT 50`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (commerceCheckout, error) {
		var c commerceCheckout
		err := row.Scan(&c.ID, &c.State, &c.Version, &c.Lines, &c.Quote, &c.Hold, &c.Pending)
		return c, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}

func (s *svc) buyerCheckout(ctx context.Context, id ids.ID) (commerceCheckout, error) {
	var c commerceCheckout
	err := s.rt.Pool.QueryRow(ctx, `SELECT id,state,version,lines,quote,hold_ref,coalesce(pending_action,'') FROM commerce_checkouts WHERE id=$1 AND account_id=$2`, id, domainkit.ActorID(ctx)).Scan(&c.ID, &c.State, &c.Version, &c.Lines, &c.Quote, &c.Hold, &c.Pending)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("CHECKOUT_NOT_FOUND", "Checkout not found.")
	}
	return c, err
}

func (s *svc) readCommerce(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	c, err := s.buyerCheckout(r.Context(), id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if c.Pending != "" || c.State == "HELD" || c.State == "QUOTED" && (c.Quote == nil || !c.Quote.Expires.After(s.rt.Now())) {
		if err = s.recoverCommerce(r.Context(), c, false); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		c, err = s.buyerCheckout(r.Context(), id)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	domainkit.Data(w, http.StatusOK, c)
}

func (s *svc) changeCommerce(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64             `json:"version"`
			Digest  string            `json:"quote_digest,omitempty"`
			Coupons map[string]string `json:"coupons,omitempty"`
		}
		var checkout commerceCheckout
		changed := checkoutChanged()
		pre := func(ctx context.Context) error {
			var err error
			if len(input.Coupons) > 50 || action != "quote" && len(input.Coupons) > 0 {
				return apperrors.InvalidRequest("Only include discount codes when requesting a quote.")
			}
			checkout, err = s.buyerCheckout(ctx, id)
			if err != nil {
				return err
			}
			if checkout.Version != input.Version || (checkout.State != "DRAFT" && checkout.State != "QUOTED" && checkout.State != "HELD") {
				return changed
			}
			if action == "hold" || action == "cancel" && checkout.State != "DRAFT" {
				if checkout.Quote == nil || action == "hold" && (checkout.State != "QUOTED" || input.Digest != checkout.Quote.Digest || checkout.Pending == "cancel") {
					return changed
				}
				if action == "hold" && !checkout.Quote.Expires.After(s.rt.Now()) {
					return apperrors.Conflict("QUOTE_EXPIRED", "Request a new subtotal.")
				}
				return s.beginCommitment(ctx, &checkout, action)
			}
			if action == "cancel" {
				checkout.State = "CANCELLED"
				return nil
			}
			if checkout.State != "DRAFT" {
				return changed
			}
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Vendor service unavailable.")
			}
			var response struct{ Data domainkit.CommerceQuote }
			body := domainkit.QuoteRequest{Coupons: input.Coupons, Buyer: domainkit.ActorID(ctx), Checkout: id, Lines: checkout.Lines, Currency: "NGN", Delivery: "UNSELECTED"}
			err = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/quotes", IdempotencyKey: "commerce-quote:" + id.String(), Body: body}, &response)
			if err != nil {
				return httpx.ToAppError(err)
			}
			q := response.Data
			mismatch := apperrors.Conflict("INVALID_QUOTE", "Vendor could not confirm the requested lines. Start a new checkout.")
			if q.ID.ValidateV7() != nil || q.Checkout != id || q.Currency != body.Currency || q.Kind != "PRODUCT_SUBTOTAL" || len(q.Lines) != len(body.Lines) || !q.Expires.After(s.rt.Now()) {
				return mismatch
			}
			var total int64
			for i, item := range q.Lines {
				_, requested := input.Coupons[item.Variant.String()]
				if requested != (item.Promotion != nil) || requested != (item.Discount > 0) || item.Discount < 0 {
					return mismatch
				}
				if item.CommerceLine != body.Lines[i] || item.Amount <= 0 || item.Amount > math.MaxInt64-total {
					return mismatch
				}
				total += item.Amount
			}
			q.Digest = ""
			raw, err := json.Marshal(q)
			if err != nil || total != q.Amount || security.SHA256Hex(raw) != response.Data.Digest {
				return mismatch
			}
			checkout.Quote = &response.Data
			checkout.State = "QUOTED"
			return nil
		}
		s.rt.CommandWithPre(w, r, "commerce."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return saveCommerce(ctx, tx, checkout, action)
		})
	}
}
