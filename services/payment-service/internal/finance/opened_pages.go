package finance

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// CheckOpenedPages asks the provider about payment pages that were opened and
// from which no notice came: the notice was lost, or the customer paid and
// went offline. A page is asked about often at first and then ever more
// rarely, for seven days. Nothing is charged and only money that arrived is
// recorded.
func (s *Service) CheckOpenedPages(ctx context.Context) error {
	if e := core.Require(ctx, platform.PaymentService); e != nil {
		return e
	}
	// Several workers share the pages, and each page is taken by one.
	rows, e := s.DB.Query(ctx, `WITH due AS (
 SELECT i.intent_id,i.created_at FROM payment_intents i WHERE i.state='INITIALIZED' AND i.created_at>now()-interval '7 days' AND i.created_at<now()-interval '5 seconds'
 AND NOT EXISTS(SELECT 1 FROM collection_checks c WHERE c.intent_id=i.intent_id AND c.next_at>now()) ORDER BY i.created_at DESC LIMIT 20 FOR UPDATE SKIP LOCKED)
 INSERT INTO collection_checks(intent_id,next_at) SELECT intent_id,now()+least(interval '6 hours',greatest(interval '5 seconds',(now()-created_at)/4)) FROM due
 ON CONFLICT(intent_id) DO UPDATE SET checks=collection_checks.checks+1,next_at=excluded.next_at,updated_at=now() RETURNING intent_id`)
	if e != nil {
		return e
	}
	pages, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if e != nil {
		return e
	}
	for _, id := range pages {
		var code *string
		if _, e = s.verifyIntent(ctx, id, true); e != nil {
			v := apperrors.CodeOf(e)
			code = &v
		}
		if _, e = s.DB.Exec(ctx, `UPDATE collection_checks SET last_error_code=$2 WHERE intent_id=$1 AND last_error_code IS DISTINCT FROM $2`, id, code); e != nil {
			return e
		}
	}
	return nil
}
