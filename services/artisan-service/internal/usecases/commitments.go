package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func signedBuyer(ctx context.Context, id ids.ID) bool {
	actor := requestcontext.From(ctx).Actor
	return actor.Domain == string(platform.DomainMarketplace) && actor.ID == id && id.ValidateV7() == nil
}

func commitmentMissing() error {
	return apperrors.NotFound("COMMITMENT_NOT_FOUND", "No matching checkout commitment.")
}
func quoteExpired() error {
	return apperrors.Conflict("QUOTE_EXPIRED", "The quote expired. Request a new subtotal.")
}

func (s *svc) readCommitment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	query := r.URL.Query()
	buyer, bErr := ids.ParseV7(query.Get("buyer_ref"))
	checkout, cErr := ids.ParseV7(query.Get("checkout_ref"))
	if err != nil || bErr != nil || cErr != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a quote, checkout and buyer."))
		return
	}
	if !signedBuyer(r.Context(), buyer) {
		domainkit.Fail(w, r, commitmentMissing())
		return
	}
	var h domainkit.CommerceHold
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT h.id,h.quote_id,
 CASE WHEN h.state='HELD' AND q.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE h.state END,q.expires_at
 FROM vendor_checkout_holds h JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE q.id=$1 AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.digest=$4`, id, buyer, checkout, query.Get("quote_digest")).Scan(&h.ID, &h.Quote, &h.State, &h.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		err = commitmentMissing()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, h)
}

const boundQuote = ` FROM vendor_commerce_quotes q WHERE q.id=$1 AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.digest=$4`

func (s *svc) changeCommitment(cancel bool) http.HandlerFunc {
	action := "hold"
	if cancel {
		action = "cancel"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.CommerceHoldRequest
		var quote domainkit.CommerceQuote
		var checks saleChecks
		pre := func(ctx context.Context) error {
			if !signedBuyer(ctx, in.Buyer) {
				return commitmentMissing()
			}
			if in.Checkout.ValidateV7() != nil || in.Quote.ValidateV7() != nil || len(in.Digest) != 64 {
				return apperrors.InvalidRequest("Supply the buyer, checkout, quote and digest.")
			}
			if cancel {
				return nil
			}
			var exists, expired bool
			err := s.rt.Pool.QueryRow(ctx, `SELECT snapshot,expires_at<=clock_timestamp(),EXISTS(SELECT FROM vendor_checkout_holds WHERE quote_id=q.id)`+boundQuote, in.Quote, in.Buyer, in.Checkout, in.Digest).Scan(&quote, &expired, &exists)
			if errors.Is(err, pgx.ErrNoRows) {
				return commitmentMissing()
			}
			if err != nil || exists {
				return err
			}
			if expired {
				return quoteExpired()
			}
			quote.Digest = ""
			raw, err := json.Marshal(quote)
			if err != nil || security.SHA256Hex(raw) != in.Digest || quote.ID != in.Quote || quote.Checkout != in.Checkout {
				return staleSale()
			}
			checks, err = s.verifySale(ctx, quote)
			return err
		}
		s.rt.CommandWithPre(w, r, "vendor.commitment."+action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			// Serialise by quote even when no hold exists. A cancellation arriving
			// before the hold leaves a terminal row that fences out delayed requests.
			h := domainkit.CommerceHold{Quote: in.Quote}
			var expired bool
			err := tx.QueryRow(ctx, "SELECT expires_at,expires_at<=clock_timestamp()"+boundQuote+" FOR UPDATE", in.Quote, in.Buyer, in.Checkout, in.Digest).Scan(&h.Expires, &expired)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, commitmentMissing()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			err = tx.QueryRow(ctx, "SELECT id,state FROM vendor_checkout_holds WHERE quote_id=$1 FOR UPDATE", in.Quote).Scan(&h.ID, &h.State)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				h.ID, h.State = ids.New(), "HELD"
				if cancel {
					h.State = "CANCELLED"
				} else if expired {
					return domainkit.Change{}, quoteExpired()
				}
				if _, err = tx.Exec(ctx, "INSERT INTO vendor_checkout_holds(quote_id,id,state) VALUES($1,$2,$3)", in.Quote, h.ID, h.State); err != nil {
					return domainkit.Change{}, err
				}
				if _, err = tx.Exec(ctx, "UPDATE vendor_commerce_quotes SET awaiting_hold=false WHERE id=$1", in.Quote); err != nil {
					return domainkit.Change{}, err
				}
				if !cancel {
					if !quote.Expires.Truncate(time.Microsecond).Equal(h.Expires) {
						return domainkit.Change{}, staleSale()
					}
					err = allocateCheckout(ctx, tx, h, quote, checks)
					if err == nil && quote.Visit != nil {
						err = s.holdInstallation(ctx, tx, quote, h, in.Buyer)
					}
				}
			case err != nil:
				return domainkit.Change{}, err
			case h.State == "PAYMENT_PENDING" || h.State == "PAID":
				return domainkit.Change{}, apperrors.Conflict("PAYMENT_IN_PROGRESS", "Check payment status before requesting a cancellation.")
			case cancel && h.State == "HELD":
				h.State = "CANCELLED"
				if expired {
					h.State = "EXPIRED"
				}
				err = closeCommitment(ctx, tx, h.ID, h.State)
			default:
				if !cancel && (expired || h.State != "HELD") {
					return domainkit.Change{}, apperrors.Conflict("COMMITMENT_CLOSED", "This checkout is closed.")
				}
				return domainkit.Change{Body: h}, nil
			}
			if err == nil {
				err = s.emitCommitment(ctx, tx, in.Checkout, h)
			}
			return domainkit.Change{Body: h, Audit: &audit.Event{Action: "vendor.commitment." + action, TargetType: "commerce_hold", TargetID: h.ID}}, err
		})
	}
}

func allocateCheckout(ctx context.Context, tx pgx.Tx, h domainkit.CommerceHold, q domainkit.CommerceQuote, checks saleChecks) error {
	if err := checks.lockNewSale(ctx, tx, q); err != nil {
		return err
	}
	var skus []ids.ID
	for _, line := range q.Lines {
		skus = append(skus, line.Variant)
	}
	// Acquire every candidate lot in a common order. Only consume those IDs
	// in the subsequent READ COMMITTED snapshot, excluding new receipts.
	rows, err := tx.Query(ctx, `SELECT id FROM vendor_stock_lots WHERE sku_id=ANY($1::uuid[]) AND owner_ref='VENDOR'
 AND (expires_at IS NULL OR expires_at>=$2) ORDER BY id FOR UPDATE`, skus, h.Expires)
	if err != nil {
		return err
	}
	lots, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, line := range q.Lines {
		pricing := pricingContext{Through: q.Expires, Checkout: &q.Checkout}
		if q.Visit == nil {
			buyer := domainkit.ActorID(ctx)
			pricing.Buyer = &buyer
		}
		current, err := priceProduct(ctx, tx, line.CommerceLine, nil, pricing)
		if err != nil {
			return err
		}
		if line.Promotion != nil {
			if err = discountLine(ctx, tx, &current, domainkit.ActorID(ctx), "", line.Promotion, q.Expires, &h.ID, q.ID); err != nil {
				return err
			}
		}
		if !reflect.DeepEqual(current, line) {
			return staleSale()
		}
		if err = allocateLine(ctx, tx, h, line, lots); err != nil {
			return err
		}
	}
	var valid bool
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()<$1", checks.validUntil).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return quoteExpired()
	}
	// A scheduled policy or proof can expire while we wait for a lot.
	return checks.lock(ctx, tx, q)
}

func allocateLine(ctx context.Context, tx pgx.Tx, h domainkit.CommerceHold, line domainkit.QuotedLine, lots []ids.ID) error {
	rows, err := tx.Query(ctx, `SELECT l.id,(l.on_hand-coalesce((SELECT sum(qty) FROM vendor_stock_reservations
 WHERE lot_id=l.id AND state='HELD' AND expires_at>statement_timestamp()),0))::text
 FROM vendor_stock_lots l JOIN vendor_product_skus k ON k.variant_id=l.sku_id AND k.workspace_id=l.workspace_id
 WHERE l.id=ANY($1::uuid[]) AND l.sku_id=$2 AND l.unit=$3 AND k.product_id=$4
 ORDER BY l.expires_at NULLS LAST,l.id`, lots, line.Variant, line.Unit, line.Product)
	if err != nil {
		return err
	}
	type lot struct {
		ID  ids.ID
		Qty string
	}
	stock, err := pgx.CollectRows(rows, pgx.RowToStructByPos[lot])
	if err != nil {
		return err
	}
	remaining, ok := new(big.Rat).SetString(line.Quantity)
	if !ok {
		return staleSale()
	}
	for _, l := range stock {
		qty, ok := new(big.Rat).SetString(l.Qty)
		if !ok || qty.Sign() <= 0 {
			continue
		}
		if qty.Cmp(remaining) > 0 {
			qty.Set(remaining)
		}
		_, err = tx.Exec(ctx, `WITH held AS (INSERT INTO vendor_stock_reservations(id,lot_id,qty,expires_at,state,commerce_hold)
 VALUES($1,$2,$3::text::numeric,$4,'HELD',$5) RETURNING *)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,commerce_hold)
 SELECT $6,lot_id,id,'HOLD',qty,commerce_hold FROM held`, ids.New(), l.ID, qty.FloatString(6), h.Expires, h.ID, ids.New())
		if err != nil {
			return err
		}
		if remaining.Sub(remaining, qty).Sign() == 0 {
			return nil
		}
	}
	return apperrors.Conflict("INSUFFICIENT_STOCK", "Stock is unavailable for the full hold period.")
}

// Caller holds the parent row lock. Every allocation closes in this transaction.
func closeCommitment(ctx context.Context, tx pgx.Tx, id ids.ID, state string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM vendor_stock_reservations WHERE commerce_hold=$1 AND state='HELD' ORDER BY id FOR UPDATE`, id)
	if err != nil {
		return err
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, reservation := range held {
		_, err = tx.Exec(ctx, `WITH closed AS (UPDATE vendor_stock_reservations SET state=CASE WHEN $1::text='EXPIRED' THEN 'EXPIRED' ELSE 'RELEASED' END
 WHERE id=$2 RETURNING *) INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,commerce_hold)
 SELECT $3,lot_id,id,CASE WHEN state='EXPIRED' THEN 'EXPIRE' ELSE 'RELEASE' END,qty,commerce_hold FROM closed`, state, reservation, ids.New())
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE vendor_checkout_holds SET state=$2 WHERE id=$1", id, state)
	return err
}

func (s *svc) emitCommitment(ctx context.Context, tx pgx.Tx, checkout ids.ID, h domainkit.CommerceHold) error {
	if err := s.installationState(ctx, tx, checkout, h); err != nil {
		return err
	}
	if h.State == "CANCELLED" || h.State == "EXPIRED" {
		if err := s.closeSellerOrders(ctx, tx, h.ID, h.State); err != nil {
			return err
		}
	}
	if h.State == "HELD" || h.State == "EXPIRED" {
		state := "LOCKED"
		if h.State == "EXPIRED" {
			state = "EXPIRED"
		}
		if err := s.quoteState(ctx, tx, h.Quote, checkout, h.Expires, state); err != nil {
			return err
		}
	}
	return s.emit(ctx, tx, "artisan.commerce_hold.updated.v1", "commerce_hold", h.ID, map[string]any{
		"checkout_ref": checkout, "quote_id": h.Quote, "state": h.State, "expires_at": h.Expires.UTC(),
	})
}

func (s *svc) expireCommitments(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT h.id,q.id,q.checkout_ref,q.expires_at FROM vendor_checkout_holds h JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE h.state='HELD' AND q.expires_at<=now() ORDER BY q.expires_at,h.id LIMIT 50 FOR UPDATE OF h SKIP LOCKED`)
		if err != nil {
			return err
		}
		type expiry struct {
			Hold, Quote, Checkout ids.ID
			Expires               time.Time
		}
		due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[expiry])
		if err != nil {
			return err
		}
		for _, d := range due {
			if err = closeCommitment(ctx, tx, d.Hold, "EXPIRED"); err != nil {
				return err
			}
			if err = s.emitCommitment(ctx, tx, d.Checkout, domainkit.CommerceHold{ID: d.Hold, Quote: d.Quote, Expires: d.Expires, State: "EXPIRED"}); err != nil {
				return err
			}
		}
		return nil
	})
}
