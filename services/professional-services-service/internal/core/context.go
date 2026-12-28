package core

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// StepUpTTL is how long a step-up authorises sensitive work on a session.
const StepUpTTL = 10 * time.Minute

// Env holds the wired dependencies. Clients are nil when not configured;
// the routes that need them then answer 503 and never simulate a result.
type Env struct {
	RT           *domainkit.Runtime
	Verification *httpx.Client
	Payment      *httpx.Client
	Notification *httpx.Client
	Marketplace  *httpx.Client
	Vendor       *httpx.Client
	Manager      *httpx.Client
	AI           *httpx.Client // central CosmicForge AI, off unless enabled
	// ClientAuth authenticates institution API credentials (enterprise module).
	ClientAuth func(*C) error

	reachable breaker
}

// NewEnv builds the signed clients from configuration.
func NewEnv(rt *domainkit.Runtime) *Env {
	e := &Env{RT: rt}
	if rt.Cfg.Loader == nil || rt.Cfg.Identity == nil || rt.Cfg.Identity.Signer == nil {
		return e
	}
	for _, d := range []struct {
		dst      **httpx.Client
		key, alt string
		service  platform.Service
		timeout  time.Duration
	}{
		{&e.Verification, "VERIFICATION_SERVICE_URL", "", platform.VerificationService, 8 * time.Second},
		{&e.Payment, "PAYMENT_SERVICE_URL", "", platform.PaymentService, 15 * time.Second},
		{&e.Notification, "NOTIFICATION_SERVICE_URL", "", platform.NotificationService, 8 * time.Second},
		{&e.Marketplace, "MARKETPLACE_SERVICE_URL", "", platform.MarketplaceService, 8 * time.Second},
		{&e.Vendor, "VENDOR_ARTISAN_SERVICE_URL", "ARTISAN_SERVICE_URL", platform.ArtisanService, 25 * time.Second},
		{&e.Manager, "PROPERTY_MANAGER_SERVICE_URL", "", platform.PropertyManagerService, 8 * time.Second},
		{&e.AI, "COSMICFORGE_AI_SERVICE_URL", "", platform.CentralAIService, 15 * time.Second},
	} {
		if d.dst == &e.AI && rt.Cfg.Loader.String("PROFESSIONAL_AI_ENABLED", "false") != "true" {
			continue
		}
		url := rt.Cfg.Loader.String(d.key, "")
		if url == "" && d.alt != "" {
			url = rt.Cfg.Loader.String(d.alt, "")
		}
		if url == "" {
			continue
		}
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(d.service), Tokens: rt.Cfg.Identity.Signer, Timeout: d.timeout, MaxAttempts: 2, MaxResponseBytes: 1 << 20})
		if err != nil {
			rt.Log.Error("invalid service URL", "setting", d.key, "error", err)
			continue
		}
		*d.dst = c
	}
	return e
}

// Now is the service clock.
func (e *Env) Now() time.Time { return e.RT.Now() }

// Querier is a pool or transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Principal is who acts, in which workspace, with which authority. It is
// derived from the signed delegation and server-side session only; no
// header or body field can influence it.
type Principal struct {
	Account     ids.ID
	Name        string
	Email       string
	Session     ids.ID
	StepUpAt    *time.Time
	StepMethod  string
	Workspace   ids.ID
	Kind        string // PERSONAL or FIRM
	Firm        *ids.ID
	Membership  ids.ID
	MemberVer   int64
	Roles       []string
	Permissions map[string]bool
	Service     platform.Service
	Delegated   serviceauth.Delegation
	Client      ids.ID // institution API client
}

// Can reports whether the principal holds permission in its workspace.
func (p Principal) Can(permission string) bool { return p.Permissions[permission] }

// C is the context of one operation.
type C struct {
	context.Context
	E      *Env
	P      Principal
	Tx     pgx.Tx
	R      *http.Request
	route  Route
	path   map[string]ids.ID
	audits []audit.Event
	events []events.Envelope
}

// NewSystem returns the context of a worker task running inside tx.
func NewSystem(ctx context.Context, e *Env, tx pgx.Tx) *C {
	return &C{Context: ctx, E: e, Tx: tx}
}

// Flush commits a system task's audit records and events inside its tx.
func (c *C) Flush() error {
	for i := range c.audits {
		if _, err := c.E.RT.Audit.Record(c, c.Tx, c.audits[i]); err != nil {
			return err
		}
	}
	err := c.E.RT.Commit(c, c.Tx, domainkit.Change{Events: c.events})
	c.audits, c.events = nil, nil
	return err
}

// InTx runs fn in a transaction with its audit records and events.
func (c *C) InTx(fn func() error) error {
	defer func() { c.Tx, c.audits, c.events = nil, nil, nil }()
	return database.WithTx(c.Context, c.E.RT.Pool, database.TxOptions{}, func(_ context.Context, tx pgx.Tx) error {
		c.Tx = tx
		c.audits, c.events = nil, nil
		if err := fn(); err != nil {
			return dbError(err)
		}
		return c.Flush()
	})
}

// DB is the open transaction, or the pool for reads and pre steps.
func (c *C) DB() Querier {
	if c.Tx != nil {
		return c.Tx
	}
	return c.E.RT.Pool
}

// ID returns a validated path identifier.
func (c *C) ID(name string) ids.ID { return c.path[name] }

// Scope is the permission that the current route declares.
func (c *C) Scope() string { return c.route.Permission }

// Query returns a query parameter.
func (c *C) Query(name string) string { return c.R.URL.Query().Get(name) }

// Now is the service clock.
func (c *C) Now() time.Time { return c.E.RT.Now() }

