package authority

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type PropertyCandidate struct {
	Origin                                                    Origin
	SourceAccount, Organization, SourceProperty, Verification ids.ID
}

// A source-backed grant is valid only while its evidence still refers to
// this exact property, workspace and verification. Independent grants have
// no source evidence and retain their own lifecycle and membership checks.
const livePropertyGrant = `
 g.state='ACTIVE' AND (g.expires_at IS NULL OR g.expires_at>statement_timestamp())
 AND NOT EXISTS (
   SELECT FROM property_operations.property_grant_sources e
   WHERE e.property_id=g.property_id AND e.workspace_id=g.workspace_id AND NOT (
    e.verification_id=g.authority_ref
    AND EXISTS(SELECT FROM property_operations.property_origins ref
      WHERE ref.origin=e.origin AND ref.source_property_id=e.source_property_id
      AND ref.property_id=g.property_id)
    AND EXISTS(SELECT FROM property_operations.workspaces target WHERE target.id=g.workspace_id
      AND ((e.origin='OWNER' AND target.kind='INDIVIDUAL' AND e.source_organisation_id IS NULL)
        OR (e.origin='BUSINESS' AND target.kind='BUSINESS'
          AND target.legacy_organisation_id=e.source_organisation_id)))
    AND EXISTS(SELECT FROM property_operations.account_origins a WHERE a.origin=e.origin
      AND a.source_account_id=e.source_account_id AND a.account_id=$1 AND a.state='LINKED')
    AND property_operations.verified_property_source(e.origin,e.source_account_id,e.source_organisation_id,e.source_property_id)
       IS NOT DISTINCT FROM e.verification_id)
 )`

func (s *Store) PropertyCandidate(ctx context.Context, session Session, workspace, sourceProperty ids.ID, origin Origin) (PropertyCandidate, error) {
	return propertyCandidate(ctx, s.pool, session, workspace, sourceProperty, origin)
}

func propertyCandidate(ctx context.Context, q rowQuery, session Session, workspace, sourceProperty ids.ID, origin Origin) (PropertyCandidate, error) {
	out := PropertyCandidate{Origin: origin, SourceProperty: sourceProperty}
	if sourceProperty.ValidateV7() != nil || workspace.ValidateV7() != nil || origin != Owner && origin != Business {
		return out, ErrUnavailable
	}
	var verification *ids.ID
	err := q.QueryRow(ctx, `
 WITH current_origins AS (
  SELECT source_account_id,source_session_id,source_workspace_id FROM property_operations.sessions
    WHERE id=$2 AND source_origin=$5
  UNION ALL
  SELECT source_account_id,source_session_id,source_workspace_id FROM property_operations.origin_session_bindings
    WHERE session_id=$2 AND origin=$5
 )
 SELECT m.source_account_id,m.source_organisation_id,
        property_operations.verified_property_source($5,m.source_account_id,m.source_organisation_id,$4)
 FROM property_operations.memberships m
 JOIN current_origins s ON s.source_account_id=m.source_account_id AND s.source_workspace_id IS NOT DISTINCT FROM m.source_organisation_id
 WHERE m.workspace_id=$3 AND m.account_id=$1 AND m.source_origin=$5
 AND (($5='OWNER' AND m.role='OWNER') OR ($5='BUSINESS' AND m.role='REPRESENTATIVE'))
 AND property_operations.source_session_expiry($5,s.source_account_id,s.source_session_id,s.source_workspace_id,false)>statement_timestamp()
 AND EXISTS (`+permittedWorkspaces+` AND w.id=$3)`, session.AccountID, session.SessionID, workspace, sourceProperty, origin).
		Scan(&out.SourceAccount, &out.Organization, &verification)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && verification == nil {
		return PropertyCandidate{}, ErrUnavailable
	}
	if err != nil {
		return PropertyCandidate{}, err
	}
	out.Verification = *verification
	return out, nil
}

// ImportProperty creates one canonical ID per qualified origin reference.
// A verified case grants this workspace access to that property only.
func (s *Store) ImportProperty(ctx context.Context, session Session, workspace ids.ID, expected PropertyCandidate, expires *time.Time) (Property, error) {
	var id ids.ID
	var result Property
	err := database.WithTx(ctx, s.pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "po-property:"+string(expected.Origin)+":"+expected.SourceProperty.String()); err != nil {
			return err
		}
		c, err := propertyCandidate(ctx, tx, session, workspace, expected.SourceProperty, expected.Origin)
		if err != nil {
			return err
		}
		if c != expected {
			return ErrUnavailable
		}
		var current bool
		err = tx.QueryRow(ctx, `SELECT $1::timestamptz IS NULL OR $1>statement_timestamp()`, expires).Scan(&current)
		if err != nil {
			return err
		}
		if !current {
			return ErrUnavailable
		}
		err = tx.QueryRow(ctx, `SELECT property_id FROM property_operations.property_origins
		 WHERE origin=$1 AND source_property_id=$2 FOR UPDATE`, c.Origin, c.SourceProperty).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			id = ids.New()
			if _, err = tx.Exec(ctx, `INSERT INTO property_operations.properties(id,state) VALUES($1,'VERIFIED')`, id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO property_operations.property_origins(origin,source_property_id,property_id) VALUES($1,$2,$3)`, c.Origin, c.SourceProperty, id)
		}
		if err != nil {
			return err
		}
		// Repointing an alias must not let an old grant follow it to a new
		// canonical property, or create a second grant for the same source.
		var misplaced bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_operations.property_grant_sources
      WHERE origin=$1 AND source_property_id=$2 AND workspace_id=$3 AND property_id<>$4)`,
			c.Origin, c.SourceProperty, workspace, id).Scan(&misplaced)
		if err != nil {
			return err
		}
		if misplaced {
			return ErrUnavailable
		}
		if err = adoptPropertyGrant(ctx, tx, session, id, workspace, c, expires); err != nil {
			return err
		}
		result, err = propertyForSession(ctx, tx, session, workspace, id)
		return err
	})
	if err != nil {
		return Property{}, err
	}
	return result, nil
}

func adoptPropertyGrant(ctx context.Context, tx pgx.Tx, session Session, id, workspace ids.ID, c PropertyCandidate, expires *time.Time) error {
	tag, err := tx.Exec(ctx, `INSERT INTO property_operations.property_workspace_grants(property_id,workspace_id,authority_ref,state,expires_at)
		 VALUES($1,$2,$3,'ACTIVE',$4) ON CONFLICT(property_id,workspace_id) DO NOTHING`, id, workspace, c.Verification, expires)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return refreshPropertyGrant(ctx, tx, session, id, workspace, c, expires)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO property_operations.property_grant_sources
		 (property_id,workspace_id,origin,source_property_id,source_account_id,source_organisation_id,verification_id)
		 VALUES($1,$2,$3,$4,$5,$6,$7)`, id, workspace, c.Origin, c.SourceProperty, c.SourceAccount, optionalID(c.Organization), c.Verification); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.audit_events
		 (audit_id,occurred_at,service,action,actor_type,actor_domain,actor_id,target_type,target_id,result,metadata)
		 VALUES($1,statement_timestamp(),'property-operations-service','ORIGIN_PROPERTY_ADOPTED',
		  'USER','property-operations',$2,'property',$3,'SUCCESS',jsonb_build_object('origin',$4::text,'verification_id',$5::uuid,'workspace_id',$6::uuid))`,
		ids.New(), session.AccountID, id, c.Origin, c.Verification, workspace)
	return err
}
