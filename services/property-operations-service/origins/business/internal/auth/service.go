// Package auth owns business accounts and composes shared authentication primitives.
package auth

import (
	"context"
	"errors"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/repositories/db"
	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	Sealer   *credentials.Sealer
	Pool     *pgxpool.Pool
	Issuer   *sharedauth.Issuer
	Verifier *sharedauth.Verifier
	Pepper   security.Secret
	Outbox   *outbox.Store
	Now      func() time.Time
	q        *db.Queries
}

func New(pool *pgxpool.Pool, issuer *sharedauth.Issuer, verifier *sharedauth.Verifier, pepper security.Secret, store *outbox.Store, now func() time.Time) (*Service, error) {
	if pool == nil || issuer == nil || verifier == nil || len(pepper.Reveal()) < 32 || store == nil {
		return nil, errors.New("business auth dependencies missing")
	}
	if now == nil {
		now = time.Now
	}
	return &Service{Pool: pool, Issuer: issuer, Verifier: verifier, Pepper: pepper, Outbox: store, Now: now, q: &db.Queries{}}, nil
}
func (s *Service) hash(purpose, value string) string {
	return security.HMACSHA256Hex([]byte(s.Pepper.Reveal()), []byte(purpose+"\x00"+value))
}

// Role names carry no authority: each initial owner receives explicit local
// capabilities and organisation-bound inheritable grants.
var ownerCapabilities = []string{"reservations:read", "reservations:write", "reservations:approve", "reservations:confirm", "reservations:cancel", "reservations:modify", "reservations:overbook", "reservations:resolve", "reservation_risk:read", "reservation_risk:write", "rms:read", "rms:write", "rms:approve", "rms:autopilot", "pms:read", "pms:write", "pms:approve", "room_status:read", "room_status:write", "room_status:inspect", "folios:read", "folios:write", "folios:approve", "cashier:read", "cashier:write", "cashier:approve", "night_audit:read", "night_audit:write", "night_audit:approve", "guests:read", "guests:write", "guest_private:read", "guest_private:write", "guest_privacy:write", "corporate:read", "corporate:write", "loyalty:read", "loyalty:write", "loyalty:approve", "recovery:read", "recovery:write", "recovery:approve", "products:read", "products:write", "pools:read", "pools:write", "calendar:read", "calendar:write", "holds:read", "holds:write", "allotments:read", "allotments:write", "rates:read", "rates:write", "rates:approve", "restrictions:read", "restrictions:write", "promotions:read", "promotions:write", "pricing:read", "pricing:write", "pricing:approve", "content:read", "content:write", "publication:write", "publication:approve", "channels:read", "channels:write", "channels:credentials", "channels:mappings", "channels:override", "channels:resolve", "channels:report", "channels:approve", "tax:read", "tax:write", "portfolio:read", "portfolio:write", "development:read", "development:write", "parcel:read", "parcel:write", "property:read", "property:write", "structure:read", "structure:write", "assets:read", "assets:write", "imports:read", "imports:write", "inventory:restructure", "inventory:mappings", "inventory:verify", "inventory:media", "inventory:approve", "organisation:read", "organisation:write", "organisation:verify", "capacity:write", "hierarchy:read", "hierarchy:write", "staff:read", "staff:invite", "staff:write", "staff:approve", "roles:read", "roles:write", "roles:approve", "permissions:read", "scopes:write", "approvals:read", "approvals:create", "approvals:decide", "policies:read", "policies:write", "delegations:write", "break_glass:request", "break_glass:review", "audit:read", "inbox:read", "inbox:write", "inbox:reply", "inbox:configure", "support:read", "support:write", "ai:read", "ai:configure", "automation:read", "automation:write", "automation:approve", "reviews:read", "reviews:write", "reviews:moderate", "quality:read", "quality:write", "reputation:read", "leads:read", "leads:write", "campaigns:read", "campaigns:write", "campaigns:approve", "brand:read", "brand:write", "storefront:publish", "finance:read", "finance:write", "finance:approve", "payouts:write", "housekeeping:read", "housekeeping:write", "maintenance:read", "maintenance:write", "maintenance:approve", "managers:read", "managers:write", "professional:read", "professional:write", "data_room:grant", "risk:read", "risk:write", "disputes:read", "disputes:write", "residential:read", "residential:write", "leasing:read", "leasing:write", "land:read", "land:write", "sales:read", "sales:write", "sales:approve", "projects:read", "projects:write", "insurance:read", "insurance:write", "financing:read", "financing:write", "integrations:read", "integrations:write", "integrations:replay", "analytics:read"}

// Person is the signed-in Property Operations person for whom this origin keeps
// a company account. The account has no credentials of its own: the person's one
// identity authenticates them.
type Person struct {
	ID          ids.ID // canonical account
	Account     ids.ID // their company account, when they already have one
	Email       string
	DisplayName string
}

