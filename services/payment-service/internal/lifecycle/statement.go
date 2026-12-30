package lifecycle

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// StatementEntry is one money fact of a payer. A refund that is only approved
// is PENDING, a collection whose result is unknown is CHECKING: neither is
// ever counted as paid or returned.
type StatementEntry struct {
	ID          ids.ID    `json:"entry_id"`
	Kind        string    `json:"kind"`
	State       string    `json:"state"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Category    string    `json:"category"`
	SourceRef   string    `json:"source_ref"`
	IntentID    *ids.ID   `json:"intent_id"`
	QuoteID     *ids.ID   `json:"quote_id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// StatementTotals adds up the whole wallet, not the page.
type StatementTotals struct {
	PaidMinor          int64 `json:"paid_minor"`
	PendingMinor       int64 `json:"pending_minor"`
	RefundedMinor      int64 `json:"refunded_minor"`
	RefundPendingMinor int64 `json:"refund_pending_minor"`
	ReversedMinor      int64 `json:"reversed_minor"`
	DisputedMinor      int64 `json:"disputed_minor"`
	NetMinor           int64 `json:"net_minor"`
}

// Statement is what one wallet paid and got back, per provider result.
type Statement struct {
	WalletID ids.ID           `json:"wallet_id"`
	Currency string           `json:"currency"`
	Totals   StatementTotals  `json:"totals"`
	Items    []StatementEntry `json:"items"`
	Next     *ids.ID          `json:"next_before"`
}

const statementEntries = `WITH e AS (
 SELECT i.intent_id AS id,'PAYMENT'::text AS kind,CASE i.state WHEN 'VERIFIED_SUCCESS' THEN 'PAID' WHEN 'VERIFIED_FAILURE' THEN 'FAILED' WHEN 'CANCELLED' THEN 'CANCELLED' WHEN 'UNKNOWN_OUTCOME' THEN 'CHECKING' WHEN 'RECONCILIATION_EXCEPTION' THEN 'CHECKING' ELSE 'PENDING' END AS state,
  i.amount_minor,i.currency,i.category,coalesce(q.business_ref,i.evidence_ref) AS source_ref,i.intent_id,i.locked_quote_id AS quote_id,i.created_at,i.updated_at
 FROM payment_intents i LEFT JOIN locked_quotes q ON q.quote_id=i.locked_quote_id WHERE i.wallet_id=$1
 UNION ALL
 SELECT r.refund_id,'REFUND',CASE r.state WHEN 'CONFIRMED_REFUNDED' THEN 'REFUNDED' WHEN 'CONFIRMED_FAILED' THEN 'FAILED' WHEN 'CANCELLED' THEN 'CANCELLED' WHEN 'UNKNOWN_OUTCOME' THEN 'CHECKING' WHEN 'REVIEW_REQUIRED' THEN 'CHECKING' ELSE 'PENDING' END,
  r.amount_minor,r.currency,i.category,coalesce(q.business_ref,i.evidence_ref),r.intent_id,i.locked_quote_id,r.created_at,r.updated_at
 FROM refund_attempts r JOIN payment_intents i USING(intent_id) LEFT JOIN locked_quotes q ON q.quote_id=i.locked_quote_id WHERE r.payer_wallet_id=$1
 UNION ALL
 SELECT v.reversal_id,'CHARGEBACK','REVERSED',v.amount_minor,i.currency,i.category,coalesce(q.business_ref,i.evidence_ref),v.intent_id,i.locked_quote_id,v.created_at,v.created_at
 FROM financial_reversals v JOIN payment_intents i USING(intent_id) LEFT JOIN locked_quotes q ON q.quote_id=i.locked_quote_id WHERE i.wallet_id=$1
 UNION ALL
 SELECT c.case_id,'DISPUTE',CASE WHEN c.state='CLOSED' THEN 'CLOSED' WHEN c.state IN ('DECIDED','PARTIAL_AWARD','RELEASE_TO_BENEFICIARY','RETURN_TO_PAYER') THEN 'DECIDED' ELSE 'OPEN' END,
  c.contested_minor,i.currency,i.category,coalesce(q.business_ref,i.evidence_ref),a.intent_id,i.locked_quote_id,c.created_at,c.updated_at
 FROM financial_cases c JOIN allocation_lines l USING(line_id) JOIN allocation_snapshots a USING(allocation_id) JOIN payment_intents i USING(intent_id) LEFT JOIN locked_quotes q ON q.quote_id=i.locked_quote_id WHERE i.wallet_id=$1
)`

// Statement reads one of the caller's own wallets.
func (s *Service) Statement(ctx context.Context, wallet, before ids.ID, limit int) (Statement, error) {
	w, err := s.OwnWallet(ctx, wallet)
	if err != nil {
		return Statement{}, err
	}
	if limit < 1 || limit > 100 {
		return Statement{}, core.Fail(422, "INVALID_PAGE_LIMIT")
	}
	out := Statement{WalletID: w.WalletID, Currency: w.Currency, Items: []StatementEntry{}}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	sum := func(kind, states string) string {
		return `coalesce(sum(amount_minor) FILTER (WHERE kind='` + kind + `' AND state IN (` + states + `)),0)::bigint`
	}
	t := &out.Totals
	err = tx.QueryRow(ctx, statementEntries+` SELECT `+sum("PAYMENT", "'PAID'")+`,`+sum("PAYMENT", "'PENDING','CHECKING'")+`,`+sum("REFUND", "'REFUNDED'")+`,`+sum("REFUND", "'PENDING','CHECKING'")+`,`+sum("CHARGEBACK", "'REVERSED'")+`,`+sum("DISPUTE", "'OPEN'")+` FROM e`, wallet).
		Scan(&t.PaidMinor, &t.PendingMinor, &t.RefundedMinor, &t.RefundPendingMinor, &t.ReversedMinor, &t.DisputedMinor)
	if err != nil {
		return out, err
	}
	t.NetMinor = t.PaidMinor - t.RefundedMinor - t.ReversedMinor
	var from *ids.ID
	if !before.IsZero() {
		from = &before
	}
	rows, err := tx.Query(ctx, statementEntries+` SELECT * FROM e WHERE $2::uuid IS NULL OR id<$2 ORDER BY id DESC LIMIT $3`, wallet, from, limit+1)
	if err != nil {
		return out, err
	}
	if out.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[StatementEntry]); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = &out.Items[limit-1].ID
	}
	return out, nil
}
