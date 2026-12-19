package lifecycle

import (
	"context"
	"encoding/hex"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A property-supply invoice is owned by the paying source. It has no
// Marketplace checkout. A review must cover exactly one whole delivery.
func (s *Service) returnQuote(ctx context.Context, tx pgx.Tx, in GoodsReturnReview) (Quote, bool, error) {
	var q Quote
	err := tx.QueryRow(ctx, `SELECT q.snapshot FROM locked_quotes q JOIN financial_policies p USING(policy_id)
 WHERE q.quote_id=$1 AND p.product='GOODS' AND
 ((p.policy_key='VENDOR_GOODS' AND p.contract_type='READY_STOCK') OR (p.policy_key='VENDOR_WHOLESALE' AND p.contract_type='WHOLESALE' AND q.source_service=$4))
 AND ((q.source_service=$2 AND q.source_domain=$3 AND q.snapshot->>'payer_type'='OWNER') OR
 (q.source_service=$4 AND q.source_domain=$5 AND q.snapshot->>'payer_type'='BUSINESS')) FOR UPDATE OF q`,
		in.Quote, string(platform.IndividualOwnerService), string(platform.DomainIndividualOwner), string(platform.BusinessOperationsService), string(platform.DomainBusinessOperations)).Scan(&q)
	if errors.Is(err, pgx.ErrNoRows) {
		q, err = s.goods(ctx, tx, in.Quote)
		return q, false, err
	}
	if err != nil {
		return q, false, err
	}
	hash, err := hex.DecodeString(q.QuoteVersion)
	delivery, de := hex.DecodeString(q.AgreementVersion)
	if err != nil || de != nil || len(hash) != 32 || len(delivery) != 32 || q.ID != in.Quote || q.BusinessRef != "property-supply:"+in.Order.String() || q.AgreementRef != in.Order.String() ||
		q.Currency != "NGN" || q.Schedule != "ONE_TIME" || q.AmountMinor != in.Amount ||
		in.Digest != domainkit.SupplyReturnDigest(in.Return, in.Quote, in.Allocation, in.Order, in.Variant, in.Amount, q.QuoteVersion, q.AgreementVersion) {
		return q, false, fail("RETURN_COMPONENT_MISMATCH")
	}
	var active bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM allocation_snapshots a JOIN payment_intents i USING(intent_id)
 JOIN transaction_funding f USING(intent_id) JOIN locked_quotes q ON q.quote_id=i.locked_quote_id JOIN financial_policies p ON p.policy_id=q.policy_id
 WHERE a.allocation_id=$1 AND i.locked_quote_id=$2 AND i.state='VERIFIED_SUCCESS' AND i.category=p.policy_key
 AND i.source_service=q.source_service AND i.evidence_ref=$3 AND i.amount_minor=$4 AND i.currency='NGN'
 AND NOT EXISTS(SELECT FROM allocation_snapshots newer WHERE newer.intent_id=a.intent_id AND newer.version>a.version)
 AND NOT EXISTS(SELECT FROM allocation_lines l WHERE l.allocation_id=a.allocation_id AND l.released_minor>0)
 AND NOT EXISTS(SELECT FROM financial_reversals r WHERE r.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM refund_attempts r WHERE r.intent_id=i.intent_id AND r.state NOT IN ('CONFIRMED_FAILED','CANCELLED')))`, in.Allocation, in.Quote, q.QuoteVersion, q.AmountMinor).Scan(&active)
	if err != nil {
		return q, false, err
	}
	if !active {
		return q, false, core.Fail(409, "RETURN_REQUIRES_ACTIVE_ALLOCATION")
	}
	return q, true, nil
}
