package lifecycle

// Both the delegated wallet and worker outcome read the same line-level facts.
// Withheld is actual frozen money. A dispute is a subset, never an additional
// deduction. Protected future earnings and payouts in flight are not freezes.
// Scope each aggregate before joining payout attempts, which can fan out.
const providerAmounts = `refunds.confirmed,
 holds.frozen + claims.frozen,
 claims.contested + CASE WHEN l.state='DISPUTED' THEN holds.frozen ELSE 0 END`

const providerAmountsJoin = `
 CROSS JOIN LATERAL (
   SELECT coalesce(sum(f.amount_minor),0) confirmed FROM refund_attempts f
   WHERE f.line_id=l.line_id AND f.state='CONFIRMED_REFUNDED'
   AND NOT EXISTS(SELECT FROM financial_reversals r WHERE r.refund_id=f.refund_id)
 ) refunds
 CROSS JOIN LATERAL (
   SELECT coalesce(sum(b.balance_minor),0) frozen FROM account_balances b
   WHERE b.wallet_id=l.wallet_id AND b.kind='FROZEN'
   AND b.dimension_ref IN ('allocation:'||l.line_id::text||':held-protected','allocation:'||l.line_id::text||':held-available')
 ) holds
 CROSS JOIN LATERAL (
   SELECT coalesce(sum(c.contested_minor),0) contested,coalesce(sum(b.balance_minor),0) frozen
   FROM financial_cases c JOIN account_balances b ON b.account_id=c.frozen_account_id
   WHERE c.line_id=l.line_id AND c.state<>'CLOSED' AND b.wallet_id=l.wallet_id AND b.kind='FROZEN'
 ) claims `
