package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) readPOSFunding(ctx context.Context, id, buyer ids.ID, goods, amount int64, digest, terms string) (domainkit.POSBacking, error) {
	var result struct{ Data domainkit.POSBacking }
	if s.payment == nil {
		return result.Data, apperrors.Unavailable("Payment confirmation is unavailable.")
	}
	if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/pos-backing/" + id.String()}, &result); e != nil {
		return result.Data, httpx.ToAppError(e)
	}
	d := result.Data
	if d.Quote != id || d.Buyer != buyer || d.Goods != goods || d.Amount != amount || d.Agreement != digest || d.Terms != terms || d.Currency != "NGN" || d.Tax < 0 || d.Tax != amount-goods || d.Fee < 0 || d.Fee >= goods || d.Refunded < 0 || d.Refunded > amount || d.Intent != nil && d.Intent.ValidateV7() != nil || d.Allocation != nil && (d.Allocation.ValidateV7() != nil || d.Intent == nil) {
		return d, posChanged()
	}
	return d, nil
}

func (s *svc) acceptCharge(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.BookingConsent
	var c domainkit.POSCharge
	var checks saleChecks
	var q domainkit.CommerceQuote
	var d domainkit.POSBacking
	pre := func(ctx context.Context) error {
		buyer := domainkit.ActorID(ctx)
		if !signedBuyer(ctx, buyer) {
			return posMissing()
		}
		if !input.Authorize || input.Payment != id || len(input.Terms) != 64 || input.Amount < 1 || input.Amount > maxCash {
			return posChanged()
		}
		c, e = scanCharge(s.rt.Pool.QueryRow(ctx, posChargeSelect+" WHERE c.id=$1 AND c.buyer_ref=$2", id, buyer))
		if e != nil {
			return e
		}
		if c.State != "READY" || !c.Expires.After(s.rt.Now()) {
			return posChanged()
		}
		q = domainkit.CommerceQuote{Lines: c.Lines, Expires: c.Expires}
		checks, e = s.verifySale(ctx, q)
		if e != nil {
			return e
		}
		if checks.validUntil.Before(c.Expires) {
			return staleSale()
		}
		d, e = s.readPOSFunding(ctx, id, buyer, c.Goods, input.Amount, c.Agreement, input.Terms)
		if e != nil {
			return e
		}
		if d.State != "READY" || d.Intent != nil || d.Reversed || d.Refunded != 0 {
			return posChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "pos.pay", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := checks.lock(ctx, tx, q); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_pos_charges c SET state='PENDING',amount_minor=$2,terms_digest=$3,fee_minor=$4,tax_minor=$5,next_check=now()
 FROM vendor_pos_shifts st JOIN vendor_pos_registers pr ON pr.id=st.register_id,provider_workspaces w
 WHERE c.id=$1 AND c.shift_id=st.id AND st.state='OPEN' AND w.id=c.workspace_id AND w.created_by=c.approved_by
 AND c.state='READY' AND c.expires_at>clock_timestamp() AND c.buyer_ref=$6
 AND (st.cashier=w.created_by OR EXISTS(SELECT FROM provider_staff g WHERE g.id=st.membership_id AND g.account_id=st.cashier
 AND g.warehouse_id=pr.warehouse_id AND g.state='ACTIVE' AND 'VENDOR_CASHIER'=ANY(g.permissions)))`, id, d.Amount, d.Terms, d.Fee, d.Tax, d.Buyer)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, posChanged()
		}
		// Once consent is recorded only definitive Payment evidence can free the stock.
		tag, e = tx.Exec(ctx, `UPDATE vendor_stock_reservations h SET expires_at='9999-12-30'
 FROM vendor_pos_charge_holds p,vendor_stock_lots l,vendor_products product,vendor_product_skus sku,
 jsonb_array_elements($2::jsonb) line
 WHERE p.charge_id=$1 AND h.id=p.reservation_id AND h.state='HELD' AND h.expires_at>clock_timestamp()
 AND l.id=h.lot_id AND l.sku_id=sku.variant_id AND sku.product_id=product.id AND sku.variant_id=(line->>'variant_id')::uuid
 AND product.version=(line->>'product_version')::bigint AND product.id=(line->>'product_id')::uuid
 AND (l.expires_at IS NULL OR l.expires_at>$3)`, id, c.Lines, c.Expires)
		if e != nil {
			return domainkit.Change{}, e
		}
		if int(tag.RowsAffected()) != len(c.Lines) {
			return domainkit.Change{}, staleSale()
		}
		return chargeResult(ctx, tx, id, 200, "authorized")
	})
}

// Inspection and owner step-up authorize a request. The original immutable
// receipt and stock remain untouched until Payment reports a full refund.
func requestPOSRefund(ctx context.Context, tx pgx.Tx, id, owner ids.ID, amount int64, action, reason string) (domainkit.Change, error) {
	tag, e := tx.Exec(ctx, `UPDATE vendor_pos_charges c SET state='REFUND_PENDING',refund_shift=st.id,refund_owner=$2,refund_action=$3,refund_reason=$4,next_check=now(),attempts=attempts+1
 FROM vendor_pos_receipts r JOIN vendor_pos_shifts st ON st.register_id=r.register_id
 WHERE c.id=$1 AND r.id=c.id AND st.state='OPEN' AND c.state IN ('SETTLED','REVIEW') AND c.reversed IS DISTINCT FROM true AND c.funding_confirmed IS DISTINCT FROM false AND c.refund_action IS NULL AND c.amount_minor=$5
 AND ($3='VOID' AND st.id=r.shift_id OR $3='RETURN' AND NOT EXISTS(SELECT FROM jsonb_array_elements(r.lines) line
 WHERE r.occurred_at+coalesce((line->>'return_window_days')::int,0)*interval '1 day'<clock_timestamp()))`, id, owner, action, reason, amount)
	if e != nil {
		return domainkit.Change{}, e
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, posChanged()
	}
	return chargeResult(ctx, tx, id, 202, "refund_requested")
}
