package authority

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Properties checks the session, membership and explicit property grants in
// one snapshot. An authorized empty workspace produces one null lateral row.
// A revoked workspace produces no row, even when the previous page had items.
func (s *Store) Properties(ctx context.Context, session Session, workspace, after ids.ID) ([]Property, error) {
	if workspace.ValidateV7() != nil {
		return nil, ErrUnavailable
	}
	var cursor any
	if !after.IsZero() {
		if after.ValidateV7() != nil {
			return nil, ErrUnavailable
		}
		cursor = after
	}
	rows, err := s.pool.Query(ctx, `WITH permitted AS (`+permittedWorkspaces+` AND w.id=$3)
 SELECT item.id,item.state,item.version
 FROM permitted w LEFT JOIN LATERAL (
    SELECT p.id,p.state,p.version FROM property_operations.property_workspace_grants g
    JOIN property_operations.properties p ON p.id=g.property_id
    WHERE g.workspace_id=w.id AND `+livePropertyGrant+`
      AND p.state IN ('DRAFT','VERIFIED')
      AND ($4::uuid IS NULL OR p.id>$4)
    ORDER BY p.id LIMIT 51
 ) item ON true ORDER BY item.id`, session.AccountID, session.SessionID, workspace, cursor)
	if err != nil {
		return nil, err
	}
	type row struct {
		ID      *ids.ID
		State   *string
		Version *int64
	}
	records, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, ErrUnavailable
	}
	items := make([]Property, 0, len(records))
	for _, r := range records {
		if r.ID == nil {
			continue
		}
		items = append(items, Property{ID: *r.ID, State: *r.State, Version: *r.Version})
	}
	return items, nil
}
