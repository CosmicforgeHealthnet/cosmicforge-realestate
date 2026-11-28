package identity

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

// Account types.
const (
	TypeIndependent = "INDEPENDENT_MANAGER"
	TypeCompanyRep  = "COMPANY_REPRESENTATIVE"
	TypeStaff       = "STAFF"
)

type registerInput struct {
	Email           string `json:"email" schema:"required,max=254"`
	DisplayName     string `json:"display_name" schema:"required,min=2,max=120"`
	AccountType     string `json:"account_type" schema:"required,enum=INDEPENDENT_MANAGER|COMPANY_REPRESENTATIVE|STAFF"`
	InvitationToken string `json:"invitation_token,omitempty" schema:"max=128"`
}

type otpRequestInput struct {
	Email string `json:"email" schema:"required,max=254"`
}

type codeInput struct {
	ChallengeID ids.ID `json:"challenge_id" schema:"required"`
	Code        string `json:"code" schema:"required,pattern=^[0-9]{6}$"`
}

type refreshInput struct {
	RefreshToken string `json:"refresh_token" schema:"required"`
}

type emailChangeInput struct {
	NewEmail string `json:"new_email" schema:"required,max=254"`
}

func normalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	return s, err == nil && addr.Address == s && len(s) <= 254
}

func (m *Module) ready() error {
	if m.mailer == nil || m.issuer == nil {
		return apperrors.New(http.StatusServiceUnavailable, "FEATURE_UNAVAILABLE", "Email sign-in is not configured.")
	}
	return nil
}

