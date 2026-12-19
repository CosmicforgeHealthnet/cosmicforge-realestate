package lifecycle

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type ProviderOutcome = domainkit.ProviderOutcome

// ProviderOutcome serves only the Provider reconciliation worker. A delegated
// operator must always use the stricter verified ProviderWallet read instead.
// A correction cannot reintroduce a beneficiary from a superseded allocation.
func (s *Service) ProviderOutcome(ctx context.Context, id ids.ID) (ProviderOutcome, error) {
	var out ProviderOutcome
	p, e := core.Caller(ctx)
	if e != nil {
		return out, e
	}
	if p.Service != platform.ArtisanService || !p.Delegation.ActorID.IsZero() || !p.Delegation.OrganizationID.IsZero() || p.Delegation.ActorDomain != "" {
		return out, core.Fail(403, "PROVIDER_WORKER_REQUIRED")
	}
	rows, e := s.DB.Query(ctx, `SELECT b.authority_id,b.wallet_id,q.quote_id,i.intent_id,a.allocation_id,b.snapshot->>'role',q.currency,i.state,
 EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id),
 EXISTS(SELECT FROM financial_reversals r WHERE r.intent_id=i.intent_id),
 `+assignedRecovery+`,
 l.line_id,l.state,l.amount_minor,l.released_minor,l.reserved_minor,l.paid_minor,
 coalesce((SELECT sum(f.amount_minor) FROM refund_attempts f WHERE f.intent_id=i.intent_id AND f.line_id=l.line_id
 AND f.state='CONFIRMED_REFUNDED' AND NOT EXISTS(SELECT FROM financial_reversals r WHERE r.refund_id=f.refund_id)),0),
 EXISTS(SELECT FROM financial_cases k WHERE k.line_id=l.line_id AND k.state<>'CLOSED'),
 EXISTS(SELECT FROM payout_attempts t JOIN financial_reversals r USING(payout_id) WHERE t.line_id=l.line_id),
 EXISTS(SELECT FROM refund_attempts t JOIN financial_reversals r USING(refund_id) WHERE t.line_id=l.line_id)
 FROM beneficiary_authorities b JOIN allocation_lines l ON l.authority_id=b.authority_id AND l.wallet_id=b.wallet_id
 JOIN allocation_snapshots a ON a.allocation_id=l.allocation_id
 JOIN payment_intents i ON i.intent_id=a.intent_id
 JOIN locked_quotes q ON q.quote_id=i.locked_quote_id AND q.business_ref=b.business_ref
 WHERE b.authority_id=$1 AND b.source_service=$2 AND b.snapshot->>'domain'='artisan'
 AND b.snapshot->>'role' IN ('ARTISAN','SERVICE_COMPANY','VENDOR','VENDOR_COMPANY')
 AND NOT EXISTS(SELECT FROM allocation_snapshots n WHERE n.intent_id=i.intent_id AND n.version>a.version)
 ORDER BY l.line_id`, id, p.Service)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var line domainkit.ProviderOutcomeLine
		prev := out.Allocation
		if e = rows.Scan(&out.Authority, &out.Wallet, &out.Quote, &out.Intent, &out.Allocation, &out.Role, &out.Currency, &out.Collection, &out.Funded, &out.Reversed, &out.Recovery,
			&line.ID, &line.State, &line.Allocated, &line.Released, &line.Reserved, &line.Paid, &line.Refunded, &line.Disputed, &line.PayoutReversed, &line.RefundReversed); e != nil {
			return ProviderOutcome{}, e
		}
		if !prev.IsZero() && prev != out.Allocation {
			return ProviderOutcome{}, core.Fail(409, "AMBIGUOUS_EARNINGS_AUTHORITY")
		}
		out.Lines = append(out.Lines, line)
	}
	if e = rows.Err(); e != nil {
		return ProviderOutcome{}, e
	}
	if len(out.Lines) == 0 {
		return ProviderOutcome{}, core.Fail(404, "PROVIDER_OUTCOME_NOT_FOUND")
	}
	return out, nil
}
