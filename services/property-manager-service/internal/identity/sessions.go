package identity

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// Tokens is the sign-in and refresh response.
type Tokens struct {
	AccountID        ids.ID    `json:"account_id"`
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_token_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_token_expires_at"`
	SessionID        ids.ID    `json:"session_id"`
	TokenType        string    `json:"token_type"`
}

// Session is the authenticated session of a request.
type Session struct {
	ID        ids.ID
	AccountID ids.ID
	StepUpAt  *time.Time
}

type sessionKey struct{}

// SessionFrom returns the request's verified session.
func SessionFrom(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(sessionKey{}).(Session)
	return s, ok
}

var errSessionRevoked = apperrors.New(http.StatusUnauthorized, "SESSION_REVOKED", "The session has ended. Sign in again.")

// Authenticate requires this service's own access token on actor routes.
// The gateway verified it at the edge; here it is re-verified, bound to the
// gateway-asserted actor and checked against the live session and device,
// so a revoked session or device is denied immediately.
func (m *Module) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("Authorization")
		const prefix = "bearer "
		if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) || m.verifier == nil {
			httpx.WriteError(w, r, apperrors.AuthenticationRequired())
			return
		}
		p, err := m.verifier.Verify(r.Context(), strings.TrimSpace(raw[len(prefix):]))
		asserted, _ := requestcontext.ActorFrom(r.Context())
		if err != nil || p.Domain != platform.DomainPropertyManager || p.ActorID != asserted.ID || p.SessionID.IsZero() {
			httpx.WriteError(w, r, apperrors.InvalidToken())
			return
		}
		s := Session{ID: p.SessionID}
		var revoked, deviceRevoked, lastSeen *time.Time
		var expires time.Time
		err = m.rt.Pool.QueryRow(r.Context(), `SELECT s.account_id,s.expires_at,s.revoked_at,s.step_up_at,s.last_seen_at,d.revoked_at FROM auth_sessions s LEFT JOIN auth_devices d ON d.id=s.device_id WHERE s.id=$1`, s.ID).
			Scan(&s.AccountID, &expires, &revoked, &s.StepUpAt, &lastSeen, &deviceRevoked)
		now := m.rt.Now()
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (s.AccountID != p.ActorID || revoked != nil || deviceRevoked != nil || !now.Before(expires)) {
			httpx.WriteError(w, r, errSessionRevoked)
			return
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if lastSeen == nil || now.Sub(*lastSeen) > time.Minute {
			_, _ = m.rt.Pool.Exec(r.Context(), `UPDATE auth_sessions SET last_seen_at=$2 WHERE id=$1`, s.ID, now)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)))
	})
}

// RequireStepUp allows the handler only within StepUpTTL of a verified
// step-up on the current session.
func (m *Module) RequireStepUp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := m.stepUpCurrent(r.Context()); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Module) stepUpCurrent(ctx context.Context) error {
	s, ok := SessionFrom(ctx)
	if !ok || s.StepUpAt == nil || m.rt.Now().Sub(*s.StepUpAt) > m.policy.StepUpTTL {
		return apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm it is you: request and verify a step-up code, then retry.")
	}
	return nil
}

// startSession records the device (alerting on a new one) and opens a
// session for an ACTIVE account.
func (m *Module) startSession(ctx context.Context, accountID ids.ID, c client) (Tokens, error) {
	var deviceID ids.ID
	var fresh bool
	var email string
	err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO auth_devices(id,account_id,device_key_hash,name,platform,user_agent) VALUES($1,$2,$3,$4,$5,$6)
			ON CONFLICT (account_id,device_key_hash) DO UPDATE SET last_seen_at=now(), user_agent=EXCLUDED.user_agent,
			  name=CASE WHEN EXCLUDED.name<>'' THEN EXCLUDED.name ELSE auth_devices.name END, platform=CASE WHEN EXCLUDED.platform<>'' THEN EXCLUDED.platform ELSE auth_devices.platform END,
			  revoked_at=NULL
			RETURNING id, (xmax=0)`, ids.New(), accountID, c.DeviceKey, c.DeviceName, c.Platform, c.UserAgent).Scan(&deviceID, &fresh)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT email FROM domain_accounts WHERE id=$1`, accountID).Scan(&email); err != nil {
			return err
		}
		if fresh {
			return m.securityEvent(ctx, tx, accountID, "NEW_DEVICE", nil, &deviceID, c.IPHash, map[string]any{"platform": c.Platform})
		}
		return nil
	})
	if err != nil {
		return Tokens{}, err
	}
	issued, err := m.sessions.Start(ctx, accountID, sessions.Device{DeviceID: deviceID.String(), Name: c.DeviceName, Platform: c.Platform, UserAgent: c.UserAgent, IPAddress: c.IPHash})
	if err != nil {
		return Tokens{}, err
	}
	if err = m.securityEvent(ctx, m.rt.Pool, accountID, "SIGNED_IN", &issued.Session.ID, &deviceID, c.IPHash, nil); err != nil {
		return Tokens{}, err
	}
	if fresh {
		m.alert(accountID, email, "New sign-in to your CosmicForge property manager account", "pm-new-device:"+deviceID.String())
	}
	return m.tokens(accountID, issued)
}

