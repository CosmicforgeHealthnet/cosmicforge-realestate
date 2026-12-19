package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type factoryEarnings struct {
	Version int64 `json:"version"`
	payment ids.ID
	phase   string
	expires time.Time
	digest  string
	amount  int64
	wallet  earningWallet
	proof   financialAttestation
}

func (s *svc) authorizeFactory(ctx context.Context, o factoryOrder, checks saleChecks, in *factoryEarnings) error {
	if o.State != "AWAITING_DEPOSIT" && (o.State != "FINISHED" || !o.Custom) {
		return factoryConflict()
	}
	if s.payment == nil || s.verify == nil {
		return apperrors.Unavailable("Payment or verification is unavailable.")
	}
	var total int64
	var balance ids.ID
	e := s.rt.Pool.QueryRow(ctx, `SELECT h.digest,(h.snapshot->>'deposit_minor')::bigint,o.quote_until,(h.snapshot->>'total_minor')::bigint,o.balance_id
 FROM vendor_custom_orders o JOIN vendor_manufacturing_history h ON h.order_id=o.id AND h.version=o.quote_version
 WHERE o.id=$1 AND o.version=$2 AND (o.state='FINISHED' OR o.quote_until>clock_timestamp())`, o.ID, o.Version).Scan(&in.digest, &in.amount, &in.expires, &total, &balance)
	in.payment, in.phase = o.ID, "DEPOSIT"
	if o.State == "FINISHED" {
		in.payment, in.phase = balance, "BALANCE"
		in.amount = total - in.amount
		in.expires = checks.validUntil.UTC().Truncate(time.Microsecond)
	}
	if errors.Is(e, pgx.ErrNoRows) || e == nil && in.amount <= 0 {
		return factoryConflict()
	}
	if e != nil {
		return e
	}
	return s.registerVendorEarnings(ctx, checks.scopes[0], o.Workspace, in.payment, in.expires, in.amount, "manufacturing:"+o.ID.String(), "MANUFACTURING", in.digest, &in.wallet, &in.proof)
}

func factoryCancelled(ctx context.Context, tx pgx.Tx, id ids.ID, otherwise string) (string, error) {
	tag, e := tx.Exec(ctx, "UPDATE vendor_factory_advances SET next_check=now(),attempts=0 WHERE order_id=$1 AND allocation_ref IS NOT NULL", id)
	if e != nil {
		return "", e
	}
	if tag.RowsAffected() == 1 {
		return "REFUND_PENDING", nil
	}
	return otherwise, nil
}

type factoryAdvance struct {
	Order, Buyer, Payment             ids.ID
	State, Agreement, Terms           string
	Version, Amount, Deposit, Attempt int64
	Intent, Allocation, RefundCase    *ids.ID
	ReturnDigest                      string
}

const advanceFields = `SELECT o.id,o.buyer_ref,a.payment_id,o.state,a.quote_digest,a.terms_digest,o.version,a.amount_minor,a.deposit_minor,a.attempts,a.intent_ref,a.allocation_ref,a.refund_case,
 coalesce((SELECT h.digest FROM vendor_factory_returns r JOIN vendor_manufacturing_history h
 ON h.order_id=r.order_id AND h.version=r.pending_version WHERE r.order_id=o.id),'') `
const advanceJoin = ` a JOIN vendor_custom_orders o ON o.id=a.order_id `
const advanceSelect = advanceFields + " FROM vendor_factory_advances" + advanceJoin

func (s *svc) readAdvance(ctx context.Context, a factoryAdvance) (domainkit.ManufacturingBacking, error) {
	var response struct {
		Data domainkit.ManufacturingBacking
	}
	if s.payment == nil {
		return response.Data, apperrors.Unavailable("Payment confirmation is unavailable.")
	}
	e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/manufacturing-backing/" + a.Payment.String()}, &response)
	if e != nil {
		return response.Data, httpx.ToAppError(e)
	}
	d := response.Data
	if d.Order != a.Order || d.Quote != a.Payment || d.Buyer != a.Buyer || d.Agreement != a.Agreement || d.Terms != a.Terms || d.Amount != a.Amount || d.Deposit != a.Deposit || d.Currency != "NGN" ||
		d.Refunded < 0 || d.Refunded > a.Amount || d.Fee != nil && (*d.Fee < 0 || *d.Fee >= d.Deposit || d.Protected && !d.Funded) || d.Reversed && d.Protected ||
		a.Allocation != nil && (d.Allocation == nil || *d.Allocation != *a.Allocation || a.Intent == nil || d.Intent == nil || *d.Intent != *a.Intent) {
		return d, factoryConflict()
	}
	return d, nil
}

func (s *svc) checkAdvance(ctx context.Context, o factoryOrder, action string) error {
	rows, e := s.rt.Pool.Query(ctx, advanceSelect+" WHERE a.order_id=$1 AND a.terms_digest IS NOT NULL AND a.retired_at IS NULL", o.ID)
	if e != nil {
		return e
	}
	advances, e := pgx.CollectRows(rows, pgx.RowToStructByPos[factoryAdvance])
	if e != nil {
		return e
	}
	for _, a := range advances {
		if action == "changes" || a.Allocation == nil {
			return factoryConflict()
		}
		d, e := s.readAdvance(ctx, a)
		if e != nil {
			return e
		}
		if d.State != "VERIFIED_SUCCESS" || !d.Protected || d.Refunded != 0 {
			return factoryConflict()
		}
	}
	return nil
}

