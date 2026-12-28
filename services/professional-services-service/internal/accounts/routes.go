package accounts

import (
	"encoding/base32"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/passwords"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// Routes declares the identity API.
func (m *Module) Routes() []core.Route {
	const post, get, del = http.MethodPost, http.MethodGet, http.MethodDelete
	none := core.Status(http.StatusNoContent)
	return core.Tagged("Identity",
		core.Plain(post, "/auth/register", "", "Create a professional account; a code is emailed to confirm it", m.register, core.Anonymous(), core.Status(http.StatusCreated)),
		core.Plain(post, "/auth/verify-email", "", "Confirm the email address and sign in", m.verifyEmail, core.Anonymous()),
		core.Plain(post, "/auth/resend-verification", "", "Send another confirmation code", m.resend, core.Anonymous()),
		core.Plain(post, "/auth/login", "", "Sign in with email and password", m.login, core.Anonymous()),
		core.Plain(post, "/auth/mfa/verify", "", "Finish signing in with the second factor", m.loginMFA, core.Anonymous()),
		core.Plain(post, "/auth/refresh", "", "Rotate the refresh token", m.refresh, core.Anonymous()),
		core.Plain(post, "/auth/password/forgot", "", "Email a password reset code", m.forgot, core.Anonymous()),
		core.Plain(post, "/auth/password/reset", "", "Set a new password and end every session", m.reset, core.Anonymous()),
		core.Plain(get, "/me", "", "The signed-in account, its workspaces and permissions", m.me),
		core.Post("/me", "", "Change the display name, language or timezone", m.updateMe),
		core.Plain(post, "/auth/logout", "", "End every session of the account", m.logout, none),
		core.Plain(get, "/auth/sessions", "", "List live sessions", m.listSessions),
		core.Plain(del, "/auth/sessions/{id}", "", "End one session", m.revokeSession, none),
		core.Plain(get, "/auth/devices", "", "List known devices", m.listDevices),
		core.Plain(del, "/auth/devices/{id}", "", "Revoke a device and its sessions", m.revokeDevice, none),
		core.Get("/auth/security-events", "", "List security events", func(c *core.C) (core.Page[SecurityEvent], error) {
			return core.List[SecurityEvent](c, "account_security_events", "account_id=$1", c.P.Account)
		}, core.Paging()),
		core.Plain(post, "/auth/step-up", "", "Confirm it is you before sensitive work", m.stepUp),
		core.Plain(post, "/auth/mfa/enrol", "", "Start enrolling an authenticator app", m.enrol, core.StepUp()),
		core.Plain(post, "/auth/mfa/confirm", "", "Confirm the authenticator app and receive recovery codes", m.confirmMFA),
		core.Plain(post, "/auth/mfa/recovery-codes", "", "Replace the recovery codes", m.newRecoveryCodes, core.MFA()),
		core.Plain(post, "/auth/mfa/disable", "", "Remove the second factor", m.disableMFA, core.MFA(), none),
		core.Plain(post, "/auth/password/change", "", "Change the password and end other sessions", m.changePassword, core.StepUp(), none),
		core.Plain(post, "/auth/email/change", "", "Send a code to a new email address", m.changeEmail, core.StepUp()),
		core.Plain(post, "/auth/email/confirm", "", "Confirm the new email address and end other sessions", m.confirmEmail),
		core.Post("/account/close", "", "Close the account; records that must be kept stay", m.close, core.StepUp()),
	)
}

// Registration is the sign-up request.
type Registration struct {
	Email       string `json:"email" schema:"required,format=email"`
	Password    string `json:"password" schema:"required,max=256"`
	DisplayName string `json:"display_name" schema:"required,min=2,max=120"`
	Timezone    string `json:"timezone" schema:"format=timezone"`
	Locale      string `json:"locale" schema:"format=language"`
}

// AccountView is an account as its owner sees it.
type AccountView struct {
	ID          ids.ID   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Roles       []string `json:"roles"`
	Status      string   `json:"status"`
}

func (m *Module) register(c *core.C, in Registration) (AccountView, error) {
	var v AccountView
	if m.e.Notification == nil {
		return v, core.Unavailable("Email confirmation")
	}
	cl, err := m.limit(c, "register")
	if err != nil {
		return v, err
	}
	if err = passwords.DefaultPolicy.Validate(in.Password); err != nil {
		return v, apperrors.InvalidRequest("The password does not meet the platform policy.")
	}
	email := normal(in.Email)
	hash, err := m.hasher.Hash(c, in.Password)
	if err != nil {
		return v, err
	}
	if in.Timezone == "" {
		in.Timezone = "Africa/Lagos"
	}
	if in.Locale == "" {
		in.Locale = "en"
	}
	v = AccountView{ID: ids.New(), Email: email, DisplayName: strings.TrimSpace(in.DisplayName), Roles: []string{m.role}, Status: "PENDING_VERIFICATION"}
	send := func() {}
	err = c.InTx(func() error {
		n, err := c.Exec(`INSERT INTO domain_accounts(id,email,password_hash,display_name,roles,status,locale,timezone) VALUES($1,$2,$3,$4,$5,'PENDING_VERIFICATION',$6,$7) ON CONFLICT DO NOTHING`, v.ID, email, hash, v.DisplayName, v.Roles, in.Locale, in.Timezone)
		if err != nil {
			return err
		}
		if n == 0 {
			var id ids.ID
			var status string
			if _, err = c.Scan([]any{&id, &status}, `SELECT id,status FROM domain_accounts WHERE email=$1 FOR UPDATE`, email); err != nil {
				return err
			}
			if status != "PENDING_VERIFICATION" {
				// The same answer as a new registration; the owner is told.
				copy(v.ID[:6], id[:6])
				h := security.HMACSHA256Hex(m.codeKey, []byte("decoy|"+id.String()))
				copy(v.ID[9:], h)
				send = func() {
					m.alert(id, email, "Someone tried to create an account with your email address", "ps-register-attempt:"+id.String()+":"+c.Now().Format(time.DateOnly))
				}
				return m.event(c, c.Tx, id, "REGISTRATION_ATTEMPT", nil, cl, nil)
			}
			v.ID = id
			if _, err = c.Exec(`UPDATE domain_accounts SET password_hash=$2,display_name=$3,version=version+1,updated_at=now() WHERE id=$1`, id, hash, v.DisplayName); err != nil {
				return err
			}
		} else {
			c.Audit("account.registered", "account", v.ID, map[string]any{"roles": v.Roles})
			if err = c.Emit(AccountRegistered, "account", v.ID, map[string]any{"account_id": v.ID, "roles": v.Roles}); err != nil {
				return err
			}
		}
		send, err = m.issue(c, c.Tx, v.ID, "CONFIRM_EMAIL", email, nil)
		return err
	})
	if err == nil {
		send()
	}
	return v, err
}

// Confirmation confirms an address. The password is required again, so a
// code requested by somebody else for the same address cannot activate a
// password its owner did not choose.
type Confirmation struct {
	Email    string `json:"email" schema:"required,format=email"`
	Password string `json:"password" schema:"required,max=256"`
	Code     string `json:"code" schema:"required,format=otp"`
}

// Tokens is a signed-in session, or a request for the second factor.
type Tokens struct {
	AccountID        ids.ID      `json:"account_id"`
	AccessToken      string      `json:"access_token,omitempty"`
	AccessExpiresAt  *time.Time  `json:"access_token_expires_at,omitempty"`
	RefreshToken     string      `json:"refresh_token,omitempty"`
	RefreshExpiresAt *time.Time  `json:"refresh_token_expires_at,omitempty"`
	SessionID        *ids.ID     `json:"session_id,omitempty"`
	TokenType        string      `json:"token_type,omitempty"`
	MFARequired      bool        `json:"mfa_required,omitempty"`
	MFAToken         string      `json:"mfa_token,omitempty"`
	Workspaces       []Workspace `json:"workspaces,omitempty"`
}

type identity struct {
	id                         ids.ID
	email, hash, status, title string
	mfa                        bool
}

// check verifies a password in constant shape: unknown addresses, wrong
// passwords and throttled attempts cost and answer the same.
func (m *Module) check(c *core.C, email, password string) (identity, error) {
	email = normal(email)
	key := m.pseudonym("email", email)
	fails, err := m.count(c, "login_failed", key, failWindow, false)
	if err != nil {
		return identity{}, err
	}
	if fails >= failsPerEmail {
		return identity{}, errLimited
	}
	var a identity
	found, err := c.Scan([]any{&a.id, &a.email, &a.hash, &a.status, &a.title, &a.mfa}, `SELECT id,email,password_hash,status,display_name,EXISTS(SELECT 1 FROM auth_factors f WHERE f.account_id=a.id AND f.state='ACTIVE') FROM domain_accounts a WHERE email=$1`, email)
	if err != nil {
		return a, err
	}
	hash := a.hash
	if !found || hash == "" {
		hash = m.dummy
	}
	_, err = m.hasher.Verify(c, password, hash)
	if err == nil && found && a.hash != "" {
		return a, nil
	}
	if err != nil && !errors.Is(err, passwords.ErrMismatch) {
		return a, err
	}
	if _, err = m.count(c, "login_failed", key, failWindow, true); err != nil {
		return a, err
	}
	if found {
		if err = m.event(c, m.e.RT.Pool, a.id, "SIGN_IN_FAILED", nil, m.client(c.R), nil); err != nil {
			return a, err
		}
	}
	return identity{}, errCredentials
}

func (m *Module) verifyEmail(c *core.C, in Confirmation) (Tokens, error) {
	cl, err := m.limit(c, "verify")
	if err != nil {
		return Tokens{}, err
	}
	a, err := m.check(c, in.Email, in.Password)
	if errors.Is(err, errCredentials) || err == nil && a.status != "PENDING_VERIFICATION" {
		return Tokens{}, errCode
	}
	if err != nil {
		return Tokens{}, err
	}
	if _, err = m.consume(c, a.id, "CONFIRM_EMAIL", in.Code, nil); err != nil {
		return Tokens{}, err
	}
	err = c.InTx(func() error {
		n, err := c.Exec(`UPDATE domain_accounts SET status='ACTIVE',email_confirmed_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND status='PENDING_VERIFICATION'`, a.id)
		if err != nil || n == 0 {
			return errors.Join(err, errCode)
		}
		c.Audit("account.confirmed", "account", a.id, nil)
		return m.event(c, c.Tx, a.id, "EMAIL_CONFIRMED", nil, cl, nil)
	})
	if err != nil {
		return Tokens{}, err
	}
	return m.start(c, a, cl)
}

// EmailOnly names an account by address.
type EmailOnly struct {
	Email string `json:"email" schema:"required,format=email"`
}

// Accepted is the answer that never says whether an account exists.
type Accepted struct {
	Message string `json:"message"`
}

func (m *Module) sendTo(c *core.C, email, purpose, status string) (Accepted, error) {
	ok := Accepted{"If the address belongs to an account, a code is on its way."}
	if m.e.Notification == nil {
		return ok, core.Unavailable("Email confirmation")
	}
	if _, err := m.limit(c, purpose); err != nil {
		return ok, err
	}
	send := func() {}
	err := c.InTx(func() error {
		var id ids.ID
		found, err := c.Scan([]any{&id}, `SELECT id FROM domain_accounts WHERE email=$1 AND status=$2 FOR UPDATE`, normal(email), status)
		if err == nil && found {
			send, err = m.issue(c, c.Tx, id, purpose, normal(email), nil)
		}
		return err
	})
	if err == nil {
		send()
	}
	return ok, err
}

func (m *Module) resend(c *core.C, in EmailOnly) (Accepted, error) {
	return m.sendTo(c, in.Email, "CONFIRM_EMAIL", "PENDING_VERIFICATION")
}

func (m *Module) forgot(c *core.C, in EmailOnly) (Accepted, error) {
	return m.sendTo(c, in.Email, "RESET_PASSWORD", "ACTIVE")
}

// Login is the sign-in request.
type Login struct {
	Email    string `json:"email" schema:"required,max=254"`
	Password string `json:"password" schema:"required,max=256"`
}

func (m *Module) login(c *core.C, in Login) (Tokens, error) {
	cl, err := m.limit(c, "login")
	if err != nil {
		return Tokens{}, err
	}
	a, err := m.check(c, in.Email, in.Password)
	if err != nil {
		return Tokens{}, err
	}
	if a.status == "PENDING_VERIFICATION" {
		return Tokens{}, core.Denied("EMAIL_NOT_CONFIRMED", "Confirm your email address before signing in.")
	}
	if a.status != "ACTIVE" {
		return Tokens{}, errCredentials
	}
	if !a.mfa {
		return m.start(c, a, cl)
	}
	raw := security.RandomToken(32)
	_, err = c.Exec(`INSERT INTO auth_mfa_logins(id,account_id,token_hash,expires_at) VALUES($1,$2,$3,$4)`, ids.New(), a.id, sessions.HashToken(raw), c.Now().Add(mfaLoginTTL))
	return Tokens{AccountID: a.id, MFARequired: true, MFAToken: raw}, err
}

// SecondFactor finishes a sign-in.
type SecondFactor struct {
	Token string `json:"mfa_token" schema:"required,max=100"`
	Code  string `json:"code" schema:"required,max=40"`
}

func (m *Module) loginMFA(c *core.C, in SecondFactor) (Tokens, error) {
	cl, err := m.limit(c, "mfa")
	if err != nil {
		return Tokens{}, err
	}
	var a identity
	var id ids.ID
	found, err := c.Scan([]any{&id, &a.id, &a.email, &a.status}, `UPDATE auth_mfa_logins l SET attempts=attempts+1 FROM domain_accounts a WHERE a.id=l.account_id AND l.token_hash=$1 AND l.consumed_at IS NULL AND l.expires_at>$2 AND l.attempts<5 RETURNING l.id,a.id,a.email,a.status`, sessions.HashToken(in.Token), c.Now())
	if err != nil {
		return Tokens{}, err
	}
	if !found || a.status != "ACTIVE" {
		return Tokens{}, errCredentials
	}
	method, err := m.factor(c, a.id, in.Code)
	if err != nil {
		return Tokens{}, err
	}
	if n, err := c.Exec(`UPDATE auth_mfa_logins SET consumed_at=now() WHERE id=$1 AND consumed_at IS NULL`, id); err != nil || n == 0 {
		return Tokens{}, errors.Join(err, errCredentials)
	}
	t, err := m.start(c, a, cl)
	if err == nil {
		_, err = c.Exec(`UPDATE auth_sessions SET mfa_at=now(),step_up_at=$2,step_up_method=$3 WHERE id=$1`, t.SessionID, c.Now(), method)
	}
	return t, err
}

// factor checks a TOTP code (never twice) or a one-time recovery code.
func (m *Module) factor(c *core.C, account ids.ID, code string) (string, error) {
	if m.sealer == nil {
		return "", errMFA
	}
	code = strings.TrimSpace(code)
	method := ""
	run := func() error {
		var id ids.ID
		var key string
		var sealed []byte
		found, err := c.Scan([]any{&id, &key, &sealed}, `SELECT id,secret_key_id,secret_sealed FROM auth_factors WHERE account_id=$1 AND state='ACTIVE' FOR UPDATE`, account)
		if err != nil || !found {
			return errors.Join(err, errCode)
		}
		if len(code) != 6 {
			n, err := c.Exec(`UPDATE auth_recovery_codes SET used_at=now() WHERE factor_id=$1 AND code_hash=$2 AND used_at IS NULL`, id, m.hashCode("RECOVERY", account, strings.ToUpper(strings.ReplaceAll(code, "-", ""))))
			if err != nil || n == 0 {
				return errors.Join(err, errCode)
			}
			method = "RECOVERY_CODE"
			return m.event(c, c.Tx, account, "RECOVERY_CODE_USED", nil, client{}, nil)
		}
		secret, err := m.sealer.Open(key, sealed, []byte(account.String()))
		if err != nil {
			return errMFA.WithCause(err)
		}
		step, err := totp.Verify(secret, code, c.Now())
		if err != nil {
			return errCode
		}
		n, err := c.Exec(`UPDATE auth_factors SET last_step=$2 WHERE id=$1 AND last_step<$2`, id, step)
		if err != nil || n == 0 {
			return errors.Join(err, errCode)
		}
		method = "TOTP"
		return nil
	}
	key := m.pseudonym("factor", account.String())
	fails, err := m.count(c, "factor_failed", key, failWindow, false)
	if err != nil {
		return "", err
	}
	if fails >= failsPerEmail {
		return "", errLimited
	}
	err = c.InTx(run)
	if errors.Is(err, errCode) {
		if _, cerr := m.count(c, "factor_failed", key, failWindow, true); cerr != nil {
			return "", cerr
		}
	}
	return method, err
}

func (m *Module) start(c *core.C, a identity, cl client) (Tokens, error) {
	var device ids.ID
	var fresh, revoked bool
	if _, err := c.Scan([]any{&device, &fresh, &revoked}, `WITH old AS (SELECT revoked_at FROM auth_devices WHERE account_id=$2 AND device_key_hash=$3)
		INSERT INTO auth_devices(id,account_id,device_key_hash,name,platform) VALUES($1,$2,$3,$4,$5) ON CONFLICT (account_id,device_key_hash) DO UPDATE SET last_seen_at=now(),revoked_at=NULL
		RETURNING id,xmax=0,coalesce((SELECT revoked_at IS NOT NULL FROM old),false)`, ids.New(), a.id, cl.device, cl.name, cl.platform); err != nil {
		return Tokens{}, err
	}
	issued, err := m.sessions.Start(c, a.id, sessions.Device{DeviceID: device.String(), UserAgent: cl.agent, IPAddress: cl.ip})
	if err != nil {
		return Tokens{}, err
	}
	kind := "SIGNED_IN"
	if fresh || revoked {
		kind = "SIGNED_IN_NEW_DEVICE"
		m.alert(a.id, a.email, "New sign-in to your CosmicForge professional account", "ps-new-device:"+issued.Session.ID.String())
	}
	if err = m.event(c, m.e.RT.Pool, a.id, kind, &issued.Session.ID, cl, nil); err != nil {
		return Tokens{}, err
	}
	return m.tokens(c, a.id, issued)
}

func (m *Module) tokens(c *core.C, account ids.ID, issued sessions.Issued) (Tokens, error) {
	token, claims, err := m.issuer.Issue(auth.IssueRequest{Subject: account, SessionID: issued.Session.ID})
	if err != nil {
		return Tokens{}, err
	}
	w, err := Workspaces(c, account)
	expires := claims.ExpiresAt.Time()
	return Tokens{AccountID: account, AccessToken: token, AccessExpiresAt: &expires, RefreshToken: issued.RawToken, RefreshExpiresAt: &issued.TokenExpiresAt, SessionID: &issued.Session.ID, TokenType: "Bearer", Workspaces: w}, err
}

// Refresh carries a refresh token.
type Refresh struct {
	RefreshToken string `json:"refresh_token" schema:"required,max=200"`
}

func (m *Module) refresh(c *core.C, in Refresh) (Tokens, error) {
	issued, err := m.sessions.Refresh(c, in.RefreshToken)
	bad := apperrors.New(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "The refresh token is invalid, expired or already used.")
	if err != nil {
		return Tokens{}, bad.WithCause(err)
	}
	live, err := c.Exists(`domain_accounts WHERE id=$1 AND status='ACTIVE'`, issued.Session.Subject)
	if err != nil || !live {
		return Tokens{}, errors.Join(err, bad)
	}
	return m.tokens(c, issued.Session.Subject, issued)
}

// Reset sets a new password with an emailed code.
type Reset struct {
	Email       string `json:"email" schema:"required,format=email"`
	Code        string `json:"code" schema:"required,format=otp"`
	NewPassword string `json:"new_password" schema:"required,max=256"`
}

func (m *Module) reset(c *core.C, in Reset) (Accepted, error) {
	cl, err := m.limit(c, "reset")
	if err != nil {
		return Accepted{}, err
	}
	if passwords.DefaultPolicy.Validate(in.NewPassword) != nil {
		return Accepted{}, apperrors.InvalidRequest("The password does not meet the platform policy.")
	}
	var id ids.ID
	found, err := c.Scan([]any{&id}, `SELECT id FROM domain_accounts WHERE email=$1 AND status='ACTIVE'`, normal(in.Email))
	if err != nil || !found {
		return Accepted{}, errors.Join(err, errCode)
	}
	if _, err = m.consume(c, id, "RESET_PASSWORD", in.Code, nil); err != nil {
		return Accepted{}, err
	}
	if err = m.setPassword(c, id, in.NewPassword, ids.Nil, "PASSWORD_RESET", cl); err != nil {
		return Accepted{}, err
	}
	m.alert(id, normal(in.Email), "Your password was reset and every session was ended", "ps-password-reset:"+ids.New().String())
	return Accepted{"Your password was changed. Sign in again."}, nil
}

func (m *Module) setPassword(c *core.C, id ids.ID, password string, keep ids.ID, kind string, cl client) error {
	hash, err := m.hasher.Hash(c, password)
	if err != nil {
		return err
	}
	return c.InTx(func() error {
		if _, err := c.Exec(`UPDATE domain_accounts SET password_hash=$2,version=version+1,updated_at=now() WHERE id=$1`, id, hash); err != nil {
			return err
		}
		if err := m.endOthers(c, id, keep, kind); err != nil {
			return err
		}
		c.Audit("account.password_changed", "account", id, nil)
		return m.event(c, c.Tx, id, kind, nil, cl, nil)
	})
}

func (m *Module) endOthers(c *core.C, account, keep ids.ID, reason string) error {
	_, err := c.Exec(`UPDATE auth_sessions SET revoked_at=now(),revoke_reason=$3 WHERE account_id=$1 AND id<>$2 AND revoked_at IS NULL`, account, keep, reason)
	if err == nil {
		_, err = c.Exec(`UPDATE auth_mfa_logins SET consumed_at=now() WHERE account_id=$1 AND consumed_at IS NULL`, account)
	}
	return err
}

// Workspace is a context the account may act in.
type Workspace struct {
	ID           ids.ID     `json:"id"`
	Kind         string     `json:"kind"`
	Name         string     `json:"name"`
	FirmID       *ids.ID    `json:"firm_id"`
	FirmState    *string    `json:"firm_state"`
	MembershipID ids.ID     `json:"membership_id"`
	Roles        []string   `json:"roles"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

// Workspaces lists the live contexts of an account.
func Workspaces(c *core.C, account ids.ID) ([]Workspace, error) {
	return core.All[Workspace](c, `(SELECT w.id,w.kind,w.name,w.firm_id,f.state AS firm_state,m.id AS membership_id,m.roles,m.expires_at FROM workspace_memberships m JOIN workspaces w ON w.id=m.workspace_id LEFT JOIN firms f ON f.id=w.firm_id
		WHERE m.account_id=$1 AND m.state='ACTIVE' AND w.state='ACTIVE' AND (m.expires_at IS NULL OR m.expires_at>now())) x ORDER BY kind DESC,name,id`, account)
}

// Me is the signed-in professional.
type Me struct {
	AccountView
	Timezone            string        `json:"timezone"`
	Locale              string        `json:"locale"`
	MFAEnabled          bool          `json:"mfa_enabled"`
	RecoveryCodesLeft   int           `json:"recovery_codes_left"`
	StepUpUntil         *time.Time    `json:"step_up_until"`
	WorkspaceID         *ids.ID       `json:"workspace_id"`
	WorkspaceKind       string        `json:"workspace_kind"`
	Permissions         []string      `json:"permissions"`
	Workspaces          []Workspace   `json:"workspaces"`
	ActiveRestrictions  []Restriction `json:"active_restrictions"`
	CurrentMembershipID *ids.ID       `json:"membership_id"`
}

// Restriction is an active limit on the account.
type Restriction struct {
	Scope      string     `json:"scope"`
	TargetID   ids.ID     `json:"target_id"`
	Effect     string     `json:"effect"`
	ReasonCode string     `json:"reason_code"`
	ExpiresAt  *time.Time `json:"expires_at"`
}

func (m *Module) me(c *core.C, _ core.None) (Me, error) {
	v := Me{AccountView: AccountView{ID: c.P.Account, Email: c.P.Email, DisplayName: c.P.Name}, Permissions: []string{}, WorkspaceKind: c.P.Kind}
	if _, err := c.Scan([]any{&v.Roles, &v.Status, &v.Timezone, &v.Locale, &v.MFAEnabled, &v.RecoveryCodesLeft}, `SELECT a.roles,a.status,a.timezone,a.locale,f.id IS NOT NULL,(SELECT count(*) FROM auth_recovery_codes r WHERE r.factor_id=f.id AND r.used_at IS NULL)::int FROM domain_accounts a LEFT JOIN auth_factors f ON f.account_id=a.id AND f.state='ACTIVE' WHERE a.id=$1`, c.P.Account); err != nil {
		return v, err
	}
	if c.P.StepUpAt != nil {
		if until := c.P.StepUpAt.Add(core.StepUpTTL); until.After(c.Now()) {
			v.StepUpUntil = &until
		}
	}
	if !c.P.Workspace.IsZero() {
		v.WorkspaceID, v.CurrentMembershipID = &c.P.Workspace, &c.P.Membership
	}
	for p, ok := range c.P.Permissions {
		if ok {
			v.Permissions = append(v.Permissions, p)
		}
	}
	core.SortStrings(v.Permissions)
	var err error
	if v.Workspaces, err = Workspaces(c, c.P.Account); err != nil {
		return v, err
	}
	v.ActiveRestrictions, err = core.All[Restriction](c, `restrictions WHERE state='ACTIVE' AND (expires_at IS NULL OR expires_at>now()) AND (target_id=$1 OR target_id IN (SELECT id FROM credentials WHERE account_id=$1)) ORDER BY id`, c.P.Account)
	if len(v.ActiveRestrictions) > 0 {
		for _, r := range v.ActiveRestrictions {
			if r.Scope == "ACCOUNT" {
				v.Status = "RESTRICTED"
			}
		}
	}
	return v, err
}

// Preferences changes how the account is addressed.
type Preferences struct {
	DisplayName string `json:"display_name" schema:"min=2,max=120"`
	Timezone    string `json:"timezone" schema:"format=timezone"`
	Locale      string `json:"locale" schema:"format=language"`
}

func (m *Module) updateMe(c *core.C, in Preferences) (AccountView, error) {
	v := AccountView{}
	_, err := c.Scan([]any{&v.ID, &v.Email, &v.DisplayName, &v.Roles, &v.Status}, `UPDATE domain_accounts SET display_name=coalesce(nullif($2,''),display_name),timezone=coalesce(nullif($3,''),timezone),locale=coalesce(nullif($4,''),locale),version=version+1,updated_at=now() WHERE id=$1 RETURNING id,email,display_name,roles,status`, c.P.Account, strings.TrimSpace(in.DisplayName), in.Timezone, in.Locale)
	if err == nil {
		_, err = c.Exec(`UPDATE workspaces SET name=$2,updated_at=now() WHERE account_id=$1`, v.ID, v.DisplayName)
	}
	c.Audit("account.updated", "account", v.ID, nil)
	return v, err
}

func (m *Module) logout(c *core.C, _ core.None) (core.None, error) {
	return core.None{}, m.sessions.RevokeAll(c, c.P.Account, sessions.ReasonLogout)
}

// SessionView is one live session.
type SessionView struct {
	ID              ids.ID     `json:"id"`
	DeviceName      string     `json:"device_name"`
	Platform        string     `json:"platform"`
	UserAgent       *string    `json:"user_agent"`
	WorkspaceID     *ids.ID    `json:"workspace_id"`
	CreatedAt       time.Time  `json:"created_at"`
	LastRefreshedAt time.Time  `json:"last_refreshed_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	Current         bool       `json:"current" db:"-"`
	StepUpAt        *time.Time `json:"step_up_at"`
}

// Items is a complete, naturally small list.
type Items[T any] struct {
	Items []T `json:"items"`
}

func (m *Module) listSessions(c *core.C, _ core.None) (Items[SessionView], error) {
	list, err := core.All[SessionView](c, `(SELECT s.id,coalesce(d.name,'') AS device_name,coalesce(d.platform,'') AS platform,s.user_agent,s.workspace_id,s.created_at,s.last_refreshed_at,s.expires_at,s.step_up_at FROM auth_sessions s LEFT JOIN auth_devices d ON d.id=s.device_id WHERE s.account_id=$1 AND s.revoked_at IS NULL AND s.expires_at>now()) x ORDER BY created_at DESC LIMIT 200`, c.P.Account)
	for i := range list {
		list[i].Current = list[i].ID == c.P.Session
	}
	return Items[SessionView]{list}, err
}

func (m *Module) revokeSession(c *core.C, _ core.None) (core.None, error) {
	own, err := c.Exists(`auth_sessions WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`, c.ID("id"), c.P.Account)
	if err != nil || !own {
		return core.None{}, errors.Join(err, core.Missing("session"))
	}
	return core.None{}, m.sessions.Revoke(c, c.ID("id"), "USER_REVOKED")
}

// Device is a browser or phone the account signed in from.
type Device struct {
	ID          ids.ID    `json:"id"`
	Name        string    `json:"name"`
	Platform    string    `json:"platform"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

func (m *Module) listDevices(c *core.C, _ core.None) (Items[Device], error) {
	list, err := core.All[Device](c, `auth_devices WHERE account_id=$1 AND revoked_at IS NULL ORDER BY last_seen_at DESC LIMIT 200`, c.P.Account)
	return Items[Device]{list}, err
}

func (m *Module) revokeDevice(c *core.C, _ core.None) (core.None, error) {
	return core.None{}, c.InTx(func() error {
		n, err := c.Exec(`UPDATE auth_devices SET revoked_at=now() WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`, c.ID("id"), c.P.Account)
		if err != nil {
			return err
		}
		if n == 0 {
			return core.Missing("device")
		}
		if _, err = c.Exec(`UPDATE auth_sessions SET revoked_at=now(),revoke_reason='DEVICE_REVOKED' WHERE device_id=$1 AND revoked_at IS NULL`, c.ID("id")); err != nil {
			return err
		}
		return m.event(c, c.Tx, c.P.Account, "DEVICE_REVOKED", nil, m.client(c.R), map[string]any{"device_id": c.ID("id")})
	})
}

// SecurityEvent is an append-only account history entry.
type SecurityEvent struct {
	ID        ids.ID         `json:"id"`
	Kind      string         `json:"kind"`
	SessionID *ids.ID        `json:"session_id"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

// StepUp proves the person again. Accounts with a second factor must use it.
type StepUp struct {
	Password string `json:"password" schema:"max=256"`
	Code     string `json:"code" schema:"max=40"`
}

// StepUpResult says how long sensitive work is allowed.
type StepUpResult struct {
	Method string    `json:"method"`
	Until  time.Time `json:"until"`
}

func (m *Module) stepUp(c *core.C, in StepUp) (StepUpResult, error) {
	if c.P.Session.IsZero() {
		return StepUpResult{}, errSession
	}
	var mfa bool
	if _, err := c.Scan([]any{&mfa}, `SELECT EXISTS(SELECT 1 FROM auth_factors WHERE account_id=$1 AND state='ACTIVE')`, c.P.Account); err != nil {
		return StepUpResult{}, err
	}
	method := "PASSWORD"
	var err error
	if mfa {
		method, err = m.factor(c, c.P.Account, in.Code)
	} else {
		_, err = m.check(c, c.P.Email, in.Password)
	}
	if err != nil {
		return StepUpResult{}, err
	}
	now := c.Now()
	if _, err = c.Exec(`UPDATE auth_sessions SET step_up_at=$2,step_up_method=$3 WHERE id=$1`, c.P.Session, now, method); err == nil {
		err = m.event(c, m.e.RT.Pool, c.P.Account, "STEP_UP", &c.P.Session, m.client(c.R), map[string]any{"method": method})
	}
	return StepUpResult{method, now.Add(core.StepUpTTL)}, err
}

// Enrolment is shown once.
type Enrolment struct {
	Secret string `json:"secret"`
	URI    string `json:"otpauth_uri"`
}

func (m *Module) enrol(c *core.C, _ core.None) (Enrolment, error) {
	if m.sealer == nil {
		return Enrolment{}, errMFA
	}
	secret := totp.NewSecret()
	err := c.InTx(func() error {
		if on, err := c.Exists(`auth_factors WHERE account_id=$1 AND state='ACTIVE'`, c.P.Account); err != nil || on {
			return errors.Join(err, core.Refuse("MFA_ALREADY_ENABLED", "Disable the current authenticator app first."))
		}
		if _, err := c.Exec(`UPDATE auth_factors SET state='REMOVED',removed_at=now() WHERE account_id=$1 AND state='PENDING'`, c.P.Account); err != nil {
			return err
		}
		_, err := c.Exec(`INSERT INTO auth_factors(id,account_id,state,secret_key_id,secret_sealed) VALUES($1,$2,'PENDING',$3,$4)`, ids.New(), c.P.Account, m.sealer.KeyID(), m.sealer.Seal(secret, []byte(c.P.Account.String())))
		return err
	})
	return Enrolment{totp.Encode(secret), totp.URI("CosmicForge Professional", c.P.Email, secret)}, err
}

// Code carries a one-time code.
type Code struct {
	Code string `json:"code" schema:"required,format=otp"`
}

// RecoveryCodes are shown once.
type RecoveryCodes struct {
	Codes []string `json:"recovery_codes"`
}

func (m *Module) confirmMFA(c *core.C, in Code) (RecoveryCodes, error) {
	if m.sealer == nil {
		return RecoveryCodes{}, errMFA
	}
	var out RecoveryCodes
	err := c.InTx(func() error {
		var id ids.ID
		var key string
		var sealed []byte
		found, err := c.Scan([]any{&id, &key, &sealed}, `SELECT id,secret_key_id,secret_sealed FROM auth_factors WHERE account_id=$1 AND state='PENDING' AND created_at>now()-interval '15 minutes' FOR UPDATE`, c.P.Account)
		if err != nil || !found {
			return errors.Join(err, errCode)
		}
		secret, err := m.sealer.Open(key, sealed, []byte(c.P.Account.String()))
		if err != nil {
			return errMFA.WithCause(err)
		}
		step, err := totp.Verify(secret, in.Code, c.Now())
		if err != nil {
			return errCode
		}
		if _, err = c.Exec(`UPDATE auth_factors SET state='ACTIVE',confirmed_at=now(),last_step=$2 WHERE id=$1`, id, step); err != nil {
			return err
		}
		if out, err = m.recoveryCodes(c, id); err != nil {
			return err
		}
		if _, err = c.Exec(`UPDATE auth_sessions SET step_up_at=$2,step_up_method='TOTP',mfa_at=now() WHERE id=$1`, c.P.Session, c.Now()); err != nil {
			return err
		}
		c.Audit("account.mfa_enabled", "account", c.P.Account, nil)
		return m.event(c, c.Tx, c.P.Account, "MFA_ENABLED", &c.P.Session, m.client(c.R), nil)
	})
	if err == nil {
		m.alert(c.P.Account, c.P.Email, "Second-factor sign-in was turned on", "ps-mfa-on:"+ids.New().String())
	}
	return out, err
}

func (m *Module) recoveryCodes(c *core.C, factor ids.ID) (RecoveryCodes, error) {
	var out RecoveryCodes
	if _, err := c.Exec(`UPDATE auth_recovery_codes SET used_at=now() WHERE account_id=$1 AND used_at IS NULL`, c.P.Account); err != nil {
		return out, err
	}
	for range 10 {
		s := base32.StdEncoding.EncodeToString(security.RandomBytes(10))
		out.Codes = append(out.Codes, s[:4]+"-"+s[4:8]+"-"+s[8:12]+"-"+s[12:])
		if _, err := c.Exec(`INSERT INTO auth_recovery_codes(id,factor_id,account_id,code_hash) VALUES($1,$2,$3,$4)`, ids.New(), factor, c.P.Account, m.hashCode("RECOVERY", c.P.Account, s)); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (m *Module) newRecoveryCodes(c *core.C, _ core.None) (out RecoveryCodes, err error) {
	err = c.InTx(func() error {
		var id ids.ID
		found, err := c.Scan([]any{&id}, `SELECT id FROM auth_factors WHERE account_id=$1 AND state='ACTIVE' FOR UPDATE`, c.P.Account)
		if err != nil || !found {
			return errors.Join(err, core.Missing("second factor"))
		}
		if out, err = m.recoveryCodes(c, id); err != nil {
			return err
		}
		return m.event(c, c.Tx, c.P.Account, "RECOVERY_CODES_REPLACED", &c.P.Session, m.client(c.R), nil)
	})
	return out, err
}

func (m *Module) disableMFA(c *core.C, _ core.None) (core.None, error) {
	err := c.InTx(func() error {
		n, err := c.Exec(`UPDATE auth_factors SET state='REMOVED',removed_at=now() WHERE account_id=$1 AND state='ACTIVE'`, c.P.Account)
		if err != nil || n == 0 {
			return errors.Join(err, core.Missing("second factor"))
		}
		if err = m.endOthers(c, c.P.Account, c.P.Session, "MFA_DISABLED"); err != nil {
			return err
		}
		c.Audit("account.mfa_disabled", "account", c.P.Account, nil)
		return m.event(c, c.Tx, c.P.Account, "MFA_DISABLED", &c.P.Session, m.client(c.R), nil)
	})
	if err == nil {
		m.alert(c.P.Account, c.P.Email, "Second-factor sign-in was turned off", "ps-mfa-off:"+ids.New().String())
	}
	return core.None{}, err
}

// PasswordChange replaces the password.
type PasswordChange struct {
	NewPassword string `json:"new_password" schema:"required,max=256"`
}

func (m *Module) changePassword(c *core.C, in PasswordChange) (core.None, error) {
	if passwords.DefaultPolicy.Validate(in.NewPassword) != nil {
		return core.None{}, apperrors.InvalidRequest("The password does not meet the platform policy.")
	}
	err := m.setPassword(c, c.P.Account, in.NewPassword, c.P.Session, "PASSWORD_CHANGED", m.client(c.R))
	if err == nil {
		m.alert(c.P.Account, c.P.Email, "Your password was changed", "ps-password-changed:"+ids.New().String())
	}
	return core.None{}, err
}

func (m *Module) changeEmail(c *core.C, in EmailOnly) (Accepted, error) {
	if m.e.Notification == nil {
		return Accepted{}, core.Unavailable("Email confirmation")
	}
	send, email := func() {}, normal(in.Email)
	err := c.InTx(func() error {
		// The address may already be used; that is only revealed to nobody:
		// confirming then fails like any wrong code.
		used, err := c.Exists(`domain_accounts WHERE email=$1`, email)
		if err != nil || used {
			return err
		}
		send, err = m.issue(c, c.Tx, c.P.Account, "EMAIL_CHANGE", email, &c.P.Session)
		return err
	})
	if err == nil {
		send()
	}
	return Accepted{"If the address can be used, a code is on its way to it."}, err
}

func (m *Module) confirmEmail(c *core.C, in Code) (AccountView, error) {
	email, err := m.consume(c, c.P.Account, "EMAIL_CHANGE", in.Code, &c.P.Session)
	if err != nil {
		return AccountView{}, err
	}
	old := c.P.Email
	v := AccountView{}
	err = c.InTx(func() error {
		if _, err := c.Scan([]any{&v.ID, &v.Email, &v.DisplayName, &v.Roles, &v.Status}, `UPDATE domain_accounts SET email=$2,email_confirmed_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM domain_accounts o WHERE o.email=$2) RETURNING id,email,display_name,roles,status`, c.P.Account, email); err != nil {
			return err
		}
		if v.ID.IsZero() {
			return errCode
		}
		if err := m.endOthers(c, c.P.Account, c.P.Session, "EMAIL_CHANGED"); err != nil {
			return err
		}
		c.Audit("account.email_changed", "account", v.ID, nil)
		return m.event(c, c.Tx, v.ID, "EMAIL_CHANGED", &c.P.Session, m.client(c.R), nil)
	})
	if err == nil {
		m.alert(c.P.Account, old, "The email address of your professional account was changed", "ps-email-changed:"+ids.New().String())
	}
	return v, err
}

// Closing gives the reason for closing.
type Closing struct {
	Reason string `json:"reason" schema:"required,min=5,max=500"`
}

// Open lists what the person must finish before the account closes.
func (m *Module) Open(c *core.C) ([]string, error) {
	var personal ids.ID
	if _, err := c.Scan([]any{&personal}, `SELECT id FROM workspaces WHERE account_id=$1`, c.P.Account); err != nil {
		return nil, err
	}
	var blockers []string
	rep, err := c.Exists(`firms WHERE representative_id=$1 AND state<>'CLOSED'`, c.P.Account)
	if err != nil {
		return nil, err
	}
	if rep {
		blockers = append(blockers, "You represent an open firm. Complete a succession or close the firm first.")
	}
	for _, b := range m.Blockers {
		more, err := b(c, []ids.ID{personal})
		if err != nil {
			return nil, err
		}
		blockers = append(blockers, more...)
	}
	return blockers, nil
}

func (m *Module) close(c *core.C, in Closing) (AccountView, error) {
	if _, err := c.Exec(`SELECT 1 FROM workspaces WHERE account_id=$1 FOR UPDATE`, c.P.Account); err != nil {
		return AccountView{}, err
	}
	blockers, err := m.Open(c)
	if err != nil {
		return AccountView{}, err
	}
	if len(blockers) > 0 {
		return AccountView{}, core.Refuse("OPEN_OBLIGATIONS", strings.Join(blockers, " "))
	}
	// Firms keep their records; a mandate the person led waits for a new lead.
	type place struct {
		WorkspaceID ids.ID `json:"workspace_id"`
	}
	others, err := core.All[place](c, `workspace_memberships WHERE account_id=$1 AND state IN ('ACTIVE','SUSPENDED') AND workspace_id IN (SELECT id FROM workspaces WHERE account_id IS DISTINCT FROM $1) ORDER BY workspace_id`, c.P.Account)
	if err != nil {
		return AccountView{}, err
	}
	for _, o := range others {
		if err = m.Left(c, o.WorkspaceID, c.P.Account); err != nil {
			return AccountView{}, err
		}
	}
	for _, q := range []string{
		`UPDATE workspace_memberships m SET state='REVOKED',ended_reason='ACCOUNT_CLOSED',version=version+1,updated_at=now() FROM workspaces w WHERE w.id=m.workspace_id AND w.account_id=$1 AND m.account_id<>$1 AND m.state IN ('ACTIVE','SUSPENDED')`,
		`UPDATE assistants SET state='ENDED',version=version+1,updated_at=now() WHERE (principal_id=$1 OR assistant_id=$1) AND state IN ('INVITED','ACTIVE')`,
		`DELETE FROM account_preferences WHERE account_id=$1`,
		`UPDATE workspace_memberships SET state='LEFT',ended_reason='ACCOUNT_CLOSED',version=version+1,updated_at=now() WHERE account_id=$1 AND state IN ('ACTIVE','SUSPENDED')`,
		`UPDATE workspaces SET state='CLOSED',updated_at=now() WHERE account_id=$1`,
		`UPDATE domain_accounts SET status='CLOSED',version=version+1,updated_at=now() WHERE id=$1`,
		`UPDATE auth_sessions SET revoked_at=now(),revoke_reason='ACCOUNT_CLOSED' WHERE account_id=$1 AND revoked_at IS NULL`,
		`UPDATE professional_profiles SET listed=false,version=version+1,updated_at=now() WHERE account_id=$1 AND listed`,
	} {
		if _, err := c.Exec(q, c.P.Account); err != nil {
			return AccountView{}, err
		}
	}
	c.Audit("account.closed", "account", c.P.Account, map[string]any{"reason": in.Reason})
	if err := m.event(c, c.Tx, c.P.Account, "ACCOUNT_CLOSED", nil, m.client(c.R), nil); err != nil {
		return AccountView{}, err
	}
	v := AccountView{ID: c.P.Account, Email: c.P.Email, DisplayName: c.P.Name, Status: "CLOSED", Roles: []string{m.role}}
	return v, c.Emit(AccountStatus, "account", v.ID, map[string]any{"account_id": v.ID, "status": "CLOSED"})
}

var (
	// AccountRegistered keeps the original event of the shared registration.
	AccountRegistered = "professional.account.registered.v1"
	// AccountStatus announces closing or restriction.
	AccountStatus = core.Event("professional.account.status_changed.v1", "account", map[string]any{"account_id": core.UUID, "status": core.Str})
)

func init() {
	core.Existing(AccountRegistered)
}