func (m *Module) tokens(accountID ids.ID, issued sessions.Issued) (Tokens, error) {
	tok, claims, err := m.issuer.Issue(auth.IssueRequest{Subject: accountID, SessionID: issued.Session.ID})
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccountID: accountID, AccessToken: tok, AccessExpiresAt: claims.ExpiresAt.Time(), RefreshToken: issued.RawToken, RefreshExpiresAt: issued.TokenExpiresAt, SessionID: issued.Session.ID, TokenType: "Bearer"}, nil
}

// execer is a pool or a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (m *Module) securityEvent(ctx context.Context, q execer, account ids.ID, kind string, session, device *ids.ID, ipHash string, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	raw, _ := json.Marshal(meta)
	_, err := q.Exec(ctx, `INSERT INTO security_events(id,account_id,kind,session_id,device_id,ip_hash,metadata) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), account, kind, session, device, nullable(ipHash), raw)
	return err
}

// sessionStore implements sessions.Store over auth_sessions and
// auth_refresh_tokens, recording device and security events.
type sessionStore struct{ m *Module }

func (s *sessionStore) CreateSession(ctx context.Context, sess sessions.Session, t sessions.RefreshToken) error {
	device, _ := ids.Parse(sess.Device.DeviceID)
	var dev *ids.ID
	if !device.IsZero() {
		dev = &device
	}
	return database.WithTx(ctx, s.m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,user_agent,device_id,ip_hash,last_seen_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$3)`,
			sess.ID, sess.Subject, sess.CreatedAt, sess.ExpiresAt, sess.LastRefreshedAt, sess.Device.UserAgent, dev, nullable(sess.Device.IPAddress)); err != nil {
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
	var deviceRevoked *time.Time
	err := s.m.rt.Pool.QueryRow(ctx, `SELECT t.id,t.session_id,t.token_hash,t.issued_at,t.expires_at,t.consumed_at,t.replaced_by,s.id,s.account_id,s.created_at,s.expires_at,s.last_refreshed_at,s.revoked_at,s.revoke_reason,d.revoked_at
		FROM auth_refresh_tokens t JOIN auth_sessions s ON s.id=t.session_id LEFT JOIN auth_devices d ON d.id=s.device_id WHERE t.token_hash=$1`, hash).
		Scan(&t.ID, &t.SessionID, &t.Hash, &t.IssuedAt, &t.ExpiresAt, &t.ConsumedAt, &replaced, &sess.ID, &sess.Subject, &sess.CreatedAt, &sess.ExpiresAt, &sess.LastRefreshedAt, &sess.RevokedAt, &reason, &deviceRevoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, sess, sessions.ErrNotFound
	}
	if replaced != nil {
		t.ReplacedBy = *replaced
	}
	if reason != nil {
		sess.RevokeReason = *reason
	}
	if sess.RevokedAt == nil && deviceRevoked != nil {
		sess.RevokedAt = deviceRevoked // a revoked device ends its sessions
	}
	return t, sess, err
}

func (s *sessionStore) Rotate(ctx context.Context, oldID ids.ID, next sessions.RefreshToken, at time.Time) error {
	return database.WithTx(ctx, s.m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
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
		_, err = tx.Exec(ctx, `UPDATE auth_sessions SET last_refreshed_at=$2,last_seen_at=$2 WHERE id=$1`, next.SessionID, at)
		return err
	})
}

func (s *sessionStore) RevokeSession(ctx context.Context, id ids.ID, reason string, at time.Time) error {
	return database.WithTx(ctx, s.m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var account ids.ID
		err := tx.QueryRow(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE id=$1 AND revoked_at IS NULL RETURNING account_id`, id, at, reason).Scan(&account)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		kind := "SESSION_REVOKED"
		if reason == sessions.ReasonTokenReuse {
			kind = "TOKEN_REUSE_DETECTED"
		}
		return s.m.securityEvent(ctx, tx, account, kind, &id, nil, "", map[string]any{"reason": reason})
	})
}

func (s *sessionStore) RevokeSubject(ctx context.Context, subject ids.ID, reason string, at time.Time) error {
	return database.WithTx(ctx, s.m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE account_id=$1 AND revoked_at IS NULL`, subject, at, reason); err != nil {
			return err
		}
		return s.m.securityEvent(ctx, tx, subject, "ALL_SESSIONS_REVOKED", nil, nil, "", map[string]any{"reason": reason})
	})
}

