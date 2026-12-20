package authority

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type OriginScope struct {
	AccountID, SessionID, OrganizationID, PropertyID ids.ID
}

// FeatureScope translates one granted canonical property to one proven origin
// record. Only active aliases and live origin sessions qualify. Corporate
// sessions must be scoped to exactly the selected workspace's organisation.
func (s *Store) FeatureScope(ctx context.Context, session Session, workspace, property ids.ID, origin Origin) (OriginScope, error) {
	var scope OriginScope
	if workspace.ValidateV7() != nil || property.ValidateV7() != nil || origin != Owner && origin != Business {
		return scope, ErrUnavailable
	}
	err := s.pool.QueryRow(ctx, `
  WITH proven(account_id,session_id,org_id) AS (
   SELECT source_account_id,source_session_id,source_workspace_id FROM property_operations.sessions
     WHERE id=$2 AND source_origin=$5
   UNION ALL
   SELECT source_account_id,source_session_id,source_workspace_id FROM property_operations.origin_session_bindings
     WHERE session_id=$2 AND origin=$5
  ), candidates AS (
   SELECT p.account_id,p.session_id,p.org_id,o.source_property_id,count(*) OVER() AS matches
   FROM proven p
   JOIN property_operations.account_origins a ON a.origin=$5 AND a.source_account_id=p.account_id
   JOIN property_operations.property_origins o ON o.origin=$5 AND o.property_id=$4
   JOIN property_operations.properties prop ON prop.id=o.property_id
   JOIN property_operations.property_workspace_grants g ON g.property_id=prop.id AND g.workspace_id=$3
   JOIN property_operations.workspaces selected ON selected.id=g.workspace_id
   WHERE a.account_id=$1 AND a.state='LINKED' AND prop.state IN ('DRAFT','VERIFIED')
   AND `+livePropertyGrant+`
   AND (($5='OWNER' AND selected.kind='INDIVIDUAL' AND p.org_id IS NULL)
        OR ($5='BUSINESS' AND selected.kind='BUSINESS' AND p.org_id=selected.legacy_organisation_id))
   AND property_operations.source_session_expiry($5,p.account_id,p.session_id,p.org_id,false)>statement_timestamp()
   AND EXISTS (`+permittedWorkspaces+` AND w.id=$3)
  )
  SELECT account_id,session_id,org_id,source_property_id FROM candidates WHERE matches=1`,
		session.AccountID, session.SessionID, workspace, property, origin).Scan(&scope.AccountID, &scope.SessionID, &scope.OrganizationID, &scope.PropertyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return OriginScope{}, ErrUnavailable
	}
	return scope, err
}
