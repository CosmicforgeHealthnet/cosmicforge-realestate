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
		rows, err := tx.Query(ctx, `SELECT product_id,product_version,variant_id,trim_scale(quantity)::text,unit FROM commerce_selections WHERE account_id=$1 AND kind='CART' AND id=ANY($2::uuid[]) ORDER BY id FOR SHARE`, actor, in.Items)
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

func (s *svc) buyerCheckout(ctx context.Context, id ids.ID) (commerceCheckout, error) {
	var c commerceCheckout
	err := s.rt.Pool.QueryRow(ctx, `SELECT id,state,version,lines,quote FROM commerce_checkouts WHERE id=$1 AND account_id=$2`, id, domainkit.ActorID(ctx)).Scan(&c.ID, &c.State, &c.Version, &c.Lines, &c.Quote)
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
			Version int64 `json:"version"`
		}
		var checkout commerceCheckout
		changed := apperrors.Conflict("CHECKOUT_CHANGED", "Reload the checkout before continuing.")
		pre := func(ctx context.Context) error {
			var err error
			checkout, err = s.buyerCheckout(ctx, id)
			if err != nil {
				return err
			}
			if checkout.Version != input.Version || checkout.State == "CANCELLED" {
				return changed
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
			body := domainkit.QuoteRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Lines: checkout.Lines, Currency: "NGN", Delivery: "UNSELECTED"}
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
			tag, err := tx.Exec(ctx, `UPDATE commerce_checkouts SET state=$3,version=version+1,quote=$4 WHERE id=$1 AND account_id=$2 AND version=$5`, id, domainkit.ActorID(ctx), checkout.State, checkout.Quote, input.Version)
			if err != nil {
				return domainkit.Change{}, err
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, changed
			}
			checkout.Version++
			return domainkit.Change{Body: checkout, Audit: &audit.Event{Action: "commerce." + action, TargetType: "commerce_checkout", TargetID: id}}, nil
		})
	}
}
