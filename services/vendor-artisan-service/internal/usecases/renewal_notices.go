package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Binding the deadline as well as the proof prevents an earlier reminder from
// following a renewal. Recheck the same scope before each Notification command.
const renewalMatch = `n.workspace_id=r.workspace_id AND n.recipient_id=r.recipient_id
 AND n.renewal_kind=r.renewal_kind AND n.renewal_id=r.renewal_id AND n.expires_at=r.expires_at`

const renewalNoticeAuthority = ` AND (n.renewal_id IS NULL OR EXISTS(
 SELECT FROM provider_upcoming_renewals r WHERE ` + renewalMatch + `))`

// Allocate IDs in Go to use the platform UUID convention. A single atomic
// insert and unique scope cover overlapping sweeps and lost acknowledgements.
func (s *svc) queueRenewals(ctx context.Context) error {
	batch := make([]ids.ID, 50)
	for i := range batch {
		batch[i] = ids.New()
	}
	_, err := s.rt.Pool.Exec(ctx, `WITH due AS (
 SELECT r.* FROM provider_upcoming_renewals r
 WHERE NOT EXISTS(SELECT FROM provider_activity_notices n WHERE n.renewal_id IS NOT NULL AND `+renewalMatch+`)
 ORDER BY r.expires_at,r.renewal_id,r.renewal_kind LIMIT cardinality($1::uuid[])
 )
 INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at,renewal_kind,renewal_id)
 SELECT ($1::uuid[])[row_number() OVER (ORDER BY expires_at,renewal_id,renewal_kind)],recipient_id,workspace_id,
 'artisan.provider_renewal','ACCOUNT',expires_at,renewal_kind,renewal_id
 FROM due ORDER BY expires_at,renewal_id,renewal_kind ON CONFLICT DO NOTHING`, batch)
	return err
}
