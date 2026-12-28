package authority

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// WorkspaceSource is a legal context the person's live sessions prove. It
// becomes a workspace once its verified case is imported.
type WorkspaceSource struct {
	Origin       Origin  `json:"origin"`
	Organization *ids.ID `json:"organisation_id,omitempty"`
	Name         string  `json:"name"`
	Role         string  `json:"role"`
	Verified     bool    `json:"verified"`
	Workspace    *ids.ID `json:"workspace_id,omitempty"`
}

func (s *Store) WorkspaceSources(ctx context.Context, session Session) ([]WorkspaceSource, error) {
	rows, err := s.pool.Query(ctx, `
 WITH covered AS (`+coveredOrigins+`), proven AS (
  SELECT v.* FROM covered v JOIN property_operations.account_origins l ON l.origin=v.origin AND l.source_account_id=v.source_account_id
  WHERE l.account_id=$1 AND l.state='LINKED' AND EXISTS (`+liveSession+`)
 )
 SELECT DISTINCT 'OWNER',NULL::uuid,a.display_name,'OWNER',EXISTS(SELECT FROM po_owner.verification_links v WHERE v.account_id=a.account_id
    AND v.verification_type='IDENTITY' AND v.subject_type='USER' AND v.subject_id=a.account_id AND v.status='VERIFIED' AND v.decided_at IS NOT NULL
    AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp())),
   (SELECT m.workspace_id FROM property_operations.memberships m WHERE m.account_id=$1 AND m.source_origin='OWNER' AND m.state='ACTIVE')
 FROM proven p JOIN po_owner.owner_accounts a ON p.origin='OWNER' AND a.account_id=p.source_account_id
 UNION ALL
 SELECT DISTINCT 'BUSINESS',o.id,o.name,CASE WHEN o.representative_account_id=p.source_account_id THEN 'REPRESENTATIVE' ELSE 'STAFF' END,
   o.state='ACTIVE' AND EXISTS(SELECT FROM po_business.verification_links v WHERE v.organisation_id=o.id AND v.purpose='KYB' AND v.provider_status='VERIFIED'
    AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp())),
   (SELECT m.workspace_id FROM property_operations.memberships m WHERE m.account_id=$1 AND m.source_origin='BUSINESS' AND m.source_organisation_id=o.id AND m.state='ACTIVE')
 FROM proven p JOIN po_business.organisations o ON p.origin='BUSINESS' AND o.id=p.source_workspace_id
 JOIN po_business.staff_memberships m ON m.organisation_id=o.id AND m.account_id=p.source_account_id AND m.status='ACTIVE'
  AND m.effective_at<=statement_timestamp() AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
 ORDER BY 1 DESC,3,2`, session.AccountID, session.SessionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[WorkspaceSource])
}

// PropertySource maps the origin's property ID, which signed records and
// professional reports carry, to the canonical one. Only the owner or the
// company's representative sees properties that still wait to be imported and
// the property's name; a colleague sees the imported references alone.
type PropertySource struct {
	Origin   Origin  `json:"origin"`
	Source   ids.ID  `json:"source_property_id"`
	Property *ids.ID `json:"property_id,omitempty"`
	Name     string  `json:"name,omitempty"`
}

func (s *Store) PropertySources(ctx context.Context, session Session, workspace, after ids.ID) ([]PropertySource, error) {
	w, err := s.Workspace(ctx, session, workspace)
	if err != nil {
		return nil, err
	}
	origin, names := Owner, `SELECT p.id,p.title FROM po_owner.properties p WHERE p.owner_account_id=$5 AND $6::uuid IS NULL`
	if w.Kind == "BUSINESS" {
		origin, names = Business, `SELECT p.id,p.name FROM po_business.inventory_nodes p WHERE p.organisation_id=$6 AND p.kind='PROPERTY'`
	}
	scope, err := s.WorkspaceScope(ctx, session, workspace, origin)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
 WITH imported AS (
  SELECT o.source_property_id AS source,o.property_id FROM property_operations.property_origins o
  JOIN property_operations.properties prop ON prop.id=o.property_id AND prop.state IN ('DRAFT','VERIFIED')
  JOIN property_operations.property_workspace_grants g ON g.property_id=prop.id AND g.workspace_id=$3
  WHERE o.origin=$4 AND `+workPropertyGrant+` AND EXISTS (`+permittedWorkspaces+` AND w.id=$3)
 ), named AS (`+names+`)
 SELECT $4,coalesce(i.source,n.id),i.property_id,CASE WHEN $8 THEN coalesce(n.title,'') ELSE '' END
 FROM imported i FULL JOIN named n(id,title) ON n.id=i.source
 WHERE (i.source IS NOT NULL OR $8 AND property_operations.verified_property_source($4,$5,$6,n.id) IS NOT NULL)
 AND ($7::uuid IS NULL OR coalesce(i.source,n.id)>$7) ORDER BY 2 LIMIT 51`, session.AccountID, session.SessionID, workspace, origin,
		scope.AccountID, optionalID(scope.OrganizationID), optionalID(after), w.Role != "STAFF")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[PropertySource])
}