// Audit records who did what in the same transaction.
func (c *C) Audit(action, target string, id ids.ID, changes map[string]any) {
	meta := map[string]any{}
	if !c.P.Workspace.IsZero() {
		meta["workspace_id"] = c.P.Workspace
	}
	c.audits = append(c.audits, audit.Event{Action: "professional." + action, TargetType: target, TargetID: id, Changes: changes, Metadata: meta})
}

// Emit adds a declared event to the transactional outbox.
func (c *C) Emit(eventType, aggregate string, id ids.ID, payload map[string]any) error {
	if _, ok := Events[eventType]; !ok {
		return errors.New("undeclared event " + eventType)
	}
	ev, err := c.E.RT.Event(c, eventType, aggregate, id, payload)
	if err == nil {
		c.events = append(c.events, ev)
	}
	return err
}

func (e *Env) begin(r *http.Request, route Route) (*C, error) {
	c := &C{Context: r.Context(), E: e, R: r, route: route}
	var err error
	if c.path, err = pathIDs(r, route.Path); err != nil {
		return nil, err
	}
	sp, _ := serviceauth.PrincipalFrom(r.Context())
	c.P.Delegated = sp.Delegation
	switch route.Audience {
	case Public:
		return c, nil
	case Client:
		if e.ClientAuth == nil {
			return nil, apperrors.Unavailable("Institution API access is not enabled.")
		}
		return c, e.ClientAuth(c)
	case Internal:
		c.P.Service = sp.Service
		if !slices.Contains(route.Callers, sp.Service) {
			return nil, apperrors.PermissionDenied("The calling service may not use this operation.")
		}
		return c, nil
	}
	if err = c.load(e.RT.Pool); err != nil {
		return nil, err
	}
	return c, c.authorize()
}

// recheck re-reads authority inside the command transaction, so a
// membership or session revoked while the request was in flight is denied.
func (c *C) recheck() error {
	if c.route.Audience == Client {
		return c.E.ClientAuth(c)
	}
	if c.route.Audience != Actor {
		return nil
	}
	if err := c.load(c.Tx); err != nil {
		return err
	}
	return c.authorize()
}

func (c *C) load(q Querier) error {
	acc, ok := domainkit.AccountFrom(c.Context)
	if !ok {
		return apperrors.AuthenticationRequired()
	}
	p := Principal{Account: acc.ID, Name: acc.DisplayName, Email: acc.Email, Session: c.P.Delegated.ActorSessionID, Delegated: c.P.Delegated}
	var selected *ids.ID
	if !p.Session.IsZero() {
		err := q.QueryRow(c, `SELECT s.step_up_at,coalesce(s.step_up_method,''),s.workspace_id FROM auth_sessions s JOIN domain_accounts a ON a.id=s.account_id
			WHERE s.id=$1 AND s.account_id=$2 AND s.revoked_at IS NULL AND s.expires_at>now() AND a.status='ACTIVE'`, p.Session, p.Account).Scan(&p.StepUpAt, &p.StepMethod, &selected)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.New(http.StatusUnauthorized, "SESSION_REVOKED", "The session has ended. Sign in again.")
		}
		if err != nil {
			return err
		}
	}
	var denied []string
	var expires *time.Time
	err := q.QueryRow(c, `SELECT w.id,w.kind,w.firm_id,m.id,m.version,m.roles,m.expires_at,coalesce(f.denied_permissions,'{}')
		FROM workspaces w JOIN workspace_memberships m ON m.workspace_id=w.id AND m.account_id=$1 AND m.state='ACTIVE' LEFT JOIN firms f ON f.id=w.firm_id
		WHERE w.state='ACTIVE' AND (w.id=$2 OR $2::uuid IS NULL AND w.kind='PERSONAL' AND w.account_id=$1)`, p.Account, selected).
		Scan(&p.Workspace, &p.Kind, &p.Firm, &p.Membership, &p.MemberVer, &p.Roles, &expires, &denied)
	switch {
	case errors.Is(err, pgx.ErrNoRows) || err == nil && expires != nil && !c.Now().Before(*expires):
		// Account-level routes stay reachable so another workspace can be
		// chosen; everything else is denied until the caller switches.
		p.Workspace, p.Membership, p.Roles = ids.Nil, ids.Nil, nil
	case err != nil:
		return err
	default:
		p.Permissions = permissionsFor(p.Kind, p.Roles, denied)
	}
	c.P = p
	return nil
}

func (c *C) authorize() error {
	r := c.route
	if r.Permission != "" {
		if c.P.Workspace.IsZero() {
			return apperrors.New(http.StatusForbidden, "WORKSPACE_ACCESS_REVOKED", "Your access to this workspace has ended. Choose another workspace.")
		}
		if !c.P.Can(r.Permission) {
			return apperrors.PermissionDenied("Your role in this workspace does not allow this action (" + r.Permission + ").")
		}
	}
	if r.StepUp {
		return c.RequireStepUp(r.MFA)
	}
	return nil
}

// RequireStepUp checks a recent step-up; mfa additionally requires that it
// was proved with the enrolled second factor.
func (c *C) RequireStepUp(mfa bool) error {
	if c.P.StepUpAt == nil || c.Now().Sub(*c.P.StepUpAt) > StepUpTTL {
		return apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Confirm it is you before this action.")
	}
	if mfa && c.P.StepMethod != "TOTP" && c.P.StepMethod != "RECOVERY_CODE" {
		return apperrors.New(http.StatusForbidden, "MFA_REQUIRED", "This action requires your authenticator app.")
	}
	return nil
}

// Require checks an additional workspace permission.
func (c *C) Require(permission string) error {
	if !c.P.Can(permission) {
		return apperrors.PermissionDenied("Your role in this workspace does not allow this action (" + permission + ").")
	}
	return nil
}
