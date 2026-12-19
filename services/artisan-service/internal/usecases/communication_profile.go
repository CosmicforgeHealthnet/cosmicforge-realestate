package usecases

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A conversation can outlive a public profile. Resolve the current approved
// identity on every read. A missing or paused listing leaves the context
// anonymous and does not reopen a public profile or expose account contacts.
func (s *svc) communicationProfile(ctx context.Context, g communicationGrant) (map[string]any, error) {
	var p profileDetails
	var id ids.ID
	var version int64
	err := s.rt.Pool.QueryRow(ctx, `SELECT f.id,f.version,v.attributes`+profileListing+`
 JOIN provider_communication_resources r ON r.workspace_id=f.workspace_id AND r.kind=$1 AND r.resource_id=$2
 WHERE f.role=CASE WHEN r.kind IN ('JOB','QUOTE','TRADE','WORKMANSHIP') THEN 'ARTISAN' ELSE 'VENDOR' END
 AND `+publishedProfile, g.Kind, g.Resource).Scan(&id, &version, &p)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !safeStorefront(p.StorefrontDetails) {
		return nil, nil
	}
	display := map[string]any{"profile_id": id, "version": version, "name": p.Name, "languages": p.Languages, "contact_preference": p.Contact}
	if p.Logo != nil {
		display["logo_position"] = 0
	}
	return display, nil
}
