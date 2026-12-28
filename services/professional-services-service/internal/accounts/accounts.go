// Package accounts is the canonical identity of Professional Services: one
// account and one sign-in per professional, confirmed by email, with
// recovery, devices, sessions and a second factor. Workspaces never create
// another login.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"crypto/rand"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/passwords"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

const (
	codeTTL        = 15 * time.Minute
	resendCooldown = 45 * time.Second
	sendsPerHour   = 6
	mfaLoginTTL    = 5 * time.Minute
	failWindow     = 15 * time.Minute
	failsPerEmail  = 8
	requestsPerIP  = 120
)

// Closer reports what still blocks closing an account or workspace.
type Closer func(c *core.C, workspaces []ids.ID) ([]string, error)

// Module is the account authority.
type Module struct {
	e        *core.Env
	issuer   *auth.Issuer
	hasher   *passwords.Hasher
	sessions *sessions.Manager
	sealer   *totp.Sealer
	codeKey  []byte
	dummy    string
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
	params := passwords.DefaultParams
	if cfg.Environment == "test" {
		params.MemoryKiB, params.Iterations = 8*1024, 1
	}
	hasher, err := passwords.NewHasher(params, 4)
	if err != nil {
		return nil, err
	}
	dummy, err := hasher.Hash(context.Background(), "dummy-password-for-timing-only")
	if err != nil {
		return nil, err
	}
	m := &Module{e: e, issuer: issuer, hasher: hasher, sealer: sealer, dummy: dummy, role: role,
		codeKey: []byte(security.HMACSHA256Hex(cfg.TokenKey.PrivateKey.Seed(), []byte("professional-services one-time codes v1")))}
	m.sessions = sessions.NewManager(&store{m}, sessions.Config{MaxSessionLifetime: cfg.SessionTTL, Now: e.RT.Now})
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
	errCredentials = apperrors.New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid email or password.")
	errCode        = apperrors.Unprocessable("INVALID_OR_EXPIRED_CODE", "The code is wrong, expired or already used.")
	errLimited     = apperrors.New(http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts. Try again later.")
	errSession     = apperrors.New(http.StatusUnauthorized, "SESSION_REVOKED", "The session has ended. Sign in again.")
	errMFA         = apperrors.Unavailable("Second-factor protection is not configured.")
)

func normal(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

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

func numericCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func (m *Module) hashCode(purpose string, id ids.ID, code string) string {
	return security.HMACSHA256Hex(m.codeKey, []byte(purpose+"|"+id.String()+"|"+code))
}

// issue writes a challenge inside tx. Inside the cooldown or above the hourly
// limit it silently sends nothing: the caller's answer is the same.
func (m *Module) issue(ctx context.Context, tx pgx.Tx, account ids.ID, purpose, email string, session *ids.ID) (func(), error) {
	now := m.e.Now()
	var recent int
	var last *time.Time
	if err := tx.QueryRow(ctx, `SELECT count(*),max(created_at) FROM auth_challenges WHERE account_id=$1 AND purpose=$2 AND created_at>$3`, account, purpose, now.Add(-time.Hour)).Scan(&recent, &last); err != nil {
		return nil, err
	}
	if recent >= sendsPerHour || last != nil && now.Sub(*last) < resendCooldown {
		return func() {}, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE auth_challenges SET superseded_at=$3 WHERE account_id=$1 AND purpose=$2 AND consumed_at IS NULL AND superseded_at IS NULL`, account, purpose, now); err != nil {
		return nil, err
	}
	id, code := ids.New(), numericCode()
	_, err := tx.Exec(ctx, `INSERT INTO auth_challenges(id,account_id,purpose,email,code_hash,session_id,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, account, purpose, email, m.hashCode(purpose, id, code), session, now, now.Add(codeTTL))
	return func() { m.background(func(ctx context.Context) { m.sendCode(ctx, id, account, email, code) }) }, err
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

func (m *Module) sendCode(ctx context.Context, id, account ids.ID, email, code string) {
	_, err := m.e.Send(ctx, core.Message{Domain: platform.DomainProfessionalServices, Recipient: account, Template: "account.verification_code", Channels: []string{"EMAIL"}, Variables: map[string]string{"code": code}, Email: email, Key: "ps-code:" + id.String() + ":" + m.pseudonym("code", code)[:8]})
	state := "ACCEPTED"
	if err != nil {
		state = "PENDING"
		if core.Rejected(err) {
			state = "FAILED"
		}
		m.e.RT.Log.Warn("code delivery not accepted", "challenge_id", id, "state", state, "error", err)
	}
	if _, err = m.e.RT.Pool.Exec(ctx, `UPDATE auth_challenges SET delivery_state=$2,delivery_attempts=delivery_attempts+1 WHERE id=$1`, id, state); err != nil {
		m.e.RT.Log.Error("record code delivery", "challenge_id", id, "error", err)
	}
}

func (m *Module) alert(account ids.ID, email, event, key string) {
	m.background(func(ctx context.Context) {
		if _, err := m.e.Send(ctx, core.Message{Domain: platform.DomainProfessionalServices, Recipient: account, Template: "account.security_alert", Channels: []string{"EMAIL"}, Variables: map[string]string{"event": event}, Email: email, Key: key}); err != nil {
			m.e.RT.Log.Warn("security alert not accepted", "key", key, "error", err)
		}
	})
}

// Sweep resends undelivered codes with a fresh code and prunes counters.
func (m *Module) Sweep(ctx context.Context) error {
	pool := m.e.RT.Pool
	if _, err := pool.Exec(ctx, `DELETE FROM auth_rate_events WHERE created_at<now()-interval '1 day'`); err != nil || m.e.Notification == nil {
		return err
	}
	rows, err := pool.Query(ctx, `SELECT id,account_id,purpose,email FROM auth_challenges WHERE delivery_state='PENDING' AND consumed_at IS NULL AND superseded_at IS NULL AND delivery_attempts<8 AND expires_at>now()+interval '1 minute' AND created_at<now()-interval '30 seconds' ORDER BY created_at LIMIT 50`)
	if err != nil {
		return err
	}
	type due struct {
		ID, Account    ids.ID
		Purpose, Email string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	for _, d := range list {
		code := numericCode()
		tag, uerr := pool.Exec(ctx, `UPDATE auth_challenges SET code_hash=$2 WHERE id=$1 AND consumed_at IS NULL AND superseded_at IS NULL`, d.ID, m.hashCode(d.Purpose, d.ID, code))
		if uerr != nil {
			return uerr
		}
		if tag.RowsAffected() == 1 {
			m.sendCode(ctx, d.ID, d.Account, d.Email, code)
		}
	}
	return err
}

// consume checks the live challenge of an account; a wrong code is counted
// and committed, and the challenge locks at its limit.
func (m *Module) consume(ctx context.Context, account ids.ID, purpose, code string, session *ids.ID) (email string, err error) {
	ok := false
	err = database.WithTx(ctx, m.e.RT.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var id ids.ID
		var hash string
		var attempts, limit int
		err := tx.QueryRow(ctx, `SELECT id,email,code_hash,attempts,max_attempts FROM auth_challenges WHERE account_id=$1 AND purpose=$2 AND consumed_at IS NULL AND superseded_at IS NULL AND expires_at>$3 AND ($4::uuid IS NULL OR session_id=$4) ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, account, purpose, m.e.Now(), session).Scan(&id, &email, &hash, &attempts, &limit)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || attempts >= limit {
			return err
		}
		if ok = security.ConstantTimeEqual(m.hashCode(purpose, id, strings.TrimSpace(code)), hash); ok {
			_, err = tx.Exec(ctx, `UPDATE auth_challenges SET consumed_at=$2 WHERE id=$1`, id, m.e.Now())
		} else {
			_, err = tx.Exec(ctx, `UPDATE auth_challenges SET attempts=attempts+1 WHERE id=$1`, id)
		}
		return err
	})
	if err == nil && !ok {
		err = errCode
	}
	return email, err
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
