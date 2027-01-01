package domainkit

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const (
	codeTTL      = 10 * time.Minute
	codeResend   = time.Minute
	codeWindow   = 15 * time.Minute
	codesAllowed = 3 // in one window, for one destination
	codeAttempts = 5 // for one code
	recentSignIn = 15 * time.Minute
)

var (
	errInvalidCode = apperrors.New(http.StatusBadRequest, "INVALID_OR_EXPIRED_CODE", "The code is invalid or has expired. Request a new code.")
	e164Number     = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
)

// CodeMessage is one message to an account's own contact point.
type CodeMessage struct {
	Account     ids.ID
	Channel     string // EMAIL or SMS
	Destination string
	Template    string
	Variables   map[string]string
	Key         string
}

// CodeSender hands a message to notification-service, which owns delivery.
type CodeSender interface {
	SendCode(ctx context.Context, m CodeMessage) error
}

type notificationSender struct {
	client *httpx.Client
	domain platform.Domain
}

func (n notificationSender) SendCode(ctx context.Context, m CodeMessage) error {
	to := map[string]string{"email": m.Destination}
	if m.Channel == "SMS" {
		to = map[string]string{"phone": m.Destination}
	}
	return n.client.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", IdempotencyKey: m.Key, Body: map[string]any{
		"recipient":    map[string]any{"recipient_domain": n.domain, "recipient_id": m.Account},
		"template_key": m.Template, "channels": []string{m.Channel}, "variables": m.Variables,
		"destinations": to, "caller_reference": m.Key}}, nil)
}

// codeSender returns nil when the service has no route to notification-service;
// sign-in then answers that it is unavailable.
func codeSender(cfg *Config) CodeSender {
	if cfg.Loader == nil || cfg.Identity == nil || cfg.Identity.Signer == nil {
		return nil
	}
	url := cfg.Loader.String("NOTIFICATION_SERVICE_URL", "")
	if url == "" {
		return nil
	}
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.NotificationService), Tokens: cfg.Identity.Signer, Timeout: 5 * time.Second, MaxAttempts: 3})
	if err != nil {
		return nil
	}
	return notificationSender{client: c, domain: cfg.Domain}
}

// codeKey derives the key for code digests from the service's token key, so
// that a copy of the database alone does not reveal a six-digit code.
func codeKey(cfg *Config) []byte {
	m := hmac.New(sha256.New, cfg.TokenKey.PrivateKey.Seed())
	m.Write([]byte("cosmicforge/sign-in-code/v1"))
	return m.Sum(nil)
}

// Registration names a new account and how to reach its owner.
type Registration struct {
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	DisplayName string `json:"display_name"`
	// Details are kept with the code and handed to Accounts.Created.
	Details map[string]string `json:"-"`
}

// Contact is one contact point: an email address or a phone number.
type Contact struct {
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

type codeAnswer struct {
	Challenge ids.ID `json:"challenge_id"`
	Code      string `json:"code"`
}

// Challenge answers every request for a code. It never says whether an
// account exists.
type Challenge struct {
	ID          ids.ID    `json:"challenge_id"`
	Channel     string    `json:"channel"`
	ExpiresAt   time.Time `json:"expires_at"`
	ResendAfter int       `json:"resend_after_seconds"`
}

type codeRequest struct {
	purpose, channel, destination string
	recipient                     ids.ID // zero: nothing is sent
	session                       ids.ID
	phone, name                   string
	details                       map[string]string
}

// NormalizePhone returns a phone number in international form (E.164).
func NormalizePhone(s string) (string, bool) {
	s = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(s))
	return s, e164Number.MatchString(s)
}

// Parse returns the channel (EMAIL or SMS) and the normalised address or
// number of the one contact point that was named.
func (c Contact) Parse() (channel, destination string, err error) {
	if (c.Email == "") == (c.Phone == "") {
		return "", "", apperrors.InvalidRequest("Send either an email address or a phone number.")
	}
	if c.Email != "" {
		if email, ok := normalizeEmail(c.Email); ok {
			return "EMAIL", email, nil
		}
		return "", "", apperrors.InvalidRequest("A valid email address is required.")
	}
	if phone, ok := NormalizePhone(c.Phone); ok {
		return "SMS", phone, nil
	}
	return "", "", apperrors.InvalidRequest("Send the phone number in international form, such as +2348012345678.")
}

