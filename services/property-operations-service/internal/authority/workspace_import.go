package authority

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type WorkspaceCandidate struct {
	Origin                                            Origin
	SourceAccount, Organization, Member, Verification ids.ID
	Kind, Role, Name                                  string
}

// ErrChooseCompany means that the session covers several companies.
var ErrChooseCompany = errors.New("select one of the account's companies")

type rowQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

const provenOrigins = `
 SELECT source_account_id,source_session_id,source_workspace_id FROM property_operations.sessions
   WHERE id=$2 AND source_origin=$3
 UNION ALL
 SELECT source_account_id,source_session_id,source_workspace_id FROM property_operations.origin_session_bindings
   WHERE session_id=$2 AND origin=$3`

// WorkspaceCandidate derives the caller and verification case from the
// verified origin session. No account, title, role or case is user-supplied.
// A person who belongs to several companies names the one they mean.
func (s *Store) WorkspaceCandidate(ctx context.Context, session Session, origin Origin, organization ...ids.ID) (WorkspaceCandidate, error) {
	var company ids.ID
	if len(organization) > 0 {
		company = organization[0]
	}
	return workspaceCandidate(ctx, s.pool, session, origin, company)
}

func workspaceCandidate(ctx context.Context, q rowQuery, session Session, origin Origin, company ids.ID) (WorkspaceCandidate, error) {
	c := WorkspaceCandidate{Origin: origin}
	var query string
	switch origin {
	case Owner:
		c.Kind, c.Role = "INDIVIDUAL", "OWNER"
		query = `
   SELECT a.account_id,a.display_name,v.verification_id
   FROM bindings b JOIN po_owner.owner_accounts a ON a.account_id=b.source_account_id
   JOIN po_owner.verification_links v ON v.account_id=a.account_id
   WHERE v.status='VERIFIED' AND v.verification_type='IDENTITY' AND v.subject_type='USER'
      AND v.subject_id=a.account_id AND v.decided_at IS NOT NULL AND a.status='ACTIVE'
      AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp()) AND $4::uuid IS NULL
   ORDER BY v.decided_at DESC,v.verification_id LIMIT 1`
	case Business:
		c.Kind = "BUSINESS"
		query = `
   SELECT b.source_account_id,o.name,v.case_id,o.id,m.id,
      CASE WHEN o.representative_account_id=m.account_id THEN 'REPRESENTATIVE' ELSE 'STAFF' END,count(*) OVER()
   FROM bindings b JOIN po_business.organisations o ON o.id=b.source_workspace_id
   JOIN po_business.verification_links v ON v.organisation_id=o.id AND v.purpose='KYB'
   JOIN po_business.staff_memberships m ON m.organisation_id=o.id AND m.account_id=b.source_account_id
   JOIN po_business.role_templates r ON r.id=m.role_id AND r.organisation_id=o.id
   WHERE o.state='ACTIVE' AND m.status='ACTIVE' AND r.active
     AND m.effective_at<=statement_timestamp() AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
     AND v.provider_status='VERIFIED' AND (v.expires_at IS NULL OR v.expires_at>statement_timestamp())
     AND ($4::uuid IS NULL OR o.id=$4) LIMIT 1`
	default:
		return c, ErrUnavailable
	}
	row := q.QueryRow(ctx, `WITH candidates AS (`+provenOrigins+`), bindings AS (
   SELECT b.* FROM candidates b JOIN property_operations.account_origins a ON a.origin=$3 AND a.source_account_id=b.source_account_id
   WHERE a.account_id=$1 AND a.state='LINKED' AND EXISTS (`+liveSession+`)
    AND property_operations.source_session_expiry($3,b.source_account_id,b.source_session_id,b.source_workspace_id,false)>statement_timestamp()
 )`+query, session.AccountID, session.SessionID, origin, optionalID(company))
	var companies int64
	dest := []any{&c.SourceAccount, &c.Name, &c.Verification}
	if origin == Business {
		dest = append(dest, &c.Organization, &c.Member, &c.Role, &companies)
	}
	err := row.Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrUnavailable
	}
	if err == nil && companies > 1 {
		return WorkspaceCandidate{}, ErrChooseCompany
	}
	return c, err
}

