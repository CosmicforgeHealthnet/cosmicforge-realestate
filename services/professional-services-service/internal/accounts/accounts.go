// Package accounts is the canonical identity of Professional Services: one
// account and one sign-in per professional, with one-time codes to a
// confirmed email address or phone number, devices, sessions and a second factor. Workspaces never create
// another login.
package accounts

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

const (
	mfaLoginTTL   = 5 * time.Minute
	failWindow    = 15 * time.Minute
	failsPerKey   = 8
	requestsPerIP = 120
)

// Closer reports what still blocks closing an account or workspace.
type Closer func(c *core.C, workspaces []ids.ID) ([]string, error)

// Module is the account authority.
type Module struct {
	e        *core.Env
	issuer   *auth.Issuer
	codes    *domainkit.Accounts
	sessions *sessions.Manager
	sealer   *totp.Sealer
	codeKey  []byte
	role     string
	bg       sync.WaitGroup
	// Blockers are asked before an account closes.
	Blockers []Closer
	// Left closes what the person has open in a workspace of others.
	Left func(c *core.C, workspace, account ids.ID) error
}

// New wires the module. sealer may be nil: enrolling a second factor is then
// unavailable, and so is everything that requires one.
func New(e *core.Env, role string, sealer *totp.Sealer) (*Module, error) {
	cfg := e.RT.Cfg
	issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: string(cfg.Service), TTL: cfg.AccessTTL, Key: cfg.TokenKey, Now: e.RT.Now})
	if err != nil {
		return nil, err
	}
	m := &Module{e: e, issuer: issuer, codes: e.RT.Accounts, sealer: sealer, role: role,
		codeKey: []byte(security.HMACSHA256Hex(cfg.TokenKey.PrivateKey.Seed(), []byte("professional-services one-time codes v1")))}
	m.sessions = sessions.NewManager(&store{m}, sessions.Config{MaxSessionLifetime: cfg.SessionTTL, Now: e.RT.Now})
	m.codes.DefaultRoles, m.codes.Created = []string{role}, m.created
	m.codes.WrongCode = func(ctx context.Context, account ids.ID) {
		if err := m.event(ctx, e.RT.Pool, account, "SIGN_IN_FAILED", nil, client{}, nil); err != nil {
			e.RT.Log.Error("record wrong code", "error", err)
		}
	}
	return m, nil
}

// Close waits for background mail submissions.
func (m *Module) Close() { m.bg.Wait() }

type client struct{ ip, device, name, platform, agent string }

func (m *Module) pseudonym(kind, v string) string {
	return security.HMACSHA256Hex(m.codeKey, []byte(kind+"|"+v))[:32]
}

// client is informational request metadata; it never authorizes anything.
func (m *Module) client(r *http.Request) client {
	cut := func(s string, n int) string {
		s = strings.TrimSpace(s)
		if len(s) > n {
			s = s[:n]
		}
		return s
	}
	c := client{agent: cut(r.UserAgent(), 300), name: cut(r.Header.Get("X-Device-Name"), 120), platform: cut(strings.ToUpper(r.Header.Get("X-Device-Platform")), 16)}
	if ip, err := netip.ParseAddr(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])); err == nil {
		c.ip = m.pseudonym("ip", ip.String())
	}
	key := strings.TrimSpace(r.Header.Get("X-Device-ID"))
	if len(key) < 8 || len(key) > 128 {
		key = "ua:" + c.agent
	}
	c.device = m.pseudonym("device", key)
	return c
}

var (
	errCredentials = apperrors.New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "Start signing in again.")
	errCode        = apperrors.Unprocessable("INVALID_OR_EXPIRED_CODE", "The code is wrong, expired or already used.")
	errLimited     = apperrors.New(http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts. Try again later.")
	errSession     = apperrors.New(http.StatusUnauthorized, "SESSION_REVOKED", "The session has ended. Sign in again.")
	errMFA         = apperrors.Unavailable("Second-factor protection is not configured.")
)