// register starts passwordless registration. A new address gets a
// PENDING_VERIFICATION account and a REGISTER code; an address that is
// already pending gets a fresh code; any other existing address gets an
// identical decoy response and no code.
func (m *Module) register(w http.ResponseWriter, r *http.Request) {
	var in registerInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	email, ok := normalizeEmail(in.Email)
	name := strings.TrimSpace(in.DisplayName)
	switch {
	case !ok || len(name) < 2 || len(name) > 120:
		httpx.WriteError(w, r, apperrors.InvalidRequest("A valid email and a display name of 2-120 characters are required."))
		return
	case in.AccountType == TypeStaff && in.InvitationToken == "":
		httpx.WriteError(w, r, apperrors.InvalidRequest("Staff accounts are created by accepting a firm invitation."))
		return
	case in.AccountType != TypeIndependent && in.AccountType != TypeCompanyRep && in.AccountType != TypeStaff:
		httpx.WriteError(w, r, apperrors.InvalidRequest("account_type must be INDEPENDENT_MANAGER or COMPANY_REPRESENTATIVE."))
		return
	}
	if in.AccountType == TypeStaff {
		ok := false
		var err error
		if m.staff != nil && len(in.InvitationToken) <= 128 {
			ok, err = m.staff(r.Context(), m.rt.Pool, email, in.InvitationToken)
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if !ok {
			httpx.WriteError(w, r, apperrors.New(http.StatusBadRequest, "INVALID_INVITATION", "The invitation is invalid, expired or for another email address."))
			return
		}
	}
	if err := m.ready(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c := m.clientInfo(r)
	if err := m.limitIP(r.Context(), "register", c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var view ChallengeView
	var code string
	var account ids.ID
	err := database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT id,status FROM domain_accounts WHERE email=$1 FOR UPDATE`, email).Scan(&account, &status)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			account = ids.New()
			if _, err = tx.Exec(ctx, `INSERT INTO domain_accounts(id,email,display_name,roles,status) VALUES($1,$2,$3,$4,'PENDING_VERIFICATION')`, account, email, name, []string{Role}); err != nil {
				if database.IsUniqueViolation(err, "") {
					account = ids.Nil // concurrent registration: decoy
					return nil
				}
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO account_profiles(account_id,account_type) VALUES($1,$2)`, account, in.AccountType); err != nil {
				return err
			}
		case err != nil:
			return err
		case status == "PENDING_VERIFICATION":
			if _, err = tx.Exec(ctx, `UPDATE domain_accounts SET display_name=$2,version=version+1,updated_at=now() WHERE id=$1`, account, name); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE account_profiles SET account_type=$2,version=version+1,updated_at=now() WHERE account_id=$1`, account, in.AccountType); err != nil {
				return err
			}
		default:
			account = ids.Nil // already registered: decoy, no code
			return nil
		}
		view, code, err = m.issue(ctx, tx, newChallenge{accountID: account, purpose: PurposeRegister, email: email, client: c})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if account.IsZero() {
		view = m.decoy(email)
	}
	m.deliver(account, view.ChallengeID, email, code)
	httpx.WriteData(w, http.StatusAccepted, view)
}

func (m *Module) decoy(email string) ChallengeView {
	return ChallengeView{ChallengeID: ids.New(), ExpiresAt: m.rt.Now().Add(m.policy.CodeTTL), DestinationHint: maskEmail(email), ResendAfterSeconds: int(m.policy.ResendCooldown.Seconds())}
}

// requestCode emails a sign-in code to an ACTIVE account (or a registration
// code to one still pending); other addresses get an identical decoy.
func (m *Module) requestCode(w http.ResponseWriter, r *http.Request) {
	var in otpRequestInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		httpx.WriteError(w, r, apperrors.InvalidRequest("A valid email is required."))
		return
	}
	if err := m.ready(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c := m.clientInfo(r)
	if err := m.limitIP(r.Context(), "otp_request", c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var view ChallengeView
	var code string
	var account ids.ID
	err := database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT id,status FROM domain_accounts WHERE email=$1 FOR UPDATE`, email).Scan(&account, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			account = ids.Nil
			return nil
		}
		if err != nil {
			return err
		}
		purpose := PurposeLogin
		switch status {
		case "ACTIVE":
		case "PENDING_VERIFICATION":
			purpose = PurposeRegister
		default:
			account = ids.Nil // suspended or closed: no code
			return nil
		}
		view, code, err = m.issue(ctx, tx, newChallenge{accountID: account, purpose: purpose, email: email, client: c})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if account.IsZero() {
		view = m.decoy(email)
	}
	m.deliver(account, view.ChallengeID, email, code)
	httpx.WriteData(w, http.StatusAccepted, view)
}

// verifyCode exchanges a REGISTER or LOGIN code for tokens. A REGISTER code
// activates the account (email verified) and publishes account.registered.
func (m *Module) verifyCode(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.ChallengeID.ValidateV7() != nil {
		httpx.WriteError(w, r, errInvalidCode)
		return
	}
	if err := m.ready(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c := m.clientInfo(r)
	if err := m.limitIP(r.Context(), "otp_verify", c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ch, err := m.consume(r.Context(), in.ChallengeID, in.Code, PurposeRegister, PurposeLogin)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err = database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var status, email, accountType string
		var roles []string
		if err := tx.QueryRow(ctx, `SELECT a.status,a.email,a.roles,p.account_type FROM domain_accounts a JOIN account_profiles p ON p.account_id=a.id WHERE a.id=$1 FOR UPDATE OF a`, ch.AccountID).
			Scan(&status, &email, &roles, &accountType); err != nil {
			return err
		}
		if email != ch.Email {
			return errInvalidCode // address changed after the code was sent
		}
		if _, err := tx.Exec(ctx, `UPDATE account_profiles SET email_verified_at=coalesce(email_verified_at,now()),
			onboarding_state=CASE WHEN onboarding_state='REGISTERED' THEN 'CONTACT_VERIFIED' ELSE onboarding_state END, version=version+1, updated_at=now() WHERE account_id=$1`, ch.AccountID); err != nil {
			return err
		}
		switch {
		case ch.Purpose == PurposeRegister && status == "PENDING_VERIFICATION":
			if _, err := tx.Exec(ctx, `UPDATE domain_accounts SET status='ACTIVE',version=version+1,updated_at=now() WHERE id=$1`, ch.AccountID); err != nil {
				return err
			}
			ev, err := m.rt.Event(ctx, "property_manager.account.registered.v1", "account", ch.AccountID, map[string]any{"account_id": ch.AccountID, "roles": roles, "account_type": accountType})
			if err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, domainkit.Change{Events: []events.Envelope{ev},
				Audit: &audit.Event{Action: "account.registered", TargetType: "account", TargetID: ch.AccountID, Changes: map[string]any{"roles": roles, "account_type": accountType}}})
		case status == "ACTIVE":
			return nil
		default:
			return errInvalidCode
		}
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tokens, err := m.startSession(r.Context(), ch.AccountID, ch.Email, c)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, tokens)
}

func (m *Module) refresh(w http.ResponseWriter, r *http.Request) {
	var in refreshInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if m.issuer == nil {
		httpx.WriteError(w, r, apperrors.Unavailable("Sign-in is not configured."))
		return
	}
	issued, err := m.sessions.Refresh(r.Context(), in.RefreshToken)
	if err != nil {
		httpx.WriteError(w, r, apperrors.New(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "The refresh token is invalid, expired or already used."))
		return
	}
	var status string
	if err = m.rt.Pool.QueryRow(r.Context(), `SELECT status FROM domain_accounts WHERE id=$1`, issued.Session.Subject).Scan(&status); err != nil || status != "ACTIVE" {
		httpx.WriteError(w, r, apperrors.New(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "The account is not active."))
		return
	}
	tokens, err := m.tokens(issued.Session.Subject, issued)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, tokens)
}

func (m *Module) logout(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	if err := m.sessions.Revoke(r.Context(), s.ID, sessions.ReasonLogout); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, map[string]any{"session_id": s.ID, "revoked": true})
}