type Registered struct {
	AccountID         ids.ID `json:"account_id"`
	OrganisationID    ids.ID `json:"organisation_id"`
	OrganisationState string `json:"organisation_state"`
}

// CreateCompany creates a company that the person represents, and their company
// account if this is their first company.
func (s *Service) CreateCompany(ctx context.Context, who Person, name, key string) (Registered, error) {
	name = strings.TrimSpace(name)
	if who.ID.ValidateV7() != nil || len(name) < 1 || len(name) > 200 || len(key) < 8 || len(key) > 128 {
		return Registered{}, apperrors.InvalidRequest("Invalid company name or Idempotency-Key.")
	}
	keyHash := s.hash("register-key", who.ID.String()+"\x00"+key)
	fingerprint := s.hash("register-body", who.ID.String()+"\x00"+name)
	result := Registered{OrganisationID: ids.New(), OrganisationState: "DRAFT"}
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "company-person:"+who.ID.String()); err != nil {
			return err
		}
		var stored string
		err := tx.QueryRow(ctx, `SELECT request_hash,account_id,organisation_id FROM business_registration_keys WHERE key_hash=$1`, keyHash).Scan(&stored, &result.AccountID, &result.OrganisationID)
		if err == nil {
			if stored != fingerprint {
				return apperrors.Conflict("IDEMPOTENCY_CONFLICT", "Idempotency key conflicts with an earlier request.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if result.AccountID, err = s.accountFor(ctx, tx, who); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO organisations(id,representative_account_id,name) VALUES($1,$2,$3)`, result.OrganisationID, result.AccountID, name); err != nil {
			return err
		}
		role, member := ids.New(), ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO role_templates(id,organisation_id,role_key,name,version,senior_emergency_eligible) VALUES($1,$2,$1,'Owner',1,true)`, role, result.OrganisationID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id) VALUES($1,$2,$3,$4,'OWNER','ACTIVE',$5,$2)`, member, result.OrganisationID, result.AccountID, role, s.Now().UTC()); err != nil {
			return err
		}
		for _, capability := range ownerCapabilities {
			if _, err := tx.Exec(ctx, `INSERT INTO permissions(code,description) VALUES($1,$1) ON CONFLICT DO NOTHING`, capability); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO role_permissions(role_id,permission) VALUES($1,$2)`, role, capability); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,effective_at) VALUES($1,$2,$3,$4,'COMPANY',$2,true,$5)`, ids.New(), result.OrganisationID, member, capability, s.Now().UTC()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO business_registration_keys(key_hash,request_hash,account_id,organisation_id) VALUES($1,$2,$3,$4)`, keyHash, fingerprint, result.AccountID, result.OrganisationID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO audit_events(id,actor_id,organisation_id,action,target_type,target_id,correlation_id) VALUES($1,$2,$3,'REGISTRATION','account',$2,$4)`, ids.New(), result.AccountID, result.OrganisationID, requestcontext.From(ctx).RequestID); err != nil {
			return err
		}
		if err := s.record(ctx, tx, &result.AccountID, "REGISTRATION", result.AccountID); err != nil {
			return err
		}
		event, err := events.New(ctx, platform.BusinessOperationsService, "business.account.registered.v1", "business_account", result.AccountID, map[string]any{"account_id": result.AccountID, "organisation_id": result.OrganisationID, "organisation_state": "DRAFT"})
		if err != nil {
			return err
		}
		return s.Outbox.Add(ctx, tx, event)
	})
	return result, err
}