func (a *Accounts) digest(challenge ids.ID, code string) string {
	return security.HMACSHA256Hex(a.codeKey, []byte(challenge.String()+":"+code))
}

// request records one code and sends it after the commit. Requests for the
// same destination are counted together, whatever they are for.
func (a *Accounts) request(ctx context.Context, find func(ctx context.Context, tx pgx.Tx) (codeRequest, error)) (Challenge, error) {
	if a.Codes == nil {
		return Challenge{}, apperrors.Unavailable("Sign-in codes cannot be sent at the moment.")
	}
	now := a.rt.Now()
	view := Challenge{ID: ids.New(), ExpiresAt: now.Add(codeTTL), ResendAfter: int(codeResend.Seconds())}
	var send *CodeMessage
	err := database.WithTx(ctx, a.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		c, err := find(ctx, tx)
		if err != nil {
			return err
		}
		view.Channel = c.channel
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sign-in-code:'||$1,0))`, c.destination); err != nil {
			return err
		}
		var recent int
		var last *time.Time
		if err = tx.QueryRow(ctx, `SELECT count(*),max(created_at) FILTER (WHERE destination=$1 AND (purpose='STEP_UP')=($4='STEP_UP')) FROM sign_in_codes WHERE (destination=$1 OR session_id=$3) AND created_at>$2`, c.destination, now.Add(-codeWindow), optional(c.session), c.purpose).Scan(&recent, &last); err != nil {
			return err
		}
		if recent >= codesAllowed || last != nil && now.Sub(*last) < codeResend {
			// The code that is already on its way stays valid, so a lost
			// answer can be repeated.
			err = tx.QueryRow(ctx, `SELECT id,expires_at FROM sign_in_codes WHERE destination=$1 AND purpose=$2 AND session_id IS NOT DISTINCT FROM $3 AND closed_at IS NULL AND expires_at>$4 ORDER BY created_at DESC LIMIT 1`,
				c.destination, c.purpose, optional(c.session), now).Scan(&view.ID, &view.ExpiresAt)
			if errors.Is(err, pgx.ErrNoRows) {
				// Depends only on what was asked before, never on an account.
				return apperrors.New(http.StatusTooManyRequests, "CODE_RECENTLY_SENT", "A code was sent to this address recently. Wait before asking for another.")
			}
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE sign_in_codes SET closed_at=$2 WHERE destination=$1 AND closed_at IS NULL`, c.destination, now); err != nil {
			return err
		}
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return err
		}
		code := fmt.Sprintf("%06d", n)
		if _, err = tx.Exec(ctx, `INSERT INTO sign_in_codes(id,purpose,channel,destination,recipient_id,session_id,phone,display_name,code_digest,created_at,expires_at,details) VALUES($1,$2,$3,$4,$5,$6,nullif($7,''),nullif($8,''),$9,$10,$11,coalesce($12::jsonb,'{}'))`,
			view.ID, c.purpose, c.channel, c.destination, optional(c.recipient), optional(c.session), c.phone, c.name, a.digest(view.ID, code), now, view.ExpiresAt, c.details); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM sign_in_codes WHERE id IN (SELECT id FROM sign_in_codes WHERE expires_at<$1 ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)`, now.Add(-24*time.Hour)); err != nil {
			return err
		}
		if !c.recipient.IsZero() {
			send = &CodeMessage{Account: c.recipient, Channel: c.channel, Destination: c.destination, Template: "account.verification_code",
				Variables: map[string]string{"code": code}, Key: "sign-in-code:" + view.ID.String()}
		}
		return nil
	})
	if err != nil {
		return Challenge{}, err
	}
	if send != nil {
		a.deliver(*send)
	}
	return view, nil
}

