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

// ProjectPaymentScope locates the original property for an exact grant and
// then applies the same live canonical property and origin session checks as
// the property views. The origin still decides each finance action.
func (s *Store) ProjectPaymentScope(ctx context.Context, session Session, workspace, grant ids.ID, origin Origin) (OriginScope, ids.ID, error) {
	if workspace.ValidateV7() != nil || grant.ValidateV7() != nil || origin != Owner && origin != Business {
		return OriginScope{}, ids.Nil, ErrUnavailable
	}
	source := `SELECT a.property_id FROM po_owner.owner_project_authorizations a WHERE a.id=$1 AND w.kind='INDIVIDUAL'`
	if origin == Business {
		source = `SELECT a.property_id FROM po_business.business_project_authorizations a
 WHERE a.id=$1 AND w.kind='BUSINESS' AND a.organisation_id=w.legacy_organisation_id`
	}
	var property ids.ID
	err := s.pool.QueryRow(ctx, `SELECT o.property_id FROM property_operations.workspaces w
 JOIN property_operations.property_workspace_grants g ON g.workspace_id=w.id
 JOIN property_operations.property_origins o ON o.property_id=g.property_id AND o.origin=$3
 WHERE w.id=$2 AND o.source_property_id=(`+source+`)`, grant, workspace, origin).Scan(&property)
	if errors.Is(err, pgx.ErrNoRows) {
		return OriginScope{}, ids.Nil, ErrUnavailable
	}
	if err != nil {
		return OriginScope{}, ids.Nil, err
	}
	scope, err := s.FeatureScope(ctx, session, workspace, property, origin)
	return scope, property, err
}

// FeatureScope translates one granted canonical property to one proven origin
// record. Only active aliases and live origin sessions qualify. Corporate
// sessions must be scoped to exactly the selected workspace's organisation.
// Count all candidate aliases before checking evidence so an ambiguous
// mapping cannot be resolved merely by the presence of a grant.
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
   SELECT p.account_id,p.session_id,p.org_id,o.source_property_id,count(*) OVER() AS matches,
     (evidence.property_id IS NULL OR (evidence.origin=o.origin AND evidence.source_property_id=o.source_property_id
       AND evidence.source_account_id=p.account_id AND evidence.source_organisation_id IS NOT DISTINCT FROM p.org_id)) AS evidence_matches
   FROM proven p
   JOIN property_operations.account_origins a ON a.origin=$5 AND a.source_account_id=p.account_id
   JOIN property_operations.property_origins o ON o.origin=$5 AND o.property_id=$4
   JOIN property_operations.properties prop ON prop.id=o.property_id
   JOIN property_operations.property_workspace_grants g ON g.property_id=prop.id AND g.workspace_id=$3
   JOIN property_operations.workspaces selected ON selected.id=g.workspace_id
   LEFT JOIN property_operations.property_grant_sources evidence ON evidence.property_id=g.property_id AND evidence.workspace_id=g.workspace_id
   WHERE a.account_id=$1 AND a.state='LINKED' AND prop.state IN ('DRAFT','VERIFIED')
   AND `+livePropertyGrant+`
   AND (($5='OWNER' AND selected.kind='INDIVIDUAL' AND p.org_id IS NULL)
        OR ($5='BUSINESS' AND selected.kind='BUSINESS' AND p.org_id=selected.legacy_organisation_id))
   AND property_operations.source_session_expiry($5,p.account_id,p.session_id,p.org_id,false)>statement_timestamp()
   AND EXISTS (`+permittedWorkspaces+` AND w.id=$3)
  )
  SELECT account_id,session_id,org_id,source_property_id FROM candidates WHERE matches=1 AND evidence_matches`,
		session.AccountID, session.SessionID, workspace, property, origin).Scan(&scope.AccountID, &scope.SessionID, &scope.OrganizationID, &scope.PropertyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return OriginScope{}, ErrUnavailable
	}
	return scope, err
}
