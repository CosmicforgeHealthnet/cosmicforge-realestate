package app

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"

// Measures are the counts that show money without a certain outcome.
var Measures = []vitals.Measure{
	`SELECT 'money','payments_unresolved',state,count(*)::float8 FROM payment_intents WHERE state IN ('UNKNOWN_OUTCOME','RECONCILIATION_EXCEPTION') GROUP BY state`,
	`SELECT 'money','payments_oldest_unanswered_seconds','OPEN',coalesce(extract(epoch FROM now()-min(updated_at)),0)::float8 FROM payment_intents WHERE state IN ('SUBMITTING','UNKNOWN_OUTCOME')`,
	`SELECT 'money','refunds_unresolved',state,count(*)::float8 FROM refund_attempts WHERE state IN ('UNKNOWN_OUTCOME','REVIEW_REQUIRED') GROUP BY state`,
	`SELECT 'money','payouts_unresolved',state,count(*)::float8 FROM payout_attempts WHERE state IN ('UNKNOWN_OUTCOME','REVIEW_REQUIRED','OTP_REQUIRED') GROUP BY state`,
	`SELECT 'money','reconciliation_open','FINDING',count(*)::float8 FROM reconciliation_findings f WHERE NOT EXISTS(SELECT 1 FROM reconciliation_resolutions r WHERE r.finding_id=f.finding_id)`,
	`SELECT 'money','reconciliation_open','EXCEPTION',count(*)::float8 FROM reconciliation_exceptions WHERE resolved_at IS NULL`,
	`SELECT 'money','unmatched_credits','OPEN',count(*)::float8 FROM unmatched_dva_credits c WHERE NOT EXISTS(SELECT 1 FROM unmatched_dva_resolutions r WHERE r.credit_id=c.credit_id)`,
	`SELECT 'money','callbacks_dead','DEAD',count(*)::float8 FROM provider_inbox WHERE status='DEAD'`,
	`SELECT 'money','callbacks_oldest_seconds','PENDING',coalesce(extract(epoch FROM now()-min(created_at)),0)::float8 FROM provider_inbox WHERE status IN ('PENDING','PROCESSING')`,
	`SELECT 'money','readbacks_dead','DEAD',count(*)::float8 FROM original_readback_jobs WHERE state='DEAD'`,
	`SELECT 'money','opened_pages_unchecked','OPEN',count(*)::float8 FROM payment_intents i LEFT JOIN collection_checks c USING(intent_id) WHERE i.state='INITIALIZED' AND i.created_at>now()-interval '7 days' AND coalesce(c.next_at,i.created_at)<now()-interval '15 minutes'`,
}