func answer(w http.ResponseWriter, r *http.Request, v Challenge, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusAccepted, v)
}

func optional(id ids.ID) *ids.ID {
	if id.IsZero() {
		return nil
	}
	return &id
}

// deliver runs after the answer, so that its duration tells nothing.
func (a *Accounts) deliver(m CodeMessage) {
	a.sending.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := a.Codes.SendCode(ctx, m); err != nil {
			a.rt.Log.Warn("account message was not accepted", "key", m.Key, "channel", m.Channel, "error", err)
		}
	})
}

func (a *Accounts) register(w http.ResponseWriter, r *http.Request) {
	if !a.SelfRegistration {
		httpx.WriteError(w, r, apperrors.PermissionDenied("Accounts in this domain are provisioned, not self-registered."))
		return
	}
	var in Registration
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := a.Register(r.Context(), in)
	answer(w, r, v, err)
}

// Register sends the code that opens a new account.
func (a *Accounts) Register(ctx context.Context, in Registration) (Challenge, error) {
	email, ok := normalizeEmail(in.Email)
	phone, reachable := NormalizePhone(in.Phone)
	name := strings.TrimSpace(in.DisplayName)
	if !ok || !reachable || len(name) < 2 || len(name) > 120 {
		return Challenge{}, apperrors.InvalidRequest("A valid email address, a phone number in international form and a display name are required.")
	}
	return a.request(ctx, func(ctx context.Context, tx pgx.Tx) (codeRequest, error) {
		c := codeRequest{purpose: "REGISTER", channel: "EMAIL", destination: email, recipient: ids.New(), phone: phone, name: name, details: in.Details}
		var status string
		err := tx.QueryRow(ctx, `SELECT id,status FROM domain_accounts WHERE email=$1`, email).Scan(&c.recipient, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return c, nil
		}
		// The owner of a known address signs in to that account instead;
		// the details typed here are not applied to it.
		if status != "ACTIVE" && status != "PENDING_VERIFICATION" {
			c.recipient = ids.Nil
		}
		return c, err
	})
}

func (a *Accounts) login(w http.ResponseWriter, r *http.Request) {
	var in Contact
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := a.Login(r.Context(), in)
	answer(w, r, v, err)
}

// Login sends a sign-in code to a contact point of an account.
func (a *Accounts) Login(ctx context.Context, in Contact) (Challenge, error) {
	channel, destination, err := in.Parse()
	if err != nil {
		return Challenge{}, err
	}
	return a.request(ctx, func(ctx context.Context, tx pgx.Tx) (codeRequest, error) {
		c := codeRequest{purpose: "LOGIN", channel: channel, destination: destination}
		err := tx.QueryRow(ctx, `SELECT id FROM domain_accounts WHERE status IN ('ACTIVE','PENDING_VERIFICATION') AND (($1='EMAIL' AND email=$2) OR ($1='SMS' AND phone=$2 AND phone_verified_at IS NOT NULL))`, channel, destination).Scan(&c.recipient)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
		return c, err
	})
}

// contactRequest starts a change of the signed-in person's own email address
// or phone number, and confirms the number given at registration.
func (a *Accounts) contactRequest(w http.ResponseWriter, r *http.Request) {
	var in Contact
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if a.OwnEmail && in.Email != "" {
		httpx.WriteError(w, r, apperrors.InvalidRequest("Change the email address with /auth/email-change."))
		return
	}
	acc, _ := AccountFrom(r.Context())
	session := actorSession(r.Context())
	if err := a.requireRecent(r.Context(), acc.ID, session); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := a.ChangeContact(r.Context(), acc.ID, session, in)
	answer(w, r, v, err)
}

