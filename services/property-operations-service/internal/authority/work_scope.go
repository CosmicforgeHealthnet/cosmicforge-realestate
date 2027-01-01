package authority

import (
	"context"
	"errors"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Work names a record of an origin that belongs to one property.
type Work string

const (
	Appointment     Work = "appointment"       // a professional appointment
	Project         Work = "project"           // a project authorization
	ProjectRef      Work = "project_ref"       // the project such an authorization created
	Sale            Work = "sale"              // a sale transaction
	DataRoom        Work = "data_room"         // a company data room
	DueDiligence    Work = "due_diligence"     // a company due-diligence item
	StayDeskRequest Work = "stay_desk_request" // a guest request for one reservation
	SourceProperty  Work = "source_property"   // the origin's own property ID
)

// Each query proves that the record belongs to this owner ($2) or company
// ($3) before it reveals the property.
var workProperties = map[Origin]map[Work]string{
	Owner: {
		Appointment: `SELECT COALESCE(a.property_id,s.property_id) FROM po_owner.professional_appointments a
 LEFT JOIN po_owner.sale_transactions s ON s.id=a.sale_id WHERE a.id=$1 AND a.owner_account_id=$2 AND $3::uuid IS NULL`,
		Project:    `SELECT property_id FROM po_owner.owner_project_authorizations WHERE id=$1 AND owner_id=$2 AND $3::uuid IS NULL`,
		ProjectRef: `SELECT property_id FROM po_owner.owner_project_authorizations WHERE project_id=$1 AND owner_id=$2 AND $3::uuid IS NULL`,
		Sale: `SELECT s.property_id FROM po_owner.sale_transactions s JOIN po_owner.properties p ON p.id=s.property_id
 WHERE s.id=$1 AND p.owner_account_id=$2 AND $3::uuid IS NULL`,
	},
	Business: {
		Appointment:     `SELECT property_id FROM po_business.professional_appointments WHERE id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
		Project:         `SELECT property_id FROM po_business.business_project_authorizations WHERE id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
		ProjectRef:      `SELECT property_id FROM po_business.business_project_authorizations WHERE project_id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
		Sale:            `SELECT property_id FROM po_business.sale_transactions WHERE id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
		DueDiligence:    `SELECT property_id FROM po_business.due_diligence_items WHERE id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
		StayDeskRequest: `SELECT property_id FROM po_business.stay_desk_requests WHERE id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
		DataRoom:        `SELECT property_id FROM po_business.data_rooms WHERE id=$1 AND $2::uuid IS NOT NULL AND organisation_id=$3`,
	},
}

// WorkspaceScope returns the live origin identity behind the selected
// workspace. A personal request needs the person's own workspace and Owner
// session; a company request needs a session for exactly that company.
func (s *Store) WorkspaceScope(ctx context.Context, session Session, workspace ids.ID, origin Origin) (OriginScope, error) {
	var scope OriginScope
	if workspace.ValidateV7() != nil || origin != Owner && origin != Business {
		return scope, ErrUnavailable
	}
	err := s.pool.QueryRow(ctx, `
  WITH proven AS (`+provenOrigins+`), candidates AS (
   SELECT p.*,count(*) OVER() AS matches FROM proven p
   JOIN property_operations.account_origins a ON a.origin=$3 AND a.source_account_id=p.source_account_id
   JOIN property_operations.workspaces selected ON selected.id=$4
   WHERE a.account_id=$1 AND a.state='LINKED'
   AND (($3='OWNER' AND selected.kind='INDIVIDUAL' AND p.source_workspace_id IS NULL)
        OR ($3='BUSINESS' AND selected.kind='BUSINESS' AND p.source_workspace_id=selected.legacy_organisation_id))
   AND property_operations.source_session_expiry($3,p.source_account_id,p.source_session_id,p.source_workspace_id,false)>statement_timestamp()
   AND EXISTS (`+permittedWorkspaces+` AND w.id=$4)
  )
  SELECT source_account_id,source_session_id,source_workspace_id FROM candidates WHERE matches=1`,
		session.AccountID, session.SessionID, origin, workspace).Scan(&scope.AccountID, &scope.SessionID, &scope.OrganizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return OriginScope{}, ErrUnavailable
	}
	return scope, err
}

// Colleagues work under the property evidence their company's representative
// supplied; every other condition of a live grant is unchanged. The origin
// then decides whether this colleague may do the work on that property.
var workPropertyGrant = strings.Replace(livePropertyGrant, "AND a.account_id=$1", "AND (a.account_id=$1 OR e.origin='BUSINESS')", 1)

func init() {
	if workPropertyGrant == livePropertyGrant {
		panic("review the property grant used for professional work")
	}
}

// WorkProperty resolves one canonical property that this workspace may use now.
func (s *Store) WorkProperty(ctx context.Context, session Session, workspace, property ids.ID, origin Origin, scope OriginScope) (OriginScope, error) {
	_, source, err := s.workProperty(ctx, session, workspace, property, origin, scope, "o.property_id")
	scope.PropertyID = source
	return scope, err
}

// WorkRecord resolves the property of an origin's record in the same way. The
// caller learns nothing about a record that is not this owner's or company's.
func (s *Store) WorkRecord(ctx context.Context, session Session, workspace ids.ID, kind Work, record ids.ID, origin Origin, scope OriginScope) (ids.ID, OriginScope, error) {
	source := record
	if record.ValidateV7() != nil {
		return ids.Nil, OriginScope{}, ErrUnavailable
	}
	if kind != SourceProperty {
		query, known := workProperties[origin][kind]
		if !known {
			return ids.Nil, OriginScope{}, ErrUnavailable
		}
		var found *ids.ID
		err := s.pool.QueryRow(ctx, query, record, scope.AccountID, optionalID(scope.OrganizationID)).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && found == nil {
			err = ErrUnavailable
		}
		if err != nil {
			return ids.Nil, OriginScope{}, err
		}
		source = *found
	}
	canonical, _, err := s.workProperty(ctx, session, workspace, source, origin, scope, "o.source_property_id")
	scope.PropertyID = source
	return canonical, scope, err
}

func (s *Store) workProperty(ctx context.Context, session Session, workspace, property ids.ID, origin Origin, scope OriginScope, column string) (ids.ID, ids.ID, error) {
	var canonical, source ids.ID
	if workspace.ValidateV7() != nil || property.ValidateV7() != nil {
		return canonical, source, ErrUnavailable
	}
	// Count every alias before checking evidence, so that a grant cannot make
	// an ambiguous mapping look certain.
	err := s.pool.QueryRow(ctx, `
  WITH candidates AS (
   SELECT o.property_id,o.source_property_id,count(*) OVER() AS matches,
    `+workPropertyGrant+` AND prop.state IN ('DRAFT','VERIFIED') AND (evidence.property_id IS NULL
     OR (evidence.origin=o.origin AND evidence.source_property_id=o.source_property_id
       AND evidence.source_organisation_id IS NOT DISTINCT FROM $6::uuid)) AS usable
   FROM property_operations.property_origins o
   JOIN property_operations.properties prop ON prop.id=o.property_id
   JOIN property_operations.property_workspace_grants g ON g.property_id=prop.id AND g.workspace_id=$3
   LEFT JOIN property_operations.property_grant_sources evidence ON evidence.property_id=g.property_id AND evidence.workspace_id=g.workspace_id
   WHERE o.origin=$5 AND `+column+`=$4
  )
  SELECT property_id,source_property_id FROM candidates WHERE matches=1 AND usable AND EXISTS (`+permittedWorkspaces+` AND w.id=$3)`,
		session.AccountID, session.SessionID, workspace, property, origin, optionalID(scope.OrganizationID)).Scan(&canonical, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrUnavailable
	}
	return canonical, source, err
}
