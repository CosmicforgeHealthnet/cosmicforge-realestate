package lifecycle

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A manufacturing advance is an agreed installment of the goods price. It
// cannot be used as a rental security deposit or a labour allocation.
type ManufacturingBacking struct {
	Order      ids.ID  `json:"order_id"`
	Quote      ids.ID  `json:"quote_id"`
	Buyer      ids.ID  `json:"buyer_ref"`
	Agreement  string  `json:"agreement_digest"`
	Terms      string  `json:"terms_digest"`
	Amount     int64   `json:"amount_minor"`
	Deposit    int64   `json:"deposit_minor"`
	Currency   string  `json:"currency"`
	Intent     *ids.ID `json:"intent_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	State      string  `json:"state"`
	Refunded   int64   `json:"refunded_minor"`
	Protected  bool    `json:"protected"`
}

func (s *Service) ManufacturingBacking(ctx context.Context, id ids.ID) (ManufacturingBacking, error) {
	var out ManufacturingBacking
	caller, e := core.Caller(ctx)
	if e != nil {
		return out, e
	}
	if caller.Service != platform.ArtisanService && caller.Service != platform.MarketplaceService {
		return out, core.Fail(403, "SOURCE_NOT_AUTHORIZED")
	}
	// Do not return an expired, unattempted installment until any concurrent
	// charge initialization has committed. Read the joined state after the lock.
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT quote_id FROM locked_quotes WHERE quote_id=$1 AND source_service=$2 FOR UPDATE", id, string(platform.MarketplaceService)); e != nil {
		return out, e
	}
	var q Quote
	e = tx.QueryRow(ctx, `SELECT q.snapshot,b.account_id,i.intent_id,a.allocation_id,
 coalesce(i.state,CASE WHEN (q.snapshot->>'expires_at')::timestamptz<=now() THEN 'EXPIRED' ELSE 'READY' END),
 coalesce((SELECT sum(r.amount_minor) FROM refund_attempts r WHERE r.intent_id=i.intent_id AND r.state='CONFIRMED_REFUNDED'
 AND NOT EXISTS(SELECT FROM financial_reversals v WHERE v.refund_id=r.refund_id)),0),
 coalesce(i.state='VERIFIED_SUCCESS' AND a.allocation_id IS NOT NULL AND EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM financial_reversals r WHERE r.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM refund_attempts r WHERE r.intent_id=i.intent_id AND r.state NOT IN ('CONFIRMED_FAILED','CANCELLED'))
 AND NOT EXISTS(SELECT FROM financial_cases f JOIN allocation_lines l ON l.line_id=f.line_id WHERE l.allocation_id=a.allocation_id AND f.state<>'CLOSED'),false)
 FROM locked_quotes q JOIN financial_policies p ON p.policy_id=q.policy_id AND p.policy_key='VENDOR_MANUFACTURING' AND p.product='MANUFACTURING' AND p.contract_type='MADE_TO_ORDER'
 JOIN wallets w ON w.wallet_id=q.payer_wallet_id JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
 LEFT JOIN payment_intents i ON i.locked_quote_id=q.quote_id
 LEFT JOIN allocation_snapshots a ON a.intent_id=i.intent_id
 WHERE q.quote_id=$1 AND q.source_service=$2 AND q.source_domain='marketplace'
 ORDER BY a.version DESC NULLS LAST LIMIT 1`, id, string(platform.MarketplaceService)).Scan(&q, &out.Buyer, &out.Intent, &out.Allocation, &out.State, &out.Refunded, &out.Protected)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, core.Fail(404, "MANUFACTURING_BACKING_NOT_FOUND")
	}
	if e != nil {
		return out, e
	}
	if caller.Service == platform.MarketplaceService {
		if _, e = s.OwnWalletWith(ctx, tx, q.PayerWalletID); e != nil {
			return ManufacturingBacking{}, e
		}
	}
	order, err := ids.ParseV7(q.AgreementRef)
	if err != nil || q.ID != id || q.BusinessRef != "manufacturing:"+q.AgreementRef || q.PayerType != "CUSTOMER" || q.Currency != "NGN" || q.Schedule != "ONE_TIME" || q.ExpiresAt == nil {
		return out, fail("MANUFACTURING_QUOTE_MISMATCH")
	}
	out.Order = order
	ref := "advance"
	if order != id {
		ref = "balance"
	}
	out.Quote, out.Agreement, out.Terms, out.Amount, out.Currency = id, q.AgreementVersion, q.QuoteVersion, q.AmountMinor, q.Currency
	for _, c := range q.Components {
		if c.Kind == "TAX" && c.TaxBaseRef == ref {
			continue
		}
		if c.Kind != "MANUFACTURING" || c.Ref != ref || c.Beneficiary == nil || *c.Beneficiary != id || out.Deposit != 0 || c.AmountMinor <= 0 {
			return out, fail("MANUFACTURING_QUOTE_MISMATCH")
		}
		out.Deposit = c.AmountMinor
	}
	if out.Deposit <= 0 {
		return out, fail("MANUFACTURING_QUOTE_MISMATCH")
	}
	return out, tx.Commit(ctx)
}
