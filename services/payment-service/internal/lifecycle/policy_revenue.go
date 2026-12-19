package lifecycle

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type PolicyRevenue = domainkit.PolicyRevenue

// PolicyRevenue counts the latest allocation per intent. Roll up line
// amounts before joining refunds, reversals or journal postings so neither
// a multi-line order nor a retry can multiply the gross or the platform fee.
func (s *Service) PolicyRevenue(ctx context.Context, id ids.ID) (PolicyRevenue, error) {
	var out PolicyRevenue
	if e := core.Require(ctx, platform.AdminService); e != nil {
		return out, e
	}
	p, e := s.Policy(ctx, id)
	if e != nil {
		return out, e
	}
	if !finance.CommerceCategory(p.Key) {
		return out, core.Fail(422, "COMMERCE_POLICY_REQUIRED")
	}
	out = PolicyRevenue{Policy: id, Key: p.Key, Version: p.Version, Currency: p.Currency, Observed: time.Now().UTC()}
	rows, e := s.DB.Query(ctx, `WITH current_allocations AS (
 SELECT i.legal_entity,i.currency,i.intent_id,i.amount_minor,a.allocation_id,
 (i.state='VERIFIED_SUCCESS' AND i.settlement_state='SETTLED' AND EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id)) funded
 FROM locked_quotes q JOIN payment_intents i ON i.locked_quote_id=q.quote_id AND q.currency=i.currency
 JOIN LATERAL (SELECT allocation_id FROM allocation_snapshots WHERE intent_id=i.intent_id ORDER BY version DESC LIMIT 1) a ON true
 WHERE q.policy_id=$1 AND i.currency=$2
), lines AS (
 SELECT i.*,l.line_id,l.snapshot->>'kind' kind,l.amount_minor line_minor,l.released_minor,
 coalesce(credits.balance,0) posted,
 (l.state IN ('DISPUTED','REVERSED','REVIEW_REQUIRED') OR EXISTS(SELECT FROM financial_cases c WHERE c.line_id=l.line_id AND c.state<>'CLOSED')
 OR EXISTS(SELECT FROM payout_attempts t JOIN financial_reversals v USING(payout_id) WHERE t.line_id=l.line_id)) attention
 FROM current_allocations i JOIN allocation_lines l USING(allocation_id)
 LEFT JOIN LATERAL (
 SELECT sum(CASE WHEN e.side='CREDIT' THEN e.amount_minor::numeric ELSE -e.amount_minor::numeric END) balance
 FROM ledger_accounts r JOIN journal_entries e USING(account_id)
 WHERE r.account_id=l.available_account_id AND r.kind='REVENUE' AND r.wallet_id IS NULL
 AND r.dimension_ref='allocation:'||l.line_id::text AND r.legal_entity=i.legal_entity AND r.currency=i.currency
 ) credits ON l.snapshot->>'kind'='PLATFORM'
), per_intent AS (
 SELECT legal_entity,intent_id,funded,amount_minor gross,bool_or(attention) attention,
 coalesce(sum(line_minor) FILTER(WHERE kind='BENEFICIARY'),0) beneficiary,
 coalesce(sum(line_minor) FILTER(WHERE kind='TAX'),0) tax,
 coalesce(sum(line_minor) FILTER(WHERE kind='DEPOSIT'),0) deposit,
 coalesce(sum(line_minor) FILTER(WHERE kind='PLATFORM'),0) commission,
 coalesce(sum(released_minor) FILTER(WHERE kind='PLATFORM'),0) released,
 sum(posted) posted
 FROM lines GROUP BY legal_entity,intent_id,funded,amount_minor
), observed AS (
 SELECT a.*,f.refunded,r.reversed,
 (attention OR r.reversed<>0 OR f.changing OR posted<>released OR (posted<>0 AND NOT funded)) flagged
 FROM per_intent a
 CROSS JOIN LATERAL (SELECT coalesce(sum(t.amount_minor) FILTER(WHERE t.state='CONFIRMED_REFUNDED' AND NOT EXISTS(SELECT FROM financial_reversals x WHERE x.refund_id=t.refund_id)),0) refunded,
 coalesce(bool_or(t.state NOT IN ('CONFIRMED_FAILED','CANCELLED')),false) changing FROM refund_attempts t WHERE t.intent_id=a.intent_id) f
 CROSS JOIN LATERAL (SELECT coalesce(sum(amount_minor),0) reversed FROM financial_reversals WHERE intent_id=a.intent_id) r
)
SELECT legal_entity,count(*),count(*) FILTER(WHERE funded),count(*) FILTER(WHERE flagged),
 sum(gross),sum(beneficiary+commission),sum(tax),sum(deposit),sum(gross-beneficiary-commission-tax-deposit),
 sum(beneficiary),sum(commission),sum(released),sum(posted),coalesce(sum(posted) FILTER(WHERE flagged),0),sum(refunded),sum(reversed)
 FROM observed GROUP BY legal_entity ORDER BY legal_entity`, id, p.Currency)
	if e != nil {
		return out, e
	}
	out.Items, e = pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.RevenueTotals])
	return out, e
}