// ChangeContact sends a code to a new contact point of an account. The caller
// has made sure that the person signed in, or stepped up, moments ago.
func (a *Accounts) ChangeContact(ctx context.Context, account, session ids.ID, in Contact) (Challenge, error) {
	channel, destination, err := in.Parse()
	if err != nil {
		return Challenge{}, err
	}
	return a.request(ctx, func(ctx context.Context, tx pgx.Tx) (codeRequest, error) {
		c := codeRequest{purpose: "EMAIL", channel: channel, destination: destination, session: session, recipient: account}
		if channel == "SMS" {
			c.purpose = "PHONE"
		}
		var taken bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM domain_accounts WHERE id<>$1 AND (email=$2 OR phone=$2 AND phone_verified_at IS NOT NULL))`, account, destination).Scan(&taken)
		if taken {
			c.recipient = ids.Nil // the answer does not reveal the other account
		}
		return c, err
	})
}

// StepUp sends a signed-in person a code to their own address, so that they
// can prove again who they are.
func (a *Accounts) StepUp(ctx context.Context, account, session ids.ID) (Challenge, error) {
	return a.request(ctx, func(ctx context.Context, tx pgx.Tx) (codeRequest, error) {
		c := codeRequest{purpose: "STEP_UP", channel: "EMAIL", session: session, recipient: account}
		err := tx.QueryRow(ctx, `SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'`, account).Scan(&c.destination)
		return c, err
	})
}

// ProveStepUp uses a code of StepUp in the session that asked for it.
func (a *Accounts) ProveStepUp(ctx context.Context, account, session, challenge ids.ID, code string) error {
	return a.redeem(ctx, codeAnswer{challenge, code}, []string{"STEP_UP"}, func(_ context.Context, _ pgx.Tx, c redeemed) error {
		if c.recipient != account || c.session == nil || *c.session != session {
			return errInvalidCode
		}
		return nil
	})
}

// Recent asks for a proof, not older than fifteen minutes, of who is using this
// session: a fresh sign-in or a step-up.
func (rt *Runtime) Recent(ctx context.Context, account ids.ID) error {
	if rt.Links == nil || rt.Links.Accounts == nil {
		return nil
	}
	at, _, ok, err := rt.Links.Accounts.Confirmed(ctx, account, ActorSession(ctx))
	if err != nil {
		return err
	}
	if !ok || rt.Now().Sub(at) > linkFresh {
		return errLinkStepUp
	}
	return nil
}

// stepUpRequest and stepUpVerify confirm who is using a session before a
// sensitive action, without signing in again.
func (a *Accounts) stepUpRequest(w http.ResponseWriter, r *http.Request) {
	v, err := a.StepUp(r.Context(), ActorID(r.Context()), actorSession(r.Context()))
	answer(w, r, v, err)
}

