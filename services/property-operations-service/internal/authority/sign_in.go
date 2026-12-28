package authority

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/jackc/pgx/v5"
)

// SetupLifetime bounds how long a person may take to finish account set-up
// before signing in again.
const SetupLifetime = 30 * time.Minute

// Setup is an origin session whose password was proven but which does not yet
// meet the conditions of a canonical session.
type Setup struct {
	ID, AccountID, SessionID ids.ID
	Origin                   Origin
	ExpiresAt                time.Time
}

// Proof lets a finished set-up open the canonical session. The exchange still
// demands a live origin session with a recent second factor.
func (p Setup) Proof() OriginProof {
	return OriginProof{Origin: p.Origin, AccountID: p.AccountID, SessionID: p.SessionID, TokenID: p.ID, ExpiresAt: p.ExpiresAt, Managed: true}
}

func (s *Store) OpenSetup(ctx context.Context, proof OriginProof) (Setup, string, error) {
	out := Setup{ID: ids.New(), Origin: proof.Origin, AccountID: proof.AccountID, SessionID: proof.SessionID}
	if !proof.valid() {
		return out, "", ErrUnavailable
	}
	raw, hash := sessions.NewRawToken()
	err := s.pool.QueryRow(ctx, `INSERT INTO property_operations.sign_in_setups
 (id,token_hash,origin,source_account_id,source_session_id,expires_at)
 VALUES($1,$2,$3,$4,$5,statement_timestamp()+$6::interval) RETURNING expires_at`,
		out.ID, hash, out.Origin, out.AccountID, out.SessionID, SetupLifetime).Scan(&out.ExpiresAt)
	return out, raw, err
}

func (s *Store) Setup(ctx context.Context, raw string) (Setup, error) {
	var out Setup
	if raw == "" || len(raw) > 128 {
		return out, ErrUnavailable
	}
	err := s.pool.QueryRow(ctx, `SELECT id,origin,source_account_id,source_session_id,expires_at FROM property_operations.sign_in_setups
 WHERE token_hash=$1 AND closed_at IS NULL AND expires_at>statement_timestamp()`, sessions.HashToken(raw)).
		Scan(&out.ID, &out.Origin, &out.AccountID, &out.SessionID, &out.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrUnavailable
	}
	return out, err
}

func (s *Store) CloseSetup(ctx context.Context, id ids.ID) error {
	_, err := s.pool.Exec(ctx, `UPDATE property_operations.sign_in_setups SET closed_at=statement_timestamp() WHERE id=$1 AND closed_at IS NULL`, id)
	return err
}

// Steps before a canonical session, in the order a person takes them.
const (
	StepEmail   = "EMAIL_VERIFICATION" // verify the account's email address
	StepMFA     = "MFA_ENROLMENT"      // enrol a second factor
	StepSignIn  = "SIGN_IN"            // sign in again using the second factor
	StepAccount = "CANONICAL_ACCOUNT"  // agree to create the canonical account
)

// SignInSteps reports what still separates an origin session from a canonical
// one. A suspended or quarantined identity is unavailable, not incomplete.
func (s *Store) SignInSteps(ctx context.Context, proof OriginProof) ([]string, error) {
	query := `SELECT a.email_verified_at IS NOT NULL,a.mfa_enabled,s.mfa_method IS NOT NULL
 FROM po_owner.auth_sessions s JOIN po_owner.owner_accounts a ON a.account_id=s.account_id
 WHERE s.id=$1 AND s.account_id=$2 AND s.revoked_at IS NULL AND s.expires_at>statement_timestamp()
 AND a.status IN ('PENDING_VERIFICATION','ACTIVE')`
	if proof.Origin == Business {
		query = `SELECT true,EXISTS(SELECT FROM po_business.business_mfa_methods m WHERE m.account_id=a.id AND m.status='ACTIVE'),s.mfa_at IS NOT NULL
 FROM po_business.business_sessions s JOIN po_business.business_accounts a ON a.id=s.account_id
 WHERE s.id=$1 AND s.account_id=$2 AND s.revoked_at IS NULL AND s.expires_at>statement_timestamp() AND a.status='ACTIVE'`
	}
	var email, enrolled, used bool
	err := s.pool.QueryRow(ctx, query, proof.SessionID, proof.AccountID).Scan(&email, &enrolled, &used)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	var steps []string
	if !email {
		steps = append(steps, StepEmail)
	}
	if !enrolled {
		steps = append(steps, StepMFA)
	}
	if !used {
		steps = append(steps, StepSignIn)
	}
	var state string
	var active bool
	err = s.pool.QueryRow(ctx, `SELECT l.state,coalesce(a.state='ACTIVE',true) FROM property_operations.account_origins l
 LEFT JOIN property_operations.accounts a ON a.id=l.account_id WHERE l.origin=$1 AND l.source_account_id=$2`, proof.Origin, proof.AccountID).Scan(&state, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		state, active, err = "UNLINKED", true, nil
	}
	if err != nil {
		return nil, err
	}
	if !active || state == "QUARANTINED" {
		return nil, ErrUnavailable
	}
	if state == "UNLINKED" {
		steps = append(steps, StepAccount)
	}
	return steps, nil
}