func (s *Service) record(ctx context.Context, tx database.Querier, account *ids.ID, typ string, target ids.ID) error {
	if _, ok := tx.(pgx.Tx); !ok {
		return database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, owned pgx.Tx) error { return s.record(ctx, owned, account, typ, target) })
	}
	var targetValue any
	if !target.IsZero() {
		targetValue = target
	}
	_, err := tx.Exec(ctx, `INSERT INTO security_events(id,account_id,event_type,target_id,correlation_id,organisation_id) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), account, typ, targetValue, requestcontext.From(ctx).RequestID, requestcontext.From(ctx).OrganizationID)
	if err != nil {
		return err
	}
	if account != nil {
		var email string
		if err := tx.QueryRow(ctx, `SELECT email FROM business_accounts WHERE id=$1`, *account).Scan(&email); err != nil {
			return err
		}
		event, err := businessEvents.NotificationRequest(ctx, s.Sealer, ids.New(), notification.SendRequest{Recipient: notification.Recipient{Domain: string(platform.DomainBusinessOperations), ID: *account}, TemplateKey: notification.TemplateSecurityAlert, Channels: []string{notification.ChannelEmail}, Variables: map[string]string{"event": typ}, Destinations: notification.Destinations{Email: email}})
		if err != nil {
			return err
		}
		return s.Outbox.Add(ctx, tx, event)
	}
	return nil
}

func (s *Service) limit(ctx context.Context, key string, max int) error {
	var attempts int
	err := s.Pool.QueryRow(ctx, `INSERT INTO business_auth_limits(key_hash,window_start,attempts) VALUES($1,$2,1) ON CONFLICT(key_hash) DO UPDATE SET attempts=CASE WHEN business_auth_limits.window_start<$2-interval '15 minutes' THEN 1 ELSE business_auth_limits.attempts+1 END,window_start=CASE WHEN business_auth_limits.window_start<$2-interval '15 minutes' THEN $2 ELSE business_auth_limits.window_start END RETURNING attempts`, s.hash("auth-limit", key), s.Now().UTC()).Scan(&attempts)
	if err != nil {
		return err
	}
	if attempts > max {
		return apperrors.New(429, "RATE_LIMITED", "Please retry later.").WithRetryAfter(900)
	}
	return nil
}

func (s *Service) RateLimit(ctx context.Context, purpose string, max int) error {
	return s.limit(ctx, purpose, max)
}

func (s *Service) RecordSecurity(ctx context.Context, tx pgx.Tx, account ids.ID, eventType string, target ids.ID) error {
	return s.record(ctx, tx, &account, eventType, target)
}

type Tokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	SessionID    ids.ID    `json:"session_id"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// accountFor returns the person's active company account. The person proved the
// address, so an unused account that an invitation prepared for it becomes
// theirs. An account that already belongs to somebody is never taken over: its
// holder links it by proving it.
func (s *Service) accountFor(ctx context.Context, tx pgx.Tx, who Person) (ids.ID, error) {
	var id ids.ID
	var status string
	err := tx.QueryRow(ctx, `SELECT id,status FROM business_accounts WHERE id=$1 OR person_id=$2 ORDER BY id<>$1 LIMIT 1 FOR UPDATE`, who.Account, who.ID).Scan(&id, &status)
	if err == nil {
		if status != "ACTIVE" {
			return id, apperrors.PermissionDenied("The company account is unavailable.")
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO business_accounts AS a(id,email,display_name,person_id) VALUES($1,$2,$3,$4)
 ON CONFLICT(email) DO UPDATE SET status='ACTIVE',display_name=EXCLUDED.display_name,person_id=EXCLUDED.person_id,version=a.version+1,updated_at=now()
 WHERE a.status='INVITED' AND a.person_id IS NULL RETURNING id`, ids.New(), who.Email, who.DisplayName, who.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, apperrors.Conflict("COMPANY_IDENTITY_EXISTS", "This email address already has a separate company sign-in. Link it to your account first.")
	}
	return id, err
}

// Open starts a session for a person whom the caller authenticated. at is when
// they last used their second factor, if they did.
func (s *Service) Open(ctx context.Context, account, organisation ids.ID, device string, at *time.Time) (Tokens, error) {
	var out Tokens
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		a, err := s.q.GetAccount(ctx, tx, account)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err != nil || a.Status != "ACTIVE" {
			return apperrors.PermissionDenied("The company account is unavailable.")
		}
		if out, err = s.start(ctx, tx, account, organisation, device, "", at); err != nil {
			return err
		}
		return s.record(ctx, tx, &account, "LOGIN_SUCCEEDED", out.SessionID)
	})
	return out, err
}

func (s *Service) start(ctx context.Context, tx pgx.Tx, account, org ids.ID, name, platformName string, mfaAt *time.Time) (Tokens, error) {
	var orgRef *ids.ID
	if !org.IsZero() {
		var valid bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_memberships m JOIN organisations o ON o.id=m.organisation_id WHERE m.account_id=$1 AND m.organisation_id=$2 AND m.status='ACTIVE' AND m.effective_at<=$3 AND (m.expires_at IS NULL OR m.expires_at>$3) AND o.state<>'CLOSED')`, account, org, s.Now().UTC()).Scan(&valid)
		if err != nil {
			return Tokens{}, err
		}
		if !valid {
			return Tokens{}, apperrors.PermissionDenied("Organisation access denied.")
		}
		orgRef = &org
	}
	device := ids.New()
	if _, err := tx.Exec(ctx, `INSERT INTO business_devices(id,account_id,label,platform,risk_flags) VALUES($1,$2,$3,$4,jsonb_build_array('UNTRUSTED_NEW_DEVICE'))`, device, account, name, platformName); err != nil {
		return Tokens{}, err
	}
	store := &sessionStore{q: s.q, tx: tx, create: db.CreateSessionParams{DeviceID: &device, OrganisationID: orgRef, MfaAt: mfaAt}}
	issued, err := sessions.NewManager(store, sessions.Config{Now: s.Now}).Start(ctx, account, sessions.Device{})
	if err != nil {
		return Tokens{}, err
	}
	return s.tokens(issued, org)
}
func (s *Service) tokens(issued sessions.Issued, org ids.ID) (Tokens, error) {
	access, claims, err := s.Issuer.Issue(sharedauth.IssueRequest{Subject: issued.Session.Subject, SessionID: issued.Session.ID, OrganizationID: org})
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: access, RefreshToken: issued.RawToken, SessionID: issued.Session.ID, ExpiresAt: claims.ExpiresAt.Time()}, nil
}