func (a *Accounts) stepUpVerify(w http.ResponseWriter, r *http.Request) {
	var in codeAnswer
	err := httpx.DecodeJSON(w, r, &in, 16<<10)
	session := actorSession(r.Context())
	if err == nil {
		err = a.ProveStepUp(r.Context(), ActorID(r.Context()), session, in.Challenge, in.Code)
	}
	if err == nil {
		_, err = a.rt.Pool.Exec(r.Context(), `UPDATE auth_sessions SET step_up_at=$2 WHERE id=$1 AND revoked_at IS NULL`, session, a.rt.Now())
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ActorSession is the session of the signed-in person of a request.
func ActorSession(ctx context.Context) ids.ID { return actorSession(ctx) }

func actorSession(ctx context.Context) ids.ID {
	p, _ := serviceauth.PrincipalFrom(ctx)
	return p.Delegation.ActorSessionID
}

// requireRecent accepts only a live session that began with a code moments ago.
func (a *Accounts) requireRecent(ctx context.Context, account, session ids.ID) error {
	var fresh bool
	err := a.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM auth_sessions WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND expires_at>$3 AND created_at>$4)`, session, account, a.rt.Now(), a.rt.Now().Add(-recentSignIn)).Scan(&fresh)
	if err == nil && !fresh {
		return apperrors.New(http.StatusForbidden, "RECENT_SIGN_IN_REQUIRED", "Sign in again to change how you sign in.")
	}
	return err
}

type redeemed struct {
	purpose, channel, destination, phone, name string
	recipient                                  ids.ID
	session                                    *ids.ID
	details                                    map[string]string
}

// redeem uses a code once and applies what it proves in the same transaction.
// A wrong code is counted even though the answer is an error.
func (a *Accounts) redeem(ctx context.Context, in codeAnswer, purposes []string, apply func(ctx context.Context, tx pgx.Tx, c redeemed) error) error {
	if in.Challenge.ValidateV7() != nil {
		return errInvalidCode
	}
	wrong := false
	var owner ids.ID
	err := database.WithTx(ctx, a.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var c redeemed
		var digest string
		var recipient *ids.ID
		now := a.rt.Now()
		err := tx.QueryRow(ctx, `SELECT purpose,channel,destination,coalesce(phone,''),coalesce(display_name,''),recipient_id,session_id,code_digest,details FROM sign_in_codes
 WHERE id=$1 AND purpose=ANY($2) AND closed_at IS NULL AND expires_at>$3 AND attempts<$4 FOR UPDATE`, in.Challenge, purposes, now, codeAttempts).
			Scan(&c.purpose, &c.channel, &c.destination, &c.phone, &c.name, &recipient, &c.session, &digest, &c.details)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidCode
		}
		if err != nil {
			return err
		}
		match := security.ConstantTimeEqual(a.digest(in.Challenge, strings.TrimSpace(in.Code)), digest)
		if recipient == nil || !match {
			wrong = true
			if recipient != nil {
				owner = *recipient
			}
			_, err = tx.Exec(ctx, `UPDATE sign_in_codes SET attempts=attempts+1 WHERE id=$1`, in.Challenge)
			return err
		}
		c.recipient = *recipient
		if _, err = tx.Exec(ctx, `UPDATE sign_in_codes SET closed_at=$2 WHERE id=$1`, in.Challenge, now); err != nil {
			return err
		}
		return apply(ctx, tx, c)
	})
	if err == nil && wrong {
		if a.WrongCode != nil && !owner.IsZero() {
			a.WrongCode(ctx, owner)
		}
		return errInvalidCode
	}
	return err
}

// HasCode reports whether a challenge belongs to these routes.
func (a *Accounts) HasCode(ctx context.Context, challenge ids.ID) (found bool, err error) {
	err = a.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sign_in_codes WHERE id=$1)`, challenge).Scan(&found)
	return found, err
}

// Verify exchanges a registration or sign-in code for a session.
func (a *Accounts) Verify(w http.ResponseWriter, r *http.Request) {
	var in codeAnswer
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.SignIn(w, r, in.Challenge, in.Code)
}

// SignIn is Verify for a caller that has read the body already.
func (a *Accounts) SignIn(w http.ResponseWriter, r *http.Request, challenge ids.ID, code string) {
	account, err := a.Redeem(r.Context(), challenge, code)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.StartVerifiedSession(w, r, account)
}

// Redeem uses a registration or sign-in code and names the account it opens.
func (a *Accounts) Redeem(ctx context.Context, challenge ids.ID, code string) (account ids.ID, err error) {
	err = a.redeem(ctx, codeAnswer{Challenge: challenge, Code: code}, []string{"REGISTER", "LOGIN"}, func(ctx context.Context, tx pgx.Tx, c redeemed) error {
		if c.purpose == "REGISTER" {
			created, err := a.create(ctx, tx, c)
			if err != nil || created {
				account = c.recipient
				return err
			}
			// The address has an account already. The code proves the
			// address, so it signs in to that account.
			if err = tx.QueryRow(ctx, `SELECT id FROM domain_accounts WHERE email=$1`, c.destination).Scan(&c.recipient); err != nil {
				return err
			}
		}
		// The contact point must still be the account's own.
		err := tx.QueryRow(ctx, `UPDATE domain_accounts SET email_verified_at=CASE WHEN $2='EMAIL' THEN coalesce(email_verified_at,$4) ELSE email_verified_at END,status='ACTIVE'
 WHERE id=$1 AND status IN ('ACTIVE','PENDING_VERIFICATION') AND (($2='EMAIL' AND email=$3) OR ($2='SMS' AND phone=$3 AND phone_verified_at IS NOT NULL)) RETURNING id`, c.recipient, c.channel, c.destination, a.rt.Now()).Scan(&account)
		if errors.Is(err, pgx.ErrNoRows) {
			return errInvalidCode
		}
		return err
	})
	return account, err
}