// SessionView is one session in GET /sessions.
type SessionView struct {
	ID         ids.ID      `json:"id"`
	CreatedAt  time.Time   `json:"created_at"`
	LastSeenAt *time.Time  `json:"last_seen_at"`
	ExpiresAt  time.Time   `json:"expires_at"`
	Current    bool        `json:"current"`
	Device     *DeviceView `json:"device"`
}

// DeviceView is one device.
type DeviceView struct {
	Current     bool       `json:"current"`
	ID          ids.ID     `json:"id"`
	Name        string     `json:"name"`
	Platform    string     `json:"platform"`
	UserAgent   string     `json:"user_agent,omitempty"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

func (m *Module) listSessions(w http.ResponseWriter, r *http.Request) {
	cur, _ := SessionFrom(r.Context())
	limit, before, lastID, err := api.BeforePage(r.URL.Query(), 100)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT s.id,s.created_at,s.last_seen_at,s.expires_at,d.id,d.name,d.platform,d.first_seen_at,d.last_seen_at,(SELECT device_id FROM auth_sessions WHERE id=$2 AND account_id=$1)
		FROM auth_sessions s LEFT JOIN auth_devices d ON d.id=s.device_id
		WHERE s.account_id=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND (d.id IS NULL OR d.revoked_at IS NULL) AND ($3::timestamptz IS NULL OR (s.created_at,s.id)<($3,$4::uuid)) ORDER BY s.created_at DESC,s.id DESC LIMIT $5`, domainkit.ActorID(r.Context()), cur.ID, before, lastID, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []SessionView{}
	var next *string
	for rows.Next() {
		if len(out) == limit {
			item := out[len(out)-1]
			next = api.BeforeCursor(item.CreatedAt, item.ID)
			break
		}
		var v SessionView
		var did, currentDevice *ids.ID
		var name, plat *string
		var first, last *time.Time
		if err = rows.Scan(&v.ID, &v.CreatedAt, &v.LastSeenAt, &v.ExpiresAt, &did, &name, &plat, &first, &last, &currentDevice); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if did != nil {
			v.Device = &DeviceView{Current: currentDevice != nil && *did == *currentDevice, ID: *did, Name: *name, Platform: *plat, FirstSeenAt: *first, LastSeenAt: *last}
		}
		v.Current = v.ID == cur.ID
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (m *Module) revokeSession(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical identifier is required."))
		return
	}
	var owner ids.ID
	err = m.rt.Pool.QueryRow(r.Context(), `SELECT account_id FROM auth_sessions WHERE id=$1`, id).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && owner != domainkit.ActorID(r.Context()) {
		domainkit.Fail(w, r, apperrors.NotFound("SESSION_NOT_FOUND", "Session not found."))
		return
	}
	if err == nil {
		err = m.sessions.Revoke(r.Context(), id, "USER_REVOKED")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"session_id": id, "revoked": true})
}

func (m *Module) listDevices(w http.ResponseWriter, r *http.Request) {
	cur, _ := SessionFrom(r.Context())
	limit, before, lastID, err := api.BeforePage(r.URL.Query(), 100)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT id,name,platform,user_agent,first_seen_at,last_seen_at,revoked_at,EXISTS(SELECT FROM auth_sessions s WHERE s.id=$2 AND s.account_id=$1 AND s.device_id=d.id) FROM auth_devices d WHERE account_id=$1 AND ($3::timestamptz IS NULL OR (d.last_seen_at,d.id)<($3,$4::uuid)) ORDER BY d.last_seen_at DESC,id DESC LIMIT $5`, domainkit.ActorID(r.Context()), cur.ID, before, lastID, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []DeviceView{}
	var next *string
	for rows.Next() {
		if len(out) == limit {
			item := out[len(out)-1]
			next = api.BeforeCursor(item.LastSeenAt, item.ID)
			break
		}
		var d DeviceView
		if err = rows.Scan(&d.ID, &d.Name, &d.Platform, &d.UserAgent, &d.FirstSeenAt, &d.LastSeenAt, &d.RevokedAt, &d.Current); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, d)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (m *Module) revokeDevice(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical identifier is required."))
		return
	}
	actor := domainkit.ActorID(r.Context())
	err = database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE auth_devices SET revoked_at=coalesce(revoked_at,now()) WHERE id=$1 AND account_id=$2`, id, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperrors.NotFound("DEVICE_NOT_FOUND", "Device not found.")
		}
		if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=now(),revoke_reason='DEVICE_REVOKED' WHERE device_id=$1 AND revoked_at IS NULL`, id); err != nil {
			return err
		}
		return m.securityEvent(ctx, tx, actor, "DEVICE_REVOKED", nil, &id, "", nil)
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"device_id": id, "revoked": true})
}

// StepUp returns nil when the request's session has a step-up within
// StepUpTTL, and STEP_UP_REQUIRED otherwise (for other modules' sensitive
// actions).
func (m *Module) StepUp(ctx context.Context) error { return m.stepUpCurrent(ctx) }
