package domainkit

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// Accounts is the domain's own account authority (one per service, tables
// in that service's database). People sign in with one-time codes; it reuses
// the shared token issuer and refresh session manager.
type Accounts struct {
	rt       *Runtime
	issuer   *auth.Issuer
	sessions *sessions.Manager
	codeKey  []byte
	sending  sync.WaitGroup
	// Codes delivers sign-in codes; nil makes sign-in unavailable.
	Codes CodeSender
	// DefaultRoles are granted to self-registered accounts (empty for
	// domains whose roles must be granted, e.g. admin).
	DefaultRoles []string
	// SelfRegistration disables /auth/register when false.
	SelfRegistration bool
	// ExternalRoutes means the domain serves its own account routes
	// (register, sign-in, refresh, /me, logout); the shared routes are then not mounted. The zero value keeps the shared routes.
	ExternalRoutes bool
	// NoAdministration means platform administration decides about these
	// accounts elsewhere.
	NoAdministration bool
	// OwnEmail means the domain mounts /auth/otp/verify itself, handing codes
	// of the shared routes to SignIn, and has its own way to change an email
	// address; /auth/contact then confirms phone numbers only.
	OwnEmail bool
	// Created completes a new account in the transaction that opens it.
	Created func(ctx context.Context, tx pgx.Tx, account ids.ID, details map[string]string) error
	// WrongCode hears of a wrong code for an account.
	WrongCode func(ctx context.Context, account ids.ID)
}

// NewAccounts wires the account authority.
func NewAccounts(rt *Runtime) (*Accounts, error) {
	issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: string(rt.Cfg.Service), TTL: rt.Cfg.AccessTTL, Key: rt.Cfg.TokenKey, Now: rt.Now})
	if err != nil {
		return nil, err
	}
	a := &Accounts{rt: rt, issuer: issuer, SelfRegistration: true, Codes: codeSender(rt.Cfg), codeKey: codeKey(rt.Cfg)}
	a.sessions = sessions.NewManager(&sessionStore{rt: rt}, sessions.Config{MaxSessionLifetime: rt.Cfg.SessionTTL, Now: rt.Now})
	return a, nil
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Tokens is the login/refresh response.
type Tokens struct {
	AccountID        ids.ID    `json:"account_id"`
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_token_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_token_expires_at"`
	SessionID        ids.ID    `json:"session_id"`
	TokenType        string    `json:"token_type"`
}

func normalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	return s, err == nil && addr.Address == s && len(s) <= 254
}

// StartVerifiedSession issues the usual domain tokens after a caller has
// proved control of an active local identity.
func (a *Accounts) StartVerifiedSession(w http.ResponseWriter, r *http.Request, id ids.ID) {
	issued, err := a.sessions.Start(r.Context(), id, sessions.Device{UserAgent: truncate(r.UserAgent(), 300)})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.respondTokens(w, r, id, issued)
}

func (a *Accounts) refresh(w http.ResponseWriter, r *http.Request) {
	var in refreshRequest
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	issued, err := a.sessions.Refresh(r.Context(), in.RefreshToken)
	if err != nil {
		httpx.WriteError(w, r, apperrors.New(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "The refresh token is invalid, expired or already used."))
		return
	}
	var status string
	if err = a.rt.Pool.QueryRow(r.Context(), `SELECT status FROM domain_accounts WHERE id=$1`, issued.Session.Subject).Scan(&status); err != nil || status != "ACTIVE" {
		httpx.WriteError(w, r, apperrors.New(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "The account is not active."))
		return
	}
	a.respondTokens(w, r, issued.Session.Subject, issued)
}

func (a *Accounts) respondTokens(w http.ResponseWriter, r *http.Request, id ids.ID, issued sessions.Issued) {
	token, claims, err := a.issuer.Issue(auth.IssueRequest{Subject: id, SessionID: issued.Session.ID})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, Tokens{AccountID: id, AccessToken: token, AccessExpiresAt: claims.ExpiresAt.Time(), RefreshToken: issued.RawToken, RefreshExpiresAt: issued.TokenExpiresAt, SessionID: issued.Session.ID, TokenType: "Bearer"})
}

func (a *Accounts) me(w http.ResponseWriter, r *http.Request) {
	acc, _ := AccountFrom(r.Context())
	httpx.WriteData(w, http.StatusOK, acc)
}

