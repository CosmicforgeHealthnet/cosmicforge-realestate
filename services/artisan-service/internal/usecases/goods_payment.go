package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) paymentOrderState(ctx context.Context, tx pgx.Tx, checkout ids.ID, h domainkit.CommerceHold) error {
	_, err := tx.Exec(ctx, "UPDATE vendor_checkout_holds SET state=$2 WHERE id=$1", h.ID, h.State)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `UPDATE vendor_seller_orders SET state=$2,version=version+1 WHERE hold_id=$1 RETURNING id,version`, h.ID, h.State)
	if err != nil {
		return err
	}
	type change struct {
		ID      ids.ID
		Version int64
	}
	changed, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
	if err != nil {
		return err
	}
	for _, order := range changed {
		if err = s.orderEvent(ctx, tx, order.ID, checkout, h.State, order.Version); err != nil {
			return err
		}
	}
	return s.emitCommitment(ctx, tx, checkout, h)
}

func (s *svc) authorizeGoods(w http.ResponseWriter, r *http.Request) {
	var in domainkit.GoodsAuthorization
	var status domainkit.GoodsStatus
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, in.Buyer) {
			return commitmentMissing()
		}
		if s.payment == nil {
			return apperrors.Unavailable("Payment service unavailable.")
		}
		var q domainkit.CommerceQuote
		err := s.rt.Pool.QueryRow(ctx, "SELECT snapshot"+boundQuote, in.Quote, in.Buyer, in.Checkout, in.Digest).Scan(&q)
		if errors.Is(err, pgx.ErrNoRows) {
			return commitmentMissing()
		}
		if err != nil {
			return err
		}
		checks, err := s.verifySale(ctx, q)
		if err != nil {
			return err
		}
		h := domainkit.CommerceHold{Quote: q.ID, Expires: q.Expires}
		recipients := map[string]int64{}
		var expires time.Time
		var work *domainkit.MixedCharge
		// Commit the inventory change before allowing Payment to initialize.
		// An unknown outcome retains inventory until Payment can be read back.
		err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			e := tx.QueryRow(ctx, `SELECT id,state FROM vendor_checkout_holds WHERE quote_id=$1 FOR UPDATE`, q.ID).Scan(&h.ID, &h.State)
			if errors.Is(e, pgx.ErrNoRows) {
				return commitmentMissing()
			}
			if e != nil {
				return e
			}
			if h.State != "HELD" && h.State != "PAYMENT_PENDING" {
				return staleSale()
			}
			group, e := orderGroup(ctx, tx, h.ID)
			if e != nil {
				return e
			}
			if group.Acceptance != in.Acceptance || group.Terms != in.Terms || len(group.Orders) == 0 {
				return staleSale()
			}
			var total int64
			for _, o := range group.Orders {
				if !o.EarningsReady || (h.State == "HELD" && o.State != "AWAITING_PAYMENT") || (h.State == "PAYMENT_PENDING" && o.State != "PAYMENT_PENDING") {
					return staleSale()
				}
				expires = o.Expires
				for _, line := range o.Lines {
					recipients[o.ID.String()] += line.Product.Amount - line.Fee
					total += line.Product.Amount + line.Tax
				}
			}
			if q.Visit != nil {
				work = &domainkit.MixedCharge{Booking: q.Visit.Booking}
				if e = tx.QueryRow(ctx, `SELECT labour_minor,labour_tax_minor,labour_fee_minor FROM provider_mixed_checkouts
 WHERE hold_id=$1 AND booking_id=$2 AND wallet_ref IS NOT NULL FOR SHARE`, h.ID, work.Booking).Scan(&work.Amount, &work.Tax, &work.Fee); e != nil {
					return mixedError(e)
				}
				total += work.Amount + work.Tax
			}
			if total != in.Amount || total <= 0 {
				return staleSale()
			}
			// A concurrent lot operation may already be waiting for expiry.
			rows, e := tx.Query(ctx, `SELECT l.id FROM vendor_stock_lots l JOIN vendor_stock_reservations r ON r.lot_id=l.id
 WHERE r.commerce_hold=$1 ORDER BY l.id FOR UPDATE OF l`, h.ID)
			if e != nil {
				return e
			}
			if _, e = pgx.CollectRows(rows, pgx.RowTo[ids.ID]); e != nil {
				return e
			}
			if e = verifyHeldSale(ctx, tx, q, h.ID, checks, expires); e != nil {
				return e
			}
			if h.State == "PAYMENT_PENDING" {
				return nil
			}
			_, e = tx.Exec(ctx, `INSERT INTO vendor_payment_operations(hold_id,quote_ref,terms_digest,amount_minor,expires_at,payment_state) VALUES($1,$2,$3,$4,$5,'PENDING')`, h.ID, in.Acceptance, in.Terms, total, expires)
			if e != nil {
				return e
			}
			_, e = tx.Exec(ctx, `UPDATE vendor_stock_reservations SET expires_at='infinity' WHERE commerce_hold=$1 AND state='HELD'`, h.ID)
			if e != nil {
				return e
			}
			h.State = "PAYMENT_PENDING"
			return s.paymentOrderState(ctx, tx, q.Checkout, h)
		})
		if err != nil {
			return err
		}
		payload := map[string]any{
			"quote_id": in.Acceptance, "hold_ref": h.ID, "checkout_ref": q.Checkout, "terms_digest": in.Terms, "amount_minor": in.Amount, "net_goods_by_order": recipients,
		}
		if len(q.Categories) > 0 {
			payload["component_categories"] = q.Categories
		}
		if work != nil {
			payload["labour"] = work
			if q.Kind == "SUPPLY_AND_MAINTAIN" {
				payload["maintenance"] = true
			}
		} else if len(q.Lines) > 0 && q.Lines[0].Wholesale {
			payload["wholesale"] = true
		}
		status, err = postFinancial[domainkit.GoodsStatus](ctx, s.payment, "goods-commitments", "commit-"+in.Acceptance.String(), payload)
		if err != nil {
			return err
		}
		if status.Hold == nil || *status.Hold != h.ID || status.Quote != in.Acceptance || status.Business != "commerce:"+q.Checkout.String() || status.Digest != in.Terms || status.Amount != in.Amount || status.Currency != "NGN" || !status.Expires.Equal(expires) {
			return staleSale()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.authorize", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: status, Audit: &audit.Event{Action: "commerce.authorized", TargetType: "commerce_hold", TargetID: *status.Hold}}, nil
	})
}