// ImportWorkspace writes only after the caller validates the authoritative
// verification result and the exact local source evidence is read again.
func (s *Store) ImportWorkspace(ctx context.Context, session Session, expected WorkspaceCandidate, expires *time.Time) (Workspace, error) {
	var workspace ids.ID
	var result Workspace
	err := database.WithTx(ctx, s.pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		key := session.AccountID
		if expected.Origin == Business {
			key = expected.Organization
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "po-workspace:"+key.String()); err != nil {
			return err
		}
		current, err := workspaceCandidate(ctx, tx, session, expected.Origin, expected.Organization)
		if err != nil {
			return err
		}
		if current != expected {
			return ErrUnavailable
		}
		var party ids.ID
		if current.Origin == Owner {
			err = tx.QueryRow(ctx, `SELECT id FROM property_operations.legal_parties
			 WHERE person_id=$1 AND kind='INDIVIDUAL' FOR UPDATE`, session.AccountID).Scan(&party)
		} else {
			err = tx.QueryRow(ctx, `SELECT party_id FROM property_operations.workspaces
			 WHERE legacy_organisation_id=$1 AND kind='BUSINESS' FOR UPDATE`, current.Organization).Scan(&party)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			if current.Role == "STAFF" {
				return ErrUnavailable
			}
			party = ids.New()
			var person any
			if current.Origin == Owner {
				person = session.AccountID
			}
			_, err = tx.Exec(ctx, `INSERT INTO property_operations.legal_parties(id,kind,person_id,state)
			 VALUES($1,$2,$3,'PENDING')`, party, current.Kind, person)
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE property_operations.legal_parties
		 SET verification_ref=$2,verification_expires_at=$3,state='VERIFIED'
		 WHERE id=$1 AND state IN ('PENDING','VERIFIED') AND ($3::timestamptz IS NULL OR $3>statement_timestamp())`,
			party, current.Verification, expires)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrUnavailable
		}
		err = tx.QueryRow(ctx, `SELECT id FROM property_operations.workspaces WHERE party_id=$1 AND kind=$2 AND state='ACTIVE'`, party, current.Kind).Scan(&workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			workspace = ids.New()
			tag, err = tx.Exec(ctx, `INSERT INTO property_operations.workspaces
			 (id,kind,party_id,name,state,legacy_organisation_id)
			 SELECT $1,$2,$3,left(trim($4),160),'ACTIVE',$5
			 WHERE NOT EXISTS(SELECT FROM property_operations.workspaces WHERE party_id=$3)`,
				workspace, current.Kind, party, current.Name, optionalID(current.Organization))
			if err == nil && tag.RowsAffected() == 0 {
				return ErrUnavailable
			}
		}
		if err != nil {
			return err
		}
		var version int64
		err = tx.QueryRow(ctx, `INSERT INTO property_operations.memberships AS membership
		 (workspace_id,account_id,role,state,source_origin,source_account_id,source_organisation_id,source_membership_id)
		 VALUES($1,$2,$3,'ACTIVE',$4,$5,$6,$7)
		 ON CONFLICT(workspace_id,account_id) DO UPDATE
		   SET role=EXCLUDED.role,source_membership_id=EXCLUDED.source_membership_id,version=membership.version+1
		 WHERE membership.state='ACTIVE'
		   AND (membership.expires_at IS NULL OR membership.expires_at>statement_timestamp())
		   AND membership.source_origin=EXCLUDED.source_origin
		   AND membership.source_account_id=EXCLUDED.source_account_id
		   AND membership.source_organisation_id IS NOT DISTINCT FROM EXCLUDED.source_organisation_id
		   AND (membership.role,membership.source_membership_id) IS DISTINCT FROM
		       (EXCLUDED.role,EXCLUDED.source_membership_id)
		 RETURNING version`, workspace, session.AccountID, current.Role, current.Origin,
			current.SourceAccount, optionalID(current.Organization), optionalID(current.Member)).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			result, err = workspaceForSession(ctx, tx, session, workspace)
			return err
		}
		if err != nil {
			return err
		}
		action := "WORKSPACE_MEMBERSHIP_ADOPTED"
		if version > 1 {
			action = "WORKSPACE_MEMBERSHIP_REFRESHED"
		}
		_, err = tx.Exec(ctx, `INSERT INTO public.audit_events
		 (audit_id,occurred_at,service,action,actor_type,actor_domain,actor_id,target_type,target_id,result,metadata)
		 VALUES($1,statement_timestamp(),'property-operations-service',$2,
		  'USER','property-operations',$3,'workspace',$4,'SUCCESS',
		  jsonb_build_object('origin',$5::text,'verification_id',$6::uuid,'membership_version',$7::bigint))`,
			ids.New(), action, session.AccountID, workspace, current.Origin, current.Verification, version)
		if err != nil {
			return err
		}
		result, err = workspaceForSession(ctx, tx, session, workspace)
		return err
	})
	if err != nil {
		return Workspace{}, err
	}
	return result, nil
}