// Cancellation can request review but cannot mark a deposit refunded. Only
// a signed readback of the exact funded advance can close that obligation.
func (s *svc) syncManufacturing(ctx context.Context) error {
	if s.payment == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT payment_id FROM vendor_factory_advances WHERE retired_at IS NULL AND next_check<=now() ORDER BY next_check LIMIT 20 FOR UPDATE SKIP LOCKED),
 leased AS (UPDATE vendor_factory_advances a SET next_check=now()+least(60,1+attempts)*interval '15 seconds',attempts=attempts+1
 FROM due WHERE a.payment_id=due.payment_id RETURNING a.*) `+advanceFields+" FROM leased"+advanceJoin)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[factoryAdvance])
	if e != nil {
		return e
	}
	for _, a := range batch {
		d, err := s.readAdvance(ctx, a)
		if err != nil {
			continue
		}
		if a.ReturnDigest != "" {
			if e := s.syncFactoryReturn(ctx, a, d); e != nil {
				return e
			}
			continue
		}
		// Refresh settled installments without driving another installment's
		// state machine. An old deposit cannot pay a pending balance.
		if a.Allocation != nil {
			tag, e := s.rt.Pool.Exec(ctx, `UPDATE vendor_factory_advances SET fee_minor=coalesce($3,fee_minor),
 refunded_minor=$4, funding_confirmed=$5, protected=$6, reversed=$7, checked_at=clock_timestamp(),
 next_check=CASE WHEN $8 THEN now()+interval '15 seconds' ELSE now()+interval '10 minutes' END
 WHERE payment_id=$1 AND attempts=$2 AND retired_at IS NULL AND allocation_ref=$9
 AND (fee_minor IS NULL OR fee_minor=$3 OR $3 IS NULL)`, a.Payment, a.Attempt, d.Fee, d.Refunded, d.Funded || d.Protected, d.Protected, d.Reversed, a.State == "REFUND_PENDING", a.Allocation)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 || a.State != "REFUND_PENDING" {
				continue
			}
		}
		if a.State == "REFUND_PENDING" {
			if a.RefundCase == nil {
				if e := s.requestFactoryRemedy(ctx, a); e != nil {
					continue
				}
				// Observe the persisted case through a subsequent lease.
				continue
			}
			if !s.factoryRefundApproved(ctx, a) {
				continue
			}
		}
		next, action := "", ""
		switch {
		case (a.State == "PAYMENT_PENDING" || a.State == "BALANCE_PENDING") && d.State == "VERIFIED_SUCCESS" && d.Protected && d.Intent != nil && d.Intent.ValidateV7() == nil && d.Allocation != nil && d.Allocation.ValidateV7() == nil && d.Refunded == 0:
			next, action = "APPROVED", "funded"
			if a.State == "BALANCE_PENDING" {
				next = "PAID"
			}
		case (a.State == "PAYMENT_PENDING" || a.State == "BALANCE_PENDING") && ((d.State == "VERIFIED_FAILURE" || d.State == "CANCELLED") && d.Intent != nil || d.State == "EXPIRED" && d.Intent == nil) && d.Allocation == nil:
			next, action = "CANCELLED", "failed"
			if a.State == "BALANCE_PENDING" {
				next = "FINISHED"
			}
		case a.State == "REFUND_PENDING" && !d.Reversed && d.Refunded == a.Amount:
			next, action = "CANCELLED", "refunded"
		default:
			continue
		}
		e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var o factoryOrder
			err := tx.QueryRow(ctx, "SELECT id,version,state FROM vendor_custom_orders WHERE id=$1 AND version=$2 AND state=$3 FOR UPDATE", a.Order, a.Version, a.State).Scan(&o.ID, &o.Version, &o.State)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			intent := d.Intent
			if d.Allocation == nil {
				intent = nil
			}
			tag, err := tx.Exec(ctx, `UPDATE vendor_factory_advances SET intent_ref=$2,allocation_ref=$3,fee_minor=coalesce($4,fee_minor),
 refunded_minor=$5,funding_confirmed=$6,protected=$7,reversed=$8,checked_at=clock_timestamp(),
 next_check=CASE WHEN $3::uuid IS NOT NULL THEN now()+interval '10 minutes' END
 WHERE payment_id=$1 AND attempts=$9 AND retired_at IS NULL`, a.Payment, intent, d.Allocation, d.Fee, d.Refunded, d.Funded || d.Protected, d.Protected, d.Reversed, a.Attempt)
			if err != nil || tag.RowsAffected() != 1 {
				return err
			}
			if next == "FINISHED" {
				if err = renewFactoryBalance(ctx, tx, a.Order); err != nil {
					return err
				}
			}
			_, err = s.commitFactory(ctx, tx, o, next, action, map[string]any{"amount_minor": a.Amount, "currency": "NGN"}, false)
			return err
		})
		if e != nil {
			return e
		}
	}
	return nil
}
