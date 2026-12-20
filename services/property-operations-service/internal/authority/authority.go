// Package authority provides live reads of canonical Property Operations scope.
package authority

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrUnavailable is returned for missing, revoked or inaccessible authority.
var ErrUnavailable = errors.New("the requested authority is unavailable")

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Session binds a signed actor to the current canonical session and account.
type Session struct {
	AccountID ids.ID
	SessionID ids.ID
}

type Workspace struct {
	ID      ids.ID `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Role    string `json:"role"`
	Version int64  `json:"membership_version"`
}

type Property struct {
	ID      ids.ID `json:"id"`
	State   string `json:"state"`
	Version int64  `json:"version"`
}

// sourceAuthority is shared by authorization reads and refresh rotation.
const sourceAuthority = `s.source_origin IS NULL OR (
 EXISTS (SELECT FROM property_operations.account_origins l WHERE l.origin=s.source_origin
     AND l.source_account_id=s.source_account_id AND l.account_id=s.account_id AND l.state='LINKED')
 AND property_operations.source_session_expiry(
     s.source_origin,s.source_account_id,s.source_session_id,s.source_workspace_id,false)>statement_timestamp())
`

const liveSession = `
 SELECT 1 FROM property_operations.accounts a JOIN property_operations.sessions s ON s.account_id=a.id
 WHERE a.id=$1 AND s.id=$2 AND a.state='ACTIVE' AND s.revoked_at IS NULL
 AND s.expires_at>statement_timestamp() AND (` + sourceAuthority + `)`

// SessionActive rechecks global account and session restrictions before a request.
func (s *Store) SessionActive(ctx context.Context, session Session) error {
	if session.AccountID.ValidateV7() != nil || session.SessionID.ValidateV7() != nil {
		return ErrUnavailable
	}
	var active bool
	err := s.pool.QueryRow(ctx, "SELECT EXISTS("+liveSession+")", session.AccountID, session.SessionID).Scan(&active)
	if err == nil && !active {
		return ErrUnavailable
	}
	return err
}

// A verified membership is usable only with a live primary or attached
// origin session for the same account and organisation.
const workspaceSessionBinding = `
 SELECT 1 FROM (
   SELECT source_origin AS origin,source_account_id,source_session_id,source_workspace_id
   FROM property_operations.sessions WHERE id=$2 AND account_id=$1
   UNION ALL
   SELECT origin,source_account_id,source_session_id,source_workspace_id
   FROM property_operations.origin_session_bindings WHERE session_id=$2
 ) b
 WHERE b.origin=m.source_origin AND b.source_account_id=m.source_account_id
 AND b.source_workspace_id IS NOT DISTINCT FROM m.source_organisation_id
 AND property_operations.source_session_expiry(
     b.origin,b.source_account_id,b.source_session_id,b.source_workspace_id,false)>statement_timestamp()
`

const permittedWorkspaces = `
 SELECT w.id,w.name,w.kind,m.role,m.version FROM property_operations.memberships m
 JOIN property_operations.workspaces w ON w.id=m.workspace_id
 JOIN property_operations.legal_parties p ON p.id=w.party_id
 WHERE m.account_id=$1 AND m.state='ACTIVE' AND w.state='ACTIVE' AND p.state='VERIFIED'
 AND (m.expires_at IS NULL OR m.expires_at>statement_timestamp())
 AND (p.verification_expires_at IS NULL OR p.verification_expires_at>statement_timestamp())
 AND (m.source_origin IS NULL OR (
     EXISTS (SELECT FROM property_operations.account_origins a WHERE a.origin=m.source_origin
         AND a.source_account_id=m.source_account_id AND a.account_id=m.account_id AND a.state='LINKED')
     AND property_operations.live_workspace_source(m.source_origin,m.source_account_id,m.source_organisation_id,
         m.source_membership_id,m.role,p.verification_ref)
     AND EXISTS (` + workspaceSessionBinding + `)))
 AND EXISTS (` + liveSession + `)`

func (s *Store) Workspaces(ctx context.Context, session Session, after ids.ID) ([]Workspace, error) {
	var cursor any
	if !after.IsZero() {
		if after.ValidateV7() != nil {
			return nil, ErrUnavailable
		}
		cursor = after
	}
	rows, err := s.pool.Query(ctx, permittedWorkspaces+` AND ($3::uuid IS NULL OR w.id>$3) ORDER BY w.id LIMIT 51`, session.AccountID, session.SessionID, cursor)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Workspace])
}

// Workspace checks the current membership and legal party in the same statement.
func (s *Store) Workspace(ctx context.Context, session Session, workspace ids.ID) (Workspace, error) {
	return workspaceForSession(ctx, s.pool, session, workspace)
}

func workspaceForSession(ctx context.Context, q rowQuery, session Session, workspace ids.ID) (Workspace, error) {
	var w Workspace
	if workspace.ValidateV7() != nil {
		return w, ErrUnavailable
	}
	err := q.QueryRow(ctx, permittedWorkspaces+` AND w.id=$3`, session.AccountID, session.SessionID, workspace).Scan(&w.ID, &w.Name, &w.Kind, &w.Role, &w.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, ErrUnavailable
	}
	return w, err
}

// Property reads one canonical property through an active workspace and
// an explicit grant. The property ID conveys no authority by itself.
func (s *Store) Property(ctx context.Context, session Session, workspace, property ids.ID) (Property, error) {
	return propertyForSession(ctx, s.pool, session, workspace, property)
}

func propertyForSession(ctx context.Context, q rowQuery, session Session, workspace, property ids.ID) (Property, error) {
	var result Property
	if workspace.ValidateV7() != nil || property.ValidateV7() != nil {
		return result, ErrUnavailable
	}
	err := q.QueryRow(ctx, `
 SELECT p.id,p.state,p.version FROM property_operations.properties p
 JOIN property_operations.property_workspace_grants g ON g.property_id=p.id
 WHERE p.id=$4 AND p.state IN ('DRAFT','VERIFIED') AND g.workspace_id=$3
 AND `+livePropertyGrant+`
 AND EXISTS (`+permittedWorkspaces+` AND w.id=$3)`, session.AccountID, session.SessionID, workspace, property).Scan(&result.ID, &result.State, &result.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Property{}, ErrUnavailable
	}
	return result, err
}

type Account struct {
	ID      ids.ID   `json:"id"`
	State   string   `json:"state"`
	Version int64    `json:"version"`
	Origins []string `json:"origins"`
}

func (s *Store) Account(ctx context.Context, session Session) (Account, error) {
	var out Account
	err := s.pool.QueryRow(ctx, `SELECT a.id,a.state,a.version,
	 ARRAY(SELECT l.origin FROM property_operations.account_origins l WHERE l.account_id=a.id AND l.state='LINKED' ORDER BY l.origin)
	 FROM property_operations.accounts a WHERE a.id=$1 AND EXISTS (`+liveSession+`)`, session.AccountID, session.SessionID).
		Scan(&out.ID, &out.State, &out.Version, &out.Origins)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrUnavailable
	}
	return out, err
}