// ManagedSession is a source session the server opened for one canonical
// session. Organization is zero for the personal identity.
type ManagedSession struct {
	Origin                             Origin
	AccountID, SessionID, Organization ids.ID
}

// Missing lists the identities and companies this canonical session could
// also cover: the companies its linked Business account actively belongs to,
// and an Owner account the person linked with both identities verified.
type Missing struct {
	Origin        Origin
	AccountID     ids.ID
	Organizations []ids.ID
	// SameIdentity is true when the person signed in with this very identity.
	SameIdentity bool
	SecondFactor time.Time
	Method       string
	ExpiresAt    time.Time
}

func (s *Store) MissingSessions(ctx context.Context, session Session) ([]Missing, error) {
	rows, err := s.pool.Query(ctx, `
 WITH current AS (
   SELECT s.id,s.account_id,s.source_origin,s.source_account_id,s.source_session_id,s.expires_at FROM property_operations.sessions s
   WHERE s.account_id=$1 AND s.id=$2 AND EXISTS (`+liveSession+`)
 ), covered AS (`+boundOrigins+`), factor AS (
   SELECT CASE WHEN o.step_up_method IN ('TOTP','RECOVERY_CODE','SMS','EMAIL') THEN greatest(o.authenticated_at,o.step_up_at) ELSE o.authenticated_at END AS at,
     coalesce(o.mfa_method,'TOTP') AS method
   FROM current c JOIN po_owner.auth_sessions o ON c.source_origin='OWNER' AND o.id=c.source_session_id
   UNION ALL
   SELECT b.mfa_at,coalesce((SELECT m.kind FROM po_business.business_mfa_methods m WHERE m.account_id=b.account_id AND m.status='ACTIVE' LIMIT 1),'TOTP')
   FROM current c JOIN po_business.business_sessions b ON c.source_origin='BUSINESS' AND b.id=c.source_session_id AND b.mfa_at IS NOT NULL
 ), companies AS (
   SELECT l.source_account_id AS account,m.organisation_id AS organisation,m.effective_at FROM current c
   JOIN property_operations.account_origins l ON l.account_id=c.account_id AND l.origin='BUSINESS' AND l.state='LINKED'
   JOIN po_business.business_accounts a ON a.id=l.source_account_id AND a.status='ACTIVE'
   JOIN po_business.staff_memberships m ON m.account_id=a.id AND m.status='ACTIVE' AND m.effective_at<=statement_timestamp()
     AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
   JOIN po_business.organisations o ON o.id=m.organisation_id AND o.state<>'CLOSED'
   WHERE NOT EXISTS (SELECT FROM covered v WHERE v.origin='BUSINESS' AND v.source_workspace_id=m.organisation_id)
   ORDER BY m.effective_at,m.organisation_id LIMIT 25
 )
 SELECT 'BUSINESS',x.account,array_agg(x.organisation ORDER BY x.effective_at,x.organisation),c.source_origin='BUSINESS',f.at,f.method,c.expires_at
   FROM companies x CROSS JOIN current c CROSS JOIN factor f GROUP BY x.account,c.source_origin,f.at,f.method,c.expires_at
 UNION ALL
 SELECT 'OWNER',l.source_account_id,'{}'::uuid[],false,f.at,f.method,c.expires_at FROM current c CROSS JOIN factor f
   JOIN property_operations.account_origins l ON l.account_id=c.account_id AND l.origin='OWNER' AND l.state='LINKED'
   JOIN po_owner.owner_accounts a ON a.account_id=l.source_account_id AND a.status='ACTIVE' AND a.mfa_enabled AND a.email_verified_at IS NOT NULL
   WHERE NOT EXISTS (SELECT FROM covered v WHERE v.origin='OWNER')`, session.AccountID, session.SessionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Missing])
}

// A session that ended still covers its scope: only the person's own
// credentials may replace one that was revoked.
const boundOrigins = `
   SELECT source_origin AS origin,source_account_id,source_session_id,source_workspace_id FROM property_operations.sessions WHERE id=$2 AND account_id=$1
   UNION ALL
   SELECT origin,source_account_id,source_session_id,source_workspace_id FROM property_operations.origin_session_bindings WHERE session_id=$2`

