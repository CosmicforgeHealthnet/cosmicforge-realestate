package authority

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A re-import may replace a title case, or the representative of the same
// legal company. It cannot convert an independent grant into a source grant.
// A new case carries its own Verification deadline. Re-reading the same case
// can only shorten the deadline (PostgreSQL LEAST ignores an unbounded NULL).
func refreshPropertyGrant(ctx context.Context, tx pgx.Tx, session Session, id, workspace ids.ID, c PropertyCandidate, expires *time.Time) error {
	var previousCase, previousActor ids.ID
	var before, after *time.Time
	var valid bool
	err := tx.QueryRow(ctx, `
  SELECT e.verification_id,e.source_account_id,g.expires_at,
    CASE WHEN e.verification_id=$7 THEN least(g.expires_at,$8::timestamptz) ELSE $8 END,
    g.state='ACTIVE' AND g.authority_ref=e.verification_id
      AND e.origin=$3 AND e.source_property_id=$4
      AND e.source_organisation_id IS NOT DISTINCT FROM $5::uuid
      AND (e.source_account_id=$6 OR (e.origin='BUSINESS' AND EXISTS (
       SELECT FROM property_operations.memberships old
       WHERE old.workspace_id=g.workspace_id AND old.source_origin=e.origin
        AND old.source_organisation_id=e.source_organisation_id AND old.source_account_id=e.source_account_id)))
  FROM property_operations.property_workspace_grants g
  JOIN property_operations.property_grant_sources e USING(property_id,workspace_id)
  WHERE g.property_id=$1 AND g.workspace_id=$2 FOR UPDATE OF g,e`,
		id, workspace, c.Origin, c.SourceProperty, optionalID(c.Organization), c.SourceAccount, c.Verification, expires).
		Scan(&previousCase, &previousActor, &before, &after, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		// Leave the existing independent grant to the normal authority read.
		return nil
	}
	if err != nil {
		return err
	}
	if !valid {
		return ErrUnavailable
	}
	if c.Verification == previousCase && c.SourceAccount == previousActor &&
		((before == nil && after == nil) || (before != nil && after != nil && before.Equal(*after))) {
		return nil
	}

	if _, err = tx.Exec(ctx, `UPDATE property_operations.property_workspace_grants
  SET authority_ref=$3,expires_at=$4 WHERE property_id=$1 AND workspace_id=$2`,
		id, workspace, c.Verification, after); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.property_grant_sources
  SET verification_id=$3,source_account_id=$4 WHERE property_id=$1 AND workspace_id=$2`,
		id, workspace, c.Verification, c.SourceAccount); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.audit_events
  (audit_id,occurred_at,service,action,actor_type,actor_domain,actor_id,target_type,target_id,result,metadata)
  VALUES($1,statement_timestamp(),'property-operations-service','ORIGIN_PROPERTY_REFRESHED',
   'USER','property-operations',$2,'property',$3,'SUCCESS',
   jsonb_build_object('origin',$4::text,'workspace_id',$5::uuid,'source_property_id',$6::uuid,
    'previous_verification_id',$7::uuid,'verification_id',$8::uuid,
    'previous_source_account_id',$9::uuid,'source_account_id',$10::uuid,
    'previous_expires_at',$11::timestamptz,'expires_at',$12::timestamptz))`,
		ids.New(), session.AccountID, id, c.Origin, workspace, c.SourceProperty, previousCase, c.Verification,
		previousActor, c.SourceAccount, before, after)
	return err
}