func (a *Accounts) logout(w http.ResponseWriter, r *http.Request) {
	acc, _ := AccountFrom(r.Context())
	if err := a.sessions.RevokeAll(r.Context(), acc.ID, "LOGOUT"); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetStatus suspends or reactivates an account and revokes its sessions when
// suspended (used by domain administrators).
func (a *Accounts) SetStatus(ctx context.Context, tx pgx.Tx, id ids.ID, status string) error {
	if status != "ACTIVE" && status != "SUSPENDED" {
		return apperrors.InvalidRequest("Unsupported account status.")
	}
	// While platform administration holds the account, this decides only what
	// the account returns to.
	tag, err := tx.Exec(ctx, `UPDATE domain_accounts SET status=CASE WHEN held_status IS NULL THEN $2 ELSE status END,held_status=CASE WHEN held_status IS NULL THEN NULL ELSE $2 END,version=version+1,updated_at=now() WHERE id=$1`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found.")
	}
	if status == "SUSPENDED" {
		_, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=now(),revoke_reason='ACCOUNT_SUSPENDED' WHERE account_id=$1 AND revoked_at IS NULL`, id)
	}
	return err
}

// GrantRoles replaces an account's roles (caller authorizes).
func (a *Accounts) GrantRoles(ctx context.Context, tx pgx.Tx, id ids.ID, roles []string) error {
	tag, err := tx.Exec(ctx, `UPDATE domain_accounts SET roles=$2,version=version+1,updated_at=now() WHERE id=$1`, id, roles)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found.")
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// sessionStore implements sessions.Store over the service's own tables.
type sessionStore struct{ rt *Runtime }

func (s *sessionStore) CreateSession(ctx context.Context, sess sessions.Session, t sessions.RefreshToken) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,user_agent) VALUES($1,$2,$3,$4,$5,$6)`, sess.ID, sess.Subject, sess.CreatedAt, sess.ExpiresAt, sess.LastRefreshedAt, sess.Device.UserAgent); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO auth_refresh_tokens(id,session_id,token_hash,issued_at,expires_at) VALUES($1,$2,$3,$4,$5)`, t.ID, t.SessionID, t.Hash, t.IssuedAt, t.ExpiresAt)
		return err
	})
}

func (s *sessionStore) GetByTokenHash(ctx context.Context, hash string) (sessions.RefreshToken, sessions.Session, error) {
	var t sessions.RefreshToken
	var sess sessions.Session
	var replaced *ids.ID
	var reason *string
	err := s.rt.Pool.QueryRow(ctx, `SELECT t.id,t.session_id,t.token_hash,t.issued_at,t.expires_at,t.consumed_at,t.replaced_by,s.id,s.account_id,s.created_at,s.expires_at,s.last_refreshed_at,s.revoked_at,s.revoke_reason FROM auth_refresh_tokens t JOIN auth_sessions s ON s.id=t.session_id WHERE t.token_hash=$1`, hash).
		Scan(&t.ID, &t.SessionID, &t.Hash, &t.IssuedAt, &t.ExpiresAt, &t.ConsumedAt, &replaced, &sess.ID, &sess.Subject, &sess.CreatedAt, &sess.ExpiresAt, &sess.LastRefreshedAt, &sess.RevokedAt, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, sess, sessions.ErrNotFound
	}
	if replaced != nil {
		t.ReplacedBy = *replaced
	}
	if reason != nil {
		sess.RevokeReason = *reason
	}
	return t, sess, err
}

func (s *sessionStore) Rotate(ctx context.Context, oldID ids.ID, next sessions.RefreshToken, at time.Time) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE auth_refresh_tokens SET consumed_at=$2,replaced_by=$3 WHERE id=$1 AND consumed_at IS NULL`, oldID, at, next.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return sessions.ErrAlreadyConsumed
		}
		if _, err = tx.Exec(ctx, `INSERT INTO auth_refresh_tokens(id,session_id,token_hash,issued_at,expires_at) VALUES($1,$2,$3,$4,$5)`, next.ID, next.SessionID, next.Hash, next.IssuedAt, next.ExpiresAt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE auth_sessions SET last_refreshed_at=$2 WHERE id=$1`, next.SessionID, at)
		return err
	})
}

func (s *sessionStore) RevokeSession(ctx context.Context, id ids.ID, reason string, at time.Time) error {
	_, err := s.rt.Pool.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE id=$1 AND revoked_at IS NULL`, id, at, reason)
	return err
}

func (s *sessionStore) RevokeSubject(ctx context.Context, subject ids.ID, reason string, at time.Time) error {
	_, err := s.rt.Pool.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE account_id=$1 AND revoked_at IS NULL`, subject, at, reason)
	return err
}

// ActorID returns the delegated actor id (for audit and ownership checks).
func ActorID(ctx context.Context) ids.ID {
	a, _ := requestcontext.ActorFrom(ctx)
	return a.ID
}