const coveredOrigins = `
 SELECT b.* FROM (` + boundOrigins + `) b WHERE property_operations.source_session_expiry(b.origin,b.source_account_id,b.source_session_id,b.source_workspace_id,false)>statement_timestamp()`

// BindManaged attaches sessions the origins just opened. The alias must still
// be linked to this account and the scope still uncovered.
func (s *Store) BindManaged(ctx context.Context, session Session, opened []ManagedSession) error {
	return database.WithTx(ctx, s.pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var live bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(`+liveSession+`) FROM property_operations.sessions WHERE id=$2 FOR UPDATE`, session.AccountID, session.SessionID).Scan(&live)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !live {
			return ErrUnavailable
		}
		if err != nil {
			return err
		}
		for _, o := range opened {
			tag, err := tx.Exec(ctx, `
 WITH covered AS (`+boundOrigins+`)
 INSERT INTO property_operations.origin_session_bindings(session_id,origin,source_account_id,source_session_id,source_workspace_id,managed)
 SELECT $2,l.origin,l.source_account_id,$5,$6,true FROM property_operations.account_origins l
 WHERE l.origin=$3 AND l.source_account_id=$4 AND l.account_id=$1 AND l.state='LINKED'
  AND NOT EXISTS (SELECT FROM covered v WHERE v.origin=$3 AND v.source_workspace_id IS NOT DISTINCT FROM $6::uuid)`,
				session.AccountID, session.SessionID, o.Origin, o.AccountID, o.SessionID, optionalID(o.Organization))
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrUnavailable
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO public.audit_events
  (audit_id,occurred_at,service,action,actor_type,actor_domain,actor_id,target_type,target_id,result,metadata)
  VALUES($1,statement_timestamp(),'property-operations-service','MANAGED_SESSIONS_OPENED','USER','property-operations',$2,'session',$3,'SUCCESS',
   jsonb_build_object('sessions',$4::int))`, ids.New(), session.AccountID, session.SessionID, len(opened))
		return err
	})
}

// ManagedSessions lists the source sessions that must end with this one.
func (s *Store) ManagedSessions(ctx context.Context, session Session) ([]ManagedSession, error) {
	rows, err := s.pool.Query(ctx, `
 SELECT source_origin,source_account_id,source_session_id,source_workspace_id FROM property_operations.sessions WHERE id=$2 AND account_id=$1 AND managed
 UNION ALL
 SELECT b.origin,b.source_account_id,b.source_session_id,b.source_workspace_id FROM property_operations.origin_session_bindings b
 JOIN property_operations.sessions s ON s.id=b.session_id WHERE b.session_id=$2 AND s.account_id=$1 AND b.managed`, session.AccountID, session.SessionID)
	if err != nil {
		return nil, err
	}
	return managedSessions(rows)
}

func managedSessions(rows pgx.Rows) ([]ManagedSession, error) {
	type row struct {
		Origin       Origin
		Account      ids.ID
		Session      ids.ID
		Organization *ids.ID
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	out := make([]ManagedSession, 0, len(found))
	for _, f := range found {
		m := ManagedSession{Origin: f.Origin, AccountID: f.Account, SessionID: f.Session}
		if f.Organization != nil {
			m.Organization = *f.Organization
		}
		out = append(out, m)
	}
	return out, err
}

// PrimaryScope names the identity the person signed in with.
func (s *Store) PrimaryScope(ctx context.Context, session Session) (Origin, OriginScope, error) {
	var origin Origin
	var scope OriginScope
	err := s.pool.QueryRow(ctx, `SELECT source_origin,source_account_id,source_session_id,source_workspace_id FROM property_operations.sessions s
 WHERE id=$2 AND account_id=$1 AND source_origin IS NOT NULL AND EXISTS (`+liveSession+`)`, session.AccountID, session.SessionID).
		Scan(&origin, &scope.AccountID, &scope.SessionID, &scope.OrganizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrUnavailable
	}
	return origin, scope, err
}

// IdentityScope finds a live session of the person's identity at one origin,
// preferring the one that is not for a company.
func (s *Store) IdentityScope(ctx context.Context, session Session, origin Origin) (OriginScope, error) {
	var scope OriginScope
	err := s.pool.QueryRow(ctx, `WITH covered AS (`+coveredOrigins+`)
 SELECT v.source_account_id,v.source_session_id,v.source_workspace_id FROM covered v
 JOIN property_operations.account_origins l ON l.origin=v.origin AND l.source_account_id=v.source_account_id AND l.account_id=$1 AND l.state='LINKED'
 WHERE v.origin=$3 AND EXISTS (`+liveSession+`) ORDER BY v.source_workspace_id NULLS FIRST LIMIT 1`, session.AccountID, session.SessionID, origin).
		Scan(&scope.AccountID, &scope.SessionID, &scope.OrganizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrUnavailable
	}
	return scope, err
}