func (s *Service) Refresh(ctx context.Context, raw string) (Tokens, error) {
	if len(raw) > 128 {
		return Tokens{}, apperrors.InvalidToken()
	}
	var result Tokens
	var clientErr error
	err := database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		store := &sessionStore{q: s.q, tx: tx}
		manager := sessions.NewManager(store, sessions.Config{Now: s.Now})
		issued, err := manager.Refresh(ctx, raw)
		if err != nil {
			if errors.Is(err, sessions.ErrTokenReuse) {
				var account, family ids.ID
				if err := tx.QueryRow(ctx, `SELECT s.account_id,s.id FROM business_refresh_tokens t JOIN business_sessions s ON s.id=t.session_id WHERE t.token_hash=$1`, sessions.HashToken(raw)).Scan(&account, &family); err != nil {
					return err
				}
				if err := s.record(ctx, tx, &account, "REFRESH_TOKEN_REUSE", family); err != nil {
					return err
				}
				clientErr = apperrors.InvalidToken()
				return nil
			}
			if errors.Is(err, sessions.ErrInvalidToken) || errors.Is(err, sessions.ErrSessionRevoked) || errors.Is(err, sessions.ErrSessionExpired) {
				clientErr = apperrors.InvalidToken()
				return nil
			}
			return err
		}
		account, err := s.q.GetAccount(ctx, tx, issued.Session.Subject)
		if err != nil {
			return err
		}
		if account.Status != "ACTIVE" {
			if err := manager.RevokeAll(ctx, account.ID, sessions.ReasonAdmin); err != nil {
				return err
			}
			clientErr = apperrors.InvalidToken()
			return nil
		}
		var org *ids.ID
		if err := tx.QueryRow(ctx, `SELECT organisation_id FROM business_sessions WHERE id=$1`, issued.Session.ID).Scan(&org); err != nil {
			return err
		}
		organisation := ids.Nil
		if org != nil {
			organisation = *org
		}
		result, err = s.tokens(issued, organisation)
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	return result, clientErr
}

func (s *Service) Authenticate(ctx context.Context, raw string) (sharedauth.Principal, db.BusinessSession, error) {
	p, err := s.Verifier.Verify(ctx, raw)
	if err != nil || p.Domain != platform.DomainBusinessOperations || p.SessionID.IsZero() {
		return sharedauth.Principal{}, db.BusinessSession{}, apperrors.InvalidToken()
	}
	session, err := s.q.GetLiveSession(ctx, s.Pool, db.GetLiveSessionParams{ID: p.SessionID, AccountID: p.ActorID})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, session, apperrors.InvalidToken()
	}
	if err != nil {
		return p, session, err
	}
	if session.OrganisationID == nil && !p.OrganizationID.IsZero() || session.OrganisationID != nil && *session.OrganisationID != p.OrganizationID {
		return p, session, apperrors.InvalidToken()
	}
	return p, session, nil
}

func (s *Service) Revoke(ctx context.Context, account, session ids.ID, all bool) error {
	return database.WithTx(ctx, s.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		store := &sessionStore{q: s.q, tx: tx}
		at := s.Now().UTC()
		if all {
			if err := store.RevokeSubject(ctx, account, sessions.ReasonLogoutAll, at); err != nil {
				return err
			}
		} else {
			var owner ids.ID
			if err := tx.QueryRow(ctx, `SELECT account_id FROM business_sessions WHERE id=$1 FOR UPDATE`, session).Scan(&owner); errors.Is(err, pgx.ErrNoRows) {
				return apperrors.NotFound("SESSION_NOT_FOUND", "Session not found.")
			} else if err != nil {
				return err
			}
			if owner != account {
				return apperrors.NotFound("SESSION_NOT_FOUND", "Session not found.")
			}
			if err := store.RevokeSession(ctx, session, sessions.ReasonLogout, at); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, &account, "SESSION_REVOKED", session)
	})
}

func (s *Service) String() string {
	return fmt.Sprintf("BusinessAuth(%s)", platform.BusinessOperationsService)
}
