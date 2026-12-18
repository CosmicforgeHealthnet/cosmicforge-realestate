package lifecycle

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type BookingBacking = domainkit.BookingBacking

func (s *Service) directBacking(ctx context.Context, tx pgx.Tx, id ids.ID, policy, product, contract, missing string, out *BookingBacking) (Quote, error) {
	var q Quote
	caller, e := core.Caller(ctx)
	if e != nil {
		return q, e
	}
	if caller.Service != platform.ArtisanService && caller.Service != platform.MarketplaceService {
		return q, core.Fail(403, "SOURCE_NOT_AUTHORIZED")
	}
	// Do not return an expired, unattempted installment until any concurrent
	// charge initialization has committed. Read the joined state after the lock.

	if _, e = tx.Exec(ctx, "SELECT quote_id FROM locked_quotes WHERE quote_id=$1 AND source_service=$2 FOR UPDATE", id, string(platform.MarketplaceService)); e != nil {
		return q, e
	}

	e = tx.QueryRow(ctx, `SELECT q.snapshot,b.account_id,p.version,p.snapshot->'release_conditions',EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id),EXISTS(SELECT FROM financial_reversals r WHERE r.intent_id=i.intent_id),i.intent_id,a.allocation_id,
 coalesce(i.state,CASE WHEN (q.snapshot->>'expires_at')::timestamptz<=now() THEN 'EXPIRED' ELSE 'READY' END),
 coalesce((SELECT sum(r.amount_minor) FROM refund_attempts r WHERE r.intent_id=i.intent_id AND r.state='CONFIRMED_REFUNDED'
 AND NOT EXISTS(SELECT FROM financial_reversals v WHERE v.refund_id=r.refund_id)),0),
 coalesce(i.state='VERIFIED_SUCCESS' AND a.allocation_id IS NOT NULL AND EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM financial_reversals r WHERE r.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM refund_attempts r WHERE r.intent_id=i.intent_id AND r.state NOT IN ('CONFIRMED_FAILED','CANCELLED'))
 AND NOT EXISTS(SELECT FROM financial_cases f JOIN allocation_lines l ON l.line_id=f.line_id WHERE l.allocation_id=a.allocation_id AND f.state<>'CLOSED'),false)
 FROM locked_quotes q JOIN financial_policies p ON p.policy_id=q.policy_id AND p.policy_key=$3 AND p.product=$4 AND p.contract_type=$5
 JOIN wallets w ON w.wallet_id=q.payer_wallet_id JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
 LEFT JOIN payment_intents i ON i.locked_quote_id=q.quote_id
 LEFT JOIN allocation_snapshots a ON a.intent_id=i.intent_id
 WHERE q.quote_id=$1 AND q.source_service=$2 AND q.source_domain='marketplace'
 ORDER BY a.version DESC NULLS LAST LIMIT 1`, id, string(platform.MarketplaceService), policy, product, contract).Scan(&q, &out.Buyer, &out.Policy, &out.Conditions, &out.Funded, &out.Reversed, &out.Intent, &out.Allocation, &out.State, &out.Refunded, &out.Protected)
	if errors.Is(e, pgx.ErrNoRows) {
		return q, core.Fail(404, missing)
	}
	if e != nil {
		return q, e
	}
	if caller.Service == platform.MarketplaceService {
		if _, e = s.OwnWalletWith(ctx, tx, q.PayerWalletID); e != nil {
			return q, e
		}
	}

	return q, nil
}
func directLines(ctx context.Context, tx pgx.Tx, id ids.ID, out *BookingBacking) error {
	if out.Allocation != nil {
		rows, e := tx.Query(ctx, `SELECT line_id,amount_minor,released_minor FROM allocation_lines WHERE allocation_id=$1 AND authority_id=$2 ORDER BY line_id`, *out.Allocation, id)
		if e != nil {
			return e
		}
		out.Lines, e = pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.BookingLine])
		if e != nil {
			return e
		}
		total := int64(0)
		for _, line := range out.Lines {
			total += line.Amount
		}
		if total != out.Amount-out.Fee-out.Tax {
			out.Protected = false
		}
	}
	return nil
}
func (s *Service) BookingBacking(ctx context.Context, id ids.ID) (BookingBacking, error) {
	var out BookingBacking
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	q, e := s.directBacking(ctx, tx, id, "ARTISAN_SERVICE", "SERVICE", "VISIT", "BOOKING_BACKING_NOT_FOUND", &out)
	if e != nil {
		return out, e
	}
	booking, e := ids.ParseV7(q.AgreementRef)
	if e != nil || booking == id || q.ID != id || q.BusinessRef != "booking:"+q.AgreementRef || q.PayerType != "CUSTOMER" || q.Currency != "NGN" || q.Schedule != "ONE_TIME" || q.ExpiresAt == nil || q.LegalPartyRef != "marketplace:"+out.Buyer.String() {
		return out, fail("BOOKING_QUOTE_MISMATCH")
	}
	out.Booking, out.Quote, out.Agreement, out.Terms, out.Amount, out.Currency = booking, id, q.AgreementVersion, q.QuoteVersion, q.AmountMinor, q.Currency
	for _, c := range q.Components {
		if c.Kind == "TAX" {
			out.Tax += c.AmountMinor
			continue
		}
		field := map[string]*int64{"LABOUR": &out.Labour, "MATERIALS": &out.Materials, "CALL_OUT": &out.Callout}[c.Kind]
		if field == nil || *field != 0 || c.Ref != c.Kind || c.Beneficiary == nil || *c.Beneficiary != id || c.AmountMinor <= 0 {
			return out, fail("BOOKING_QUOTE_MISMATCH")
		}
		*field = c.AmountMinor
		out.Fee += c.FeeMinor
	}
	if out.Labour <= 0 || out.Amount != out.Labour+out.Materials+out.Callout+out.Tax {
		return out, fail("BOOKING_QUOTE_MISMATCH")
	}
	if e = directLines(ctx, tx, id, &out); e != nil {
		return out, e
	}
	return out, tx.Commit(ctx)
}
