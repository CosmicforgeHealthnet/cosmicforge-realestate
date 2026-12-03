// Package workers holds PM's housekeeping jobs. Retention (spec §§16, 23,
// S23-03) removes operational data whose purpose has ended, never business
// records: expired idempotency records, sign-in codes long after they
// expired (their hash is useless once expired; the security log keeps the
// sign-in history), event-deduplication marks past the broker's redelivery
// horizon, and the personal variables of notifications already settled.
package workers

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

// RetentionStatements are the purges, in order (each bounded per run):
// idempotency records once expired, sign-in codes 30 days after expiry,
// deduplication marks after 90 days, settled notification variables after
// 90 days.
var RetentionStatements = []string{
	`DELETE FROM idempotency_records WHERE id IN (SELECT id FROM idempotency_records WHERE expires_at < now() LIMIT 5000)`,
	`DELETE FROM email_otp_challenges WHERE id IN (SELECT id FROM email_otp_challenges WHERE expires_at < now() - interval '30 days' LIMIT 5000)`,
	`DELETE FROM processed_events WHERE (consumer,event_id) IN (SELECT consumer,event_id FROM processed_events WHERE processed_at < now() - interval '90 days' LIMIT 5000)`,
	`UPDATE notification_requests SET variables='{}'::jsonb,updated_at=now() WHERE id IN (SELECT id FROM notification_requests
		WHERE state IN ('SENT','DELIVERED','SUPPRESSED','FAILED') AND variables<>'{}'::jsonb AND updated_at < now() - interval '90 days' LIMIT 5000)`,
}

// Retention runs the purges.
type Retention struct{ rt *domainkit.Runtime }

// NewRetention builds the job.
func NewRetention(rt *domainkit.Runtime) *Retention { return &Retention{rt: rt} }

// Sweep runs every purge once; one failing does not stop the others.
func (r *Retention) Sweep(ctx context.Context) error {
	var errs []error
	for _, s := range RetentionStatements {
		if _, err := r.rt.Pool.Exec(ctx, s); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
