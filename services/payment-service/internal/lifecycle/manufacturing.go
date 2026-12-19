package lifecycle

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// A manufacturing advance is an agreed installment of the goods price. It
// cannot be used as a rental security deposit or a labour allocation.
type ManufacturingBacking = domainkit.ManufacturingBacking

func (s *Service) ManufacturingBacking(ctx context.Context, id ids.ID) (ManufacturingBacking, error) {
	var out ManufacturingBacking
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	var status BookingBacking
	q, e := s.directBacking(ctx, tx, id, "VENDOR_MANUFACTURING", "MANUFACTURING", "MADE_TO_ORDER", "MANUFACTURING_BACKING_NOT_FOUND", &status)
	if e != nil {
		return out, e
	}
	order, err := ids.ParseV7(q.AgreementRef)
	if err != nil || q.ID != id || q.BusinessRef != "manufacturing:"+q.AgreementRef || q.PayerType != "CUSTOMER" || q.Currency != "NGN" || q.Schedule != "ONE_TIME" || q.ExpiresAt == nil || q.LegalPartyRef != "marketplace:"+status.Buyer.String() {
		return out, fail("MANUFACTURING_QUOTE_MISMATCH")
	}
	ref := "advance"
	if order != id {
		ref = "balance"
	}
	for _, c := range q.Components {
		if c.Kind == "TAX" && c.TaxBaseRef == ref {
			status.Tax += c.AmountMinor
			continue
		}
		if c.Kind != "MANUFACTURING" || c.Ref != ref || c.Beneficiary == nil || *c.Beneficiary != id || out.Deposit != 0 || c.AmountMinor <= 0 || c.FeeMinor < 0 || c.FeeMinor >= c.AmountMinor {
			return out, fail("MANUFACTURING_QUOTE_MISMATCH")
		}
		out.Deposit, status.Fee = c.AmountMinor, c.FeeMinor
	}
	status.Amount = q.AmountMinor
	if out.Deposit <= 0 || status.Amount != out.Deposit+status.Tax {
		return out, fail("MANUFACTURING_QUOTE_MISMATCH")
	}
	if e = directLines(ctx, tx, id, &status); e != nil {
		return out, e
	}
	out.Order, out.Quote, out.Buyer, out.Agreement, out.Terms = order, id, status.Buyer, q.AgreementVersion, q.QuoteVersion
	out.Amount, out.Fee, out.Currency = status.Amount, &status.Fee, q.Currency
	out.Intent, out.Allocation, out.State, out.Refunded = status.Intent, status.Allocation, status.State, status.Refunded
	out.Funded, out.Protected, out.Reversed = status.Funded, status.Protected, status.Reversed
	// Only Provider reconciles the signed approval and case. A refund for
	// an unrelated dispute is a financial fact but cannot clear this return.
	if out.Allocation != nil && core.Require(ctx, platform.ArtisanService) == nil {
		e = tx.QueryRow(ctx, `SELECT d.admin_case,d.snapshot->>'digest',d.decision,
 (SELECT coalesce(sum(r.amount_minor),0) FROM refund_attempts r JOIN allocation_lines l ON l.line_id=r.line_id
 WHERE l.allocation_id=d.allocation_id AND r.intent_id=$3 AND r.snapshot->>'authority_ref'=d.authority_ref
 AND r.state='CONFIRMED_REFUNDED' AND NOT EXISTS(SELECT FROM financial_reversals v WHERE v.refund_id=r.refund_id))
 FROM manufacturing_return_decisions d WHERE d.quote_id=$1 AND d.allocation_id=$2`, id, out.Allocation, out.Intent).Scan(&out.ReturnCase, &out.ReturnDigest, &out.ReturnOutcome, &out.ReturnRefunded)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return ManufacturingBacking{}, e
		}
	}
	return out, tx.Commit(ctx)
}