func (a *Accounts) create(ctx context.Context, tx pgx.Tx, c redeemed) (bool, error) {
	roles := append([]string{}, a.DefaultRoles...)
	for _, role := range a.rt.Cfg.BootstrapRoles[c.destination] {
		if !slices.Contains(roles, role) {
			roles = append(roles, role)
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO domain_accounts(id,email,display_name,roles,status,phone,email_verified_at) VALUES($1,$2,$3,$4,'ACTIVE',$5,$6) ON CONFLICT DO NOTHING`,
		c.recipient, c.destination, c.name, roles, c.phone, a.rt.Now())
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if a.Created != nil {
		if err = a.Created(ctx, tx, c.recipient, c.details); err != nil {
			return false, err
		}
	}
	ev, err := a.rt.Event(ctx, a.rt.Cfg.Area+".account.registered.v1", "account", c.recipient, map[string]any{"account_id": c.recipient, "roles": roles})
	if err != nil {
		return false, err
	}
	return true, a.rt.Commit(ctx, tx, Change{Events: []events.Envelope{ev},
		Audit: &audit.Event{Action: "account.registered", TargetType: "account", TargetID: c.recipient, Changes: map[string]any{"roles": roles}}})
}

func (a *Accounts) contactVerify(w http.ResponseWriter, r *http.Request) {
	var in codeAnswer
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	acc, _ := AccountFrom(r.Context())
	if _, err := a.ConfirmContact(r.Context(), acc.ID, actorSession(r.Context()), in.Challenge, in.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ConfirmContact confirms the contact point of ChangeContact and returns
// EMAIL or PHONE. It ends every other session and tells the previous address,
// so that a stolen session cannot do it quietly.
func (a *Accounts) ConfirmContact(ctx context.Context, account, session, challenge ids.ID, code string) (purpose string, err error) {
	var old string
	err = a.redeem(ctx, codeAnswer{challenge, code}, []string{"EMAIL", "PHONE"}, func(ctx context.Context, tx pgx.Tx, c redeemed) error {
		if c.recipient != account || c.session == nil || *c.session != session {
			return errInvalidCode
		}
		purpose = c.purpose
		if err := tx.QueryRow(ctx, `SELECT email FROM domain_accounts WHERE id=$1 FOR UPDATE`, account).Scan(&old); err != nil {
			return err
		}
		sql := `UPDATE domain_accounts SET email=$2,email_verified_at=$3,version=version+1,updated_at=$3 WHERE id=$1`
		if c.purpose == "PHONE" {
			sql = `UPDATE domain_accounts SET phone=$2,phone_verified_at=$3,version=version+1,updated_at=$3 WHERE id=$1`
		}
		if _, err := tx.Exec(ctx, sql, account, c.destination, a.rt.Now()); err != nil {
			if database.IsUniqueViolation(err, "") {
				return errInvalidCode
			}
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=$3,revoke_reason='CONTACT_CHANGED' WHERE account_id=$1 AND id<>$2 AND revoked_at IS NULL`, account, session, a.rt.Now()); err != nil {
			return err
		}
		return a.rt.Commit(ctx, tx, Change{Audit: &audit.Event{Action: "account.contact_confirmed", TargetType: "account", TargetID: account, Changes: map[string]any{"contact": c.purpose}}})
	})
	if err != nil {
		return "", err
	}
	event := "Your sign-in phone number was confirmed"
	if purpose == "EMAIL" {
		event = "Your sign-in email address was changed"
	}
	a.deliver(CodeMessage{Account: account, Channel: "EMAIL", Destination: old, Template: "account.security_alert",
		Variables: map[string]string{"event": event}, Key: "sign-in-contact:" + challenge.String()})
	return purpose, nil
}

// Drain waits for messages that are being handed over (shutdown and tests).
func (a *Accounts) Drain() { a.sending.Wait() }
