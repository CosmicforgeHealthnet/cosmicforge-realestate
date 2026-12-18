package lifecycle

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type POSBacking = domainkit.POSBacking

// Register payments use one immutable quote and one authority per sale. Only
// Payment can attest funding or confirm that a refund actually cleared.
func (s *Service) POSBacking(ctx context.Context, id ids.ID) (POSBacking, error) {
	var out POSBacking
	var d BookingBacking
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	q, e := s.directBacking(ctx, tx, id, "COMMERCE_POS", "POS", "RETAIL", "POS_BACKING_NOT_FOUND", &d)
	if e != nil {
		return out, e
	}
	if q.ID != id || q.AgreementRef != id.String() || q.BusinessRef != "pos:"+id.String() || q.PayerType != "CUSTOMER" || q.Currency != "NGN" || q.Schedule != "ONE_TIME" || q.ExpiresAt == nil || q.LegalPartyRef != "marketplace:"+d.Buyer.String() {
		return out, fail("POS_QUOTE_MISMATCH")
	}
	for _, c := range q.Components {
		if c.Kind == "TAX" {
			d.Tax += c.AmountMinor
			continue
		}
		if c.Kind != "GOODS" || c.Ref != "GOODS" || c.Beneficiary == nil || *c.Beneficiary != id || c.AmountMinor <= 0 || out.Goods != 0 {
			return out, fail("POS_QUOTE_MISMATCH")
		}
		out.Goods, d.Fee = c.AmountMinor, c.FeeMinor
	}
	d.Amount = q.AmountMinor
	if out.Goods <= 0 || d.Amount != out.Goods+d.Tax {
		return out, fail("POS_QUOTE_MISMATCH")
	}
	if e = directLines(ctx, tx, id, &d); e != nil {
		return out, e
	}
	out.Quote, out.Buyer, out.Agreement, out.Terms, out.Policy = id, d.Buyer, q.AgreementVersion, q.QuoteVersion, d.Policy
	out.Amount, out.Fee, out.Tax, out.Currency = d.Amount, d.Fee, d.Tax, q.Currency
	out.Intent, out.Allocation, out.State, out.Refunded = d.Intent, d.Allocation, d.State, d.Refunded
	out.Funded, out.Protected, out.Reversed, out.Conditions, out.Lines = d.Funded, d.Protected, d.Reversed, d.Conditions, d.Lines
	return out, tx.Commit(ctx)
}