func (s *svc) reconcileSales(ctx context.Context) error {
	if s.payment == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT hold_id FROM vendor_payment_operations WHERE reconcile_at<=now() ORDER BY reconcile_at LIMIT 30 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_payment_operations o SET reconcile_at=now()+interval '20 seconds' FROM due WHERE due.hold_id=o.hold_id RETURNING o.quote_ref`)
	if err != nil {
		return err
	}
	refs, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	var problems []error
	for _, id := range refs {
		var reply struct{ Data domainkit.GoodsStatus }
		if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/goods-commitments/" + id.String()}, &reply); e != nil {
			problems = append(problems, e)
			continue
		}
		data := reply.Data
		e := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var h domainkit.CommerceHold
			var checkout ids.ID
			var amount int64
			var digest string
			var expires time.Time
			err := tx.QueryRow(ctx, `SELECT h.id,h.state,h.quote_id,q.expires_at,q.checkout_ref,o.amount_minor,o.terms_digest,o.expires_at
 FROM vendor_payment_operations o JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE o.quote_ref=$1 FOR UPDATE OF h,o`, id).Scan(&h.ID, &h.State, &h.Quote, &h.Expires, &checkout, &amount, &digest, &expires)
			if err != nil {
				return err
			}
			if h.State != "PAYMENT_PENDING" {
				return nil
			}
			if data.Quote != id || data.Digest != digest || data.Amount != amount || data.Currency != "NGN" || data.Business != "commerce:"+checkout.String() || !data.Expires.Equal(expires) || (data.Hold != nil && *data.Hold != h.ID) {
				return staleSale()
			}
			switch {
			case data.State == "EXPIRED" && data.Intent == nil && !expires.After(s.rt.Now()):
				h.State = "EXPIRED"
			case (data.State == "CANCELLED" || data.State == "VERIFIED_FAILURE") && data.Intent != nil && data.Hold != nil:
				h.State = "CANCELLED"
			case data.State == "VERIFIED_SUCCESS" && data.Intent != nil && data.Allocation != nil && data.Hold != nil:
				h.State = "PAID"
			}
			_, err = tx.Exec(ctx, `UPDATE vendor_payment_operations SET payment_state=$2,intent_ref=$3,allocation_ref=$4,
 reconcile_at=CASE WHEN $5 THEN reconcile_at ELSE NULL END WHERE hold_id=$1`, h.ID, data.State, data.Intent, data.Allocation, h.State == "PAYMENT_PENDING")
			if err != nil || h.State == "PAYMENT_PENDING" {
				return err
			}
			if h.State != "PAID" {
				if err = closeCommitment(ctx, tx, h.ID, h.State); err != nil {
					return err
				}
			}
			return s.paymentOrderState(ctx, tx, checkout, h)
		})
		if e != nil {
			problems = append(problems, e)
		}
	}
	return errors.Join(problems...)
}
