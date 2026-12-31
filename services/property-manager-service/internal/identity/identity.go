// Package identity owns property manager accounts: passwordless
// registration and sign-in (a one-time code to the email address or the
// confirmed phone number, spec Amendment A1), sessions and devices, step-up, account status and the security log.
// Accounts live only in property_manager_db; other domains never hold PM
// accounts.
package identity

import (
	"context"
	"crypto/sha256"
	"net/http"
	"sync"
	"time"

	// Timezone validation must not depend on the image's tzdata.
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// Role held by every manager account.
const Role = "PROPERTY_MANAGER"

const authTag = "00 Auth & Security"

// Policy bounds the one-time-code and session behaviour.
type Policy struct {
	CodeTTL         time.Duration // lifetime of an emailed code
	MaxAttempts     int           // wrong codes before a challenge locks
	ResendCooldown  time.Duration // minimum gap between codes per account and purpose
	SendWindow      time.Duration // window of SendLimit
	SendLimit       int           // codes per account and purpose per window
	IPWindow        time.Duration // window of IPLimit
	IPLimit         int           // unauthenticated auth requests per IP per window
	StepUpTTL       time.Duration // validity of a step-up
	DeliveryRetries int           // background redelivery attempts
}

// DefaultPolicy is the production policy.
var DefaultPolicy = Policy{CodeTTL: 10 * time.Minute, MaxAttempts: 5, ResendCooldown: 60 * time.Second, SendWindow: 15 * time.Minute, SendLimit: 5,
	IPWindow: 15 * time.Minute, IPLimit: 30, StepUpTTL: 10 * time.Minute, DeliveryRetries: 5}

// Deps are the module's external dependencies.
type Deps struct {
	// Mailer delivers codes and security alerts through notification-service.
	// Nil means email delivery is not configured: sign-in answers 503.
	Mailer Mailer
	// Policy overrides DefaultPolicy when non-zero.
	Policy Policy
	// StaffInvitation reports whether token is a pending invitation for
	// email; it is the only way to register a STAFF account.
	StaffInvitation func(ctx context.Context, q Querier, email, token string) (bool, error)
}

// Querier is a pool or transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Module is the identity bounded context.
type Module struct {
	rt       *domainkit.Runtime
	mailer   Mailer
	policy   Policy
	issuer   *auth.Issuer
	verifier *auth.Verifier
	sessions *sessions.Manager
	codeKey  []byte
	staff    func(ctx context.Context, q Querier, email, token string) (bool, error)
	bg       sync.WaitGroup
}

// New builds the module. rt may be nil when only the route documentation is
// needed.
func New(rt *domainkit.Runtime, deps Deps) *Module {
	m := &Module{rt: rt, mailer: deps.Mailer, policy: deps.Policy, staff: deps.StaffInvitation}
	if m.policy.CodeTTL == 0 {
		m.policy = DefaultPolicy
	}
	if rt == nil {
		return m
	}
	if rt.Accounts != nil {
		rt.Accounts.DefaultRoles = []string{Role}
		rt.Accounts.ExternalRoutes = true
	}
	if rt.Cfg.TokenKey.Valid() {
		// The issuer name and key are the ones the gateway already trusts
		// for this domain (the shared account authority uses the same).
		m.issuer, _ = auth.NewIssuer(auth.IssuerConfig{Issuer: string(rt.Cfg.Service), TTL: rt.Cfg.AccessTTL, Key: rt.Cfg.TokenKey, Now: rt.Now})
		keys := jwt.NewStaticKeys().Add(string(rt.Cfg.Service), rt.Cfg.TokenKey.KID, rt.Cfg.TokenKey.PublicKey())
		m.verifier, _ = auth.NewVerifier(auth.VerifierConfig{Issuers: []auth.TrustedIssuer{{Issuer: string(rt.Cfg.Service), Domain: platform.DomainPropertyManager, Keys: keys}}, Now: rt.Now})
		// Code HMAC key derived from the signing key: identical on every
		// replica, nothing new to provision, never stored.
		sum := sha256.Sum256(append([]byte("property-manager-otp-v1:"), rt.Cfg.TokenKey.PrivateKey...))
		m.codeKey = sum[:]
	}
	m.sessions = sessions.NewManager(&sessionStore{m: m}, sessions.Config{MaxSessionLifetime: rt.Cfg.SessionTTL, Now: rt.Now})
	return m
}

// Wait blocks until background deliveries finish (shutdown and tests).
func (m *Module) Wait() { m.bg.Wait() }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	return append([]api.Route{
		{Method: http.MethodPost, Path: "/auth/register", Audience: api.Public, Tag: authTag, NoIdempotencyKey: true, Status: 202, Req: registerInput{}, Handler: m.register,
			Summary: "Start passwordless registration: email, phone number, display name and account type (INDEPENDENT_MANAGER or COMPANY_REPRESENTATIVE; STAFF only with the invitation_token emailed by a firm). A one-time code is emailed; the response is identical whether or not the address is already registered."},
		{Method: http.MethodPost, Path: "/auth/otp/request", Audience: api.Public, Tag: authTag, NoIdempotencyKey: true, Status: 202, Req: otpRequestInput{}, Handler: m.requestCode,
			Summary: "Request a sign-in code for an email address or a confirmed phone number (exactly one). The response is identical whether or not it belongs to an account."},
		{Method: http.MethodPost, Path: "/auth/otp/verify", Audience: api.Public, Tag: authTag, NoIdempotencyKey: true, Status: 200, Req: codeInput{}, Handler: m.verifyCode,
			Summary: "Exchange a registration or sign-in code for access and refresh tokens. Codes are single-use, expire after 10 minutes and lock after 5 wrong attempts."},
		{Method: http.MethodPost, Path: "/auth/refresh", Audience: api.Public, Tag: authTag, NoIdempotencyKey: true, Status: 200, Req: refreshInput{}, Handler: m.refresh,
			Summary: "Rotate the refresh token (reuse of a consumed token revokes the session)."},
		{Method: http.MethodGet, Path: "/me", Audience: api.Actor, Tag: authTag, Status: 200, Handler: m.me, Summary: "The signed-in account with its type and onboarding state."},
		{Method: http.MethodPatch, Path: "/me", Audience: api.Actor, Tag: authTag, Status: 200, Req: meInput{}, Handler: m.updateMe, Summary: "Update display name, locale or timezone."},
		{Method: http.MethodPost, Path: "/auth/logout", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Handler: m.logout, Summary: "Revoke the current session."},
		{Method: http.MethodPost, Path: "/auth/logout-all", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Handler: m.logoutAll, Summary: "Revoke every session of the account."},
		{Method: http.MethodPost, Path: "/auth/step-up/challenge", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 202, Handler: m.stepUpChallenge,
			Summary: "Email a step-up code for the current session (required before sensitive actions)."},
		{Method: http.MethodPost, Path: "/auth/step-up/verify", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Req: codeInput{}, Handler: m.stepUpVerify,
			Summary: "Verify a step-up code; sensitive actions are allowed on this session for 10 minutes."},
		{Method: http.MethodPost, Path: "/auth/email-change/request", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 202, Req: emailChangeInput{}, Handler: m.emailChangeRequest,
			Summary: "Requires a recent step-up. Email a confirmation code to the new address."},
		{Method: http.MethodPost, Path: "/auth/email-change/confirm", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Req: codeInput{}, Handler: m.emailChangeConfirm,
			Summary: "Confirm the new address with its code; other sessions are revoked and the old address is notified."},
		{Method: http.MethodPost, Path: "/auth/phone-change/request", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 202, Req: phoneChangeInput{}, Handler: m.phoneChangeRequest,
			Summary: "Requires a recent step-up. Send a code by SMS to confirm the registered phone number or a new one."},
		{Method: http.MethodPost, Path: "/auth/phone-change/confirm", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Req: codeInput{}, Handler: m.phoneChangeConfirm,
			Summary: "Confirm the phone number with its code; it can then be used to sign in, other sessions are revoked and the email address is notified."},
		{Method: http.MethodGet, Path: "/sessions", Audience: api.Actor, Tag: authTag, Status: 200, Handler: m.listSessions, Query: []api.Param{{Name: "limit"}, {Name: "cursor", Description: "Continue from the previous page next_cursor."}}, Summary: "Active sessions of the account (current one flagged)."},
		{Method: http.MethodDelete, Path: "/sessions/{id}", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Handler: m.revokeSession, Summary: "Revoke one session; it is denied immediately."},
		{Method: http.MethodGet, Path: "/devices", Audience: api.Actor, Tag: authTag, Status: 200, Handler: m.listDevices, Query: []api.Param{{Name: "limit"}, {Name: "cursor", Description: "Continue from the previous page next_cursor."}}, Summary: "Devices the account has signed in from."},
		{Method: http.MethodDelete, Path: "/devices/{id}", Audience: api.Actor, Tag: authTag, NoIdempotencyKey: true, Status: 200, Handler: m.revokeDevice, Summary: "Revoke a device and every session on it."},
		{Method: http.MethodGet, Path: "/security-events", Audience: api.Actor, Tag: authTag, Status: 200, Handler: m.listSecurityEvents, Query: []api.Param{{Name: "before"}, {Name: "limit"}, {Name: "cursor", Description: "Continue from next_cursor. Do not combine with before."}}, Summary: "The account's security log, newest first (query: before, limit)."},
		{Method: http.MethodPost, Path: "/accounts/{id}/status", Audience: api.Internal, Tag: "_Internal", Summary: "Suspend or reactivate a manager account (business-operations-service, admin-service).", Req: statusInput{}, Status: 200, Handler: m.internalAccountStatus, Callers: "business-operations-service, admin-service"},
	}, append(m.recoveryRoutes(), m.linkRoutes()...)...)
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.account.registered.v1", Aggregate: "account",
			Payload:  map[string]any{"account_id": api.UUID, "roles": api.Strs(), "account_type": api.Enum("INDEPENDENT_MANAGER", "COMPANY_REPRESENTATIVE", "STAFF")},
			Required: []string{"account_id", "roles"}},
	}
}
