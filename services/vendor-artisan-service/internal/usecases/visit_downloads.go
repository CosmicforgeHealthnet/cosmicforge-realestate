package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A Media grant stores the receipt ID in its purpose. The immutable upload
// and its checksum stay in Media. A failed insert never discloses a URL.
type visitRead struct {
	scope                        string
	caller                       platform.Service
	booking, media, actor, grant ids.ID
	version                      int64
	index                        int
	report                       string
}

func (s *svc) recordVisitRead(ctx context.Context, in visitRead, receipt ids.ID, link domainkit.VisitLink) error {
	_, err := s.rt.Pool.Exec(ctx, `INSERT INTO artisan_visit_downloads
 (id,booking_id,media_id,access_scope,caller_service,actor_ref,grant_ref,evidence_version,file_index,report_digest,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,''),$11)`,
		receipt, in.booking, in.media, in.scope, string(in.caller), in.actor, in.grant, in.version, in.index, in.report, link.Expires)
	return err
}