func (m *Module) logoutAll(w http.ResponseWriter, r *http.Request) {
	if err := m.sessions.RevokeAll(r.Context(), domainkit.ActorID(r.Context()), sessions.ReasonLogoutAll); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, map[string]any{"revoked": "ALL"})
}

// authedChallenge issues a code for the signed-in account (step-up or email
// change). Cooldowns are reported, since the caller is authenticated.
func (m *Module) authedChallenge(w http.ResponseWriter, r *http.Request, purpose, email string) {
	if err := m.ready(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s, _ := SessionFrom(r.Context())
	var view ChallengeView
	var code string
	err := database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		view, code, err = m.issue(ctx, tx, newChallenge{accountID: s.AccountID, purpose: purpose, email: email, sessionID: s.ID, client: m.clientInfo(r)})
		return err
	})
	if err == nil && code == "" {
		err = apperrors.New(http.StatusTooManyRequests, "CODE_RECENTLY_SENT", "A code was sent recently. Wait before requesting another.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m.deliver(s.AccountID, view.ChallengeID, email, code)
	httpx.WriteData(w, http.StatusAccepted, view)
}

func (m *Module) stepUpChallenge(w http.ResponseWriter, r *http.Request) {
	acc, _ := domainkit.AccountFrom(r.Context())
	m.authedChallenge(w, r, PurposeStepUp, acc.Email)
}

func (m *Module) stepUpVerify(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s, _ := SessionFrom(r.Context())
	ch, err := m.consume(r.Context(), in.ChallengeID, in.Code, PurposeStepUp)
	if err == nil && (ch.AccountID != s.AccountID || ch.SessionID == nil || *ch.SessionID != s.ID) {
		err = errInvalidCode
	}
	var until any
	if err == nil {
		err = database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET step_up_at=$2 WHERE id=$1`, s.ID, m.rt.Now()); err != nil {
				return err
			}
			return m.securityEvent(ctx, tx, s.AccountID, "STEP_UP_VERIFIED", &s.ID, nil, "", nil)
		})
		until = m.rt.Now().Add(m.policy.StepUpTTL)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, map[string]any{"session_id": s.ID, "step_up_expires_at": until})
}

func (m *Module) emailChangeRequest(w http.ResponseWriter, r *http.Request) {
	if err := m.stepUpCurrent(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in emailChangeInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	email, ok := normalizeEmail(in.NewEmail)
	acc, _ := domainkit.AccountFrom(r.Context())
	if !ok || email == acc.Email {
		httpx.WriteError(w, r, apperrors.InvalidRequest("A valid new email address is required."))
		return
	}
	var taken bool
	if err := m.rt.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM domain_accounts WHERE email=$1)`, email).Scan(&taken); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if taken {
		httpx.WriteError(w, r, apperrors.Conflict("EMAIL_IN_USE", "That email address is used by another account."))
		return
	}
	m.authedChallenge(w, r, PurposeEmailChange, email)
}

func (m *Module) emailChangeConfirm(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s, _ := SessionFrom(r.Context())
	acc, _ := domainkit.AccountFrom(r.Context())
	ch, err := m.consume(r.Context(), in.ChallengeID, in.Code, PurposeEmailChange)
	if err == nil && (ch.AccountID != s.AccountID || ch.SessionID == nil || *ch.SessionID != s.ID) {
		err = errInvalidCode
	}
	if err == nil {
		err = database.WithTx(r.Context(), m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE domain_accounts SET email=$2,version=version+1,updated_at=now() WHERE id=$1`, s.AccountID, ch.Email); err != nil {
				if database.IsUniqueViolation(err, "") {
					return apperrors.Conflict("EMAIL_IN_USE", "That email address is used by another account.")
				}
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE account_profiles SET email_verified_at=now(),version=version+1,updated_at=now() WHERE account_id=$1`, s.AccountID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=now(),revoke_reason='EMAIL_CHANGED' WHERE account_id=$1 AND id<>$2 AND revoked_at IS NULL`, s.AccountID, s.ID); err != nil {
				return err
			}
			if err := m.securityEvent(ctx, tx, s.AccountID, "EMAIL_CHANGED", &s.ID, nil, "", map[string]any{"old": maskEmail(acc.Email), "new": maskEmail(ch.Email)}); err != nil {
				return err
			}
			_, err := m.rt.Audit.Record(ctx, tx, audit.Event{Action: "account.email_changed", TargetType: "account", TargetID: s.AccountID})
			return err
		})
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m.alert(s.AccountID, acc.Email, "The sign-in email of your CosmicForge property manager account was changed to "+maskEmail(ch.Email), "pm-email-changed:"+ch.ID.String())
	httpx.WriteData(w, http.StatusOK, map[string]any{"account_id": s.AccountID, "email": ch.Email})
}