// count records an attempt and reports how many happened inside window.
func (m *Module) count(ctx context.Context, kind, key string, window time.Duration, add bool) (int, error) {
	var n int
	err := m.e.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM auth_rate_events WHERE kind=$1 AND key_hash=$2 AND created_at>$3`, kind, key, m.e.Now().Add(-window)).Scan(&n)
	if err == nil && add {
		_, err = m.e.RT.Pool.Exec(ctx, `INSERT INTO auth_rate_events(id,kind,key_hash,created_at) VALUES($1,$2,$3,$4)`, ids.New(), kind, key, m.e.Now())
	}
	return n, err
}

// Limit counts one anonymous request of the caller's network.
func (m *Module) Limit(c *core.C, kind string) error {
	cl, err := m.limit(c, kind)
	if err == nil && cl.ip == "" { // an unknown network shares one allowance
		var n int
		if n, err = m.count(c, "ip:"+kind, "unknown", time.Hour, true); err == nil && n >= requestsPerIP {
			err = errLimited
		}
	}
	return err
}

func (m *Module) limit(c *core.C, kind string) (client, error) {
	cl := m.client(c.R)
	if cl.ip == "" {
		return cl, nil
	}
	n, err := m.count(c, "ip:"+kind, cl.ip, time.Hour, true)
	if err == nil && n >= requestsPerIP {
		err = errLimited
	}
	return cl, err
}

func (m *Module) event(ctx context.Context, q core.Querier, account ids.ID, kind string, session *ids.ID, cl client, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	_, err := q.Exec(ctx, `INSERT INTO account_security_events(id,account_id,kind,session_id,ip_hash,metadata) VALUES($1,$2,$3,$4,nullif($5,''),$6)`, ids.New(), account, kind, session, cl.ip, meta)
	return err
}

func (m *Module) hashCode(purpose string, id ids.ID, code string) string {
	return security.HMACSHA256Hex(m.codeKey, []byte(purpose+"|"+id.String()+"|"+code))
}

func (m *Module) background(fn func(context.Context)) {
	m.bg.Add(1)
	go func() {
		defer m.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fn(ctx)
	}()
}

func (m *Module) alert(account ids.ID, email, event, key string) {
	m.background(func(ctx context.Context) {
		if _, err := m.e.Send(ctx, core.Message{Domain: platform.DomainProfessionalServices, Recipient: account, Template: "account.security_alert", Channels: []string{"EMAIL"}, Variables: map[string]string{"event": event}, Email: email, Key: key}); err != nil {
			m.e.RT.Log.Warn("security alert not accepted", "key", key, "error", err)
		}
	})
}

// Sweep prunes counters.
func (m *Module) Sweep(ctx context.Context) error {
	_, err := m.e.RT.Pool.Exec(ctx, `DELETE FROM auth_rate_events WHERE created_at<now()-interval '1 day'`)
	return err
}

// Guard denies every actor route, old and new, once the session or its
// device is revoked. The access token alone is not enough.
func (m *Module) Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := serviceauth.PrincipalFrom(r.Context())
		if s := p.Delegation.ActorSessionID; !s.IsZero() {
			var live bool
			err := m.e.RT.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM auth_sessions s LEFT JOIN auth_devices d ON d.id=s.device_id WHERE s.id=$1 AND s.account_id=$2 AND s.revoked_at IS NULL AND s.expires_at>$3 AND d.revoked_at IS NULL)`, s, p.Delegation.ActorID, m.e.Now()).Scan(&live)
			if err == nil && !live {
				err = errSession
			}
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// store implements sessions.Store over this service's tables.
type store struct{ m *Module }

func (s *store) CreateSession(ctx context.Context, sess sessions.Session, t sessions.RefreshToken) error {
	device, _ := ids.Parse(sess.Device.DeviceID)
	return database.WithTx(ctx, s.m.e.RT.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,user_agent,device_id,ip_hash,workspace_id) SELECT $1,$2,$3,$4,$5,$6,$7,nullif($8,''),w.id FROM workspaces w WHERE w.account_id=$2`, sess.ID, sess.Subject, sess.CreatedAt, sess.ExpiresAt, sess.LastRefreshedAt, sess.Device.UserAgent, device, sess.Device.IPAddress); err != nil {
			return err
		}
		return insertToken(ctx, tx, t)
	})
}

func insertToken(ctx context.Context, tx pgx.Tx, t sessions.RefreshToken) error {
	_, err := tx.Exec(ctx, `INSERT INTO auth_refresh_tokens(id,session_id,token_hash,issued_at,expires_at) VALUES($1,$2,$3,$4,$5)`, t.ID, t.SessionID, t.Hash, t.IssuedAt, t.ExpiresAt)
	return err
}

func (s *store) GetByTokenHash(ctx context.Context, hash string) (sessions.RefreshToken, sessions.Session, error) {
	var t sessions.RefreshToken
	var sess sessions.Session
	var reason string
	err := s.m.e.RT.Pool.QueryRow(ctx, `SELECT t.id,t.session_id,t.token_hash,t.issued_at,t.expires_at,t.consumed_at,s.id,s.account_id,s.created_at,s.expires_at,s.last_refreshed_at,coalesce(s.revoked_at,d.revoked_at),coalesce(s.revoke_reason,'')
		FROM auth_refresh_tokens t JOIN auth_sessions s ON s.id=t.session_id LEFT JOIN auth_devices d ON d.id=s.device_id WHERE t.token_hash=$1`, hash).
		Scan(&t.ID, &t.SessionID, &t.Hash, &t.IssuedAt, &t.ExpiresAt, &t.ConsumedAt, &sess.ID, &sess.Subject, &sess.CreatedAt, &sess.ExpiresAt, &sess.LastRefreshedAt, &sess.RevokedAt, &reason)
	sess.RevokeReason = reason
	if errors.Is(err, pgx.ErrNoRows) {
		err = sessions.ErrNotFound
	}
	return t, sess, err
}

func (s *store) Rotate(ctx context.Context, old ids.ID, next sessions.RefreshToken, at time.Time) error {
	return database.WithTx(ctx, s.m.e.RT.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE auth_refresh_tokens SET consumed_at=$2,replaced_by=$3 WHERE id=$1 AND consumed_at IS NULL`, old, at, next.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return sessions.ErrAlreadyConsumed
		}
		if err = insertToken(ctx, tx, next); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE auth_sessions SET last_refreshed_at=$2 WHERE id=$1`, next.SessionID, at)
		return err
	})
}

func (s *store) RevokeSession(ctx context.Context, id ids.ID, reason string, at time.Time) error {
	_, err := s.m.e.RT.Pool.Exec(ctx, `WITH r AS (UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE id=$1 AND revoked_at IS NULL RETURNING id,account_id)
		INSERT INTO account_security_events(id,account_id,kind,session_id,metadata) SELECT $4,account_id,'SESSION_REVOKED',id,jsonb_build_object('reason',$3::text) FROM r`, id, at, reason, ids.New())
	return err
}

func (s *store) RevokeSubject(ctx context.Context, subject ids.ID, reason string, at time.Time) error {
	_, err := s.m.e.RT.Pool.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$2,revoke_reason=$3 WHERE account_id=$1 AND revoked_at IS NULL`, subject, at, reason)
	return err
}
