package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
	"github.com/go-chi/chi/v5"
)

// Canonical sign-in. A person has one identity, kept by the Owner origin: an
// email address, a phone number, one-time codes, a second factor, locks and rate
// limits. Every code goes to that origin's own route in this process and its
// tokens never leave it. Companies have no sign-in: a company account belongs to
// the person who created it, accepted an invitation, or proved an earlier one.
// What a client gets is one canonical session, or a set-up token that reaches
// the set-up steps only.

type personalIdentity interface {
	ServeSignIn(w http.ResponseWriter, r *http.Request, path string, account, session ids.ID)
	Known(ctx context.Context, email string) (bool, error)
	Provision(r *http.Request, email, name string) error
	Contact(ctx context.Context, account ids.ID) (email, name string, err error)
	StartCompanyLink(ctx context.Context, account, session ids.ID, email string, known bool, about map[string]any) (any, error)
	ConfirmCompanyLink(ctx context.Context, account, session, challenge ids.ID, code string) (map[string]any, error)
	Access(ctx context.Context, account, session ids.ID) (string, time.Time, error)
	CloseManaged(r *http.Request, account ids.ID, sessions []ids.ID) error
}

type companyIdentity interface {
	Holder(ctx context.Context, email string) (ids.ID, string, error)
	Created(ctx context.Context, person ids.ID) (ids.ID, error)
	CreateCompany(ctx context.Context, who business.Person, name, key string) (business.Registered, error)
	AcceptInvitation(ctx context.Context, token, client string, who business.Person) (map[string]any, error)
	BeginFactor(ctx context.Context, account ids.ID) (*business.FactorChallenge, error)
	CompleteFactor(ctx context.Context, token, code string, recovery bool) (ids.ID, error)
	OpenProven(ctx context.Context, account ids.ID, at time.Time) (ids.ID, error)
	OpenManaged(ctx context.Context, account ids.ID, companies []ids.ID, email string, at, expires time.Time) (map[ids.ID]ids.ID, error)
	Contacted(ctx context.Context, account ids.ID, email string) error
	Confirmed(ctx context.Context, account ids.ID, sessions []ids.ID, at time.Time) error
	Access(ctx context.Context, account, session ids.ID) (string, time.Time, error)
	CloseManaged(ctx context.Context, account ids.ID, sessions []ids.ID) error
}

type identities struct {
	API
	personal personalIdentity
	company  companyIdentity
	log      *slog.Logger
}

func mountSignIn(r chi.Router, rt *domainkit.Runtime, s API, personal personalIdentity, company companyIdentity) {
	h := identities{API: s, personal: personal, company: company, log: rt.Log}
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway), httpx.MaxBody(32<<10))
		for path, serve := range map[string]http.HandlerFunc{
			"/auth/register":            h.register,
			"/auth/login":               h.login,
			"/auth/otp/verify":          h.verifyCode,
			"/auth/mfa/send":            h.sendCode,
			"/auth/mfa/verify":          h.verify,
			"/auth/setup/email/send":    h.sendEmail,
			"/auth/setup/email/confirm": h.confirmEmail,
			"/auth/setup/mfa/start":     h.startFactor,
			"/auth/setup/mfa/confirm":   h.confirmFactor,
			"/auth/setup/company/start": h.startCompany,
			"/auth/setup/company":       h.confirmCompany,
			"/auth/setup/complete":      h.complete,
			"/auth/step-up/challenge":   h.challenge,
			"/auth/step-up":             h.stepUp,
			"/auth/password/forgot":     passwordGone,
			"/auth/password/reset":      passwordGone,
			"/auth/password/change":     passwordGone,
			"/auth/phone/start":         h.contact("/me/phone/verification"),
			"/auth/phone/confirm":       h.contact("/me/phone/verification/confirm"),
			"/auth/email/start":         h.contact("/me/email/change"),
			"/auth/email/confirm":       h.contact("/me/email/verification/confirm"),
			"/auth/identities/login":    h.identityLogin,
			"/auth/identities/verify":   h.identityVerify,
			"/auth/invitations/accept":  h.acceptInvitation,
			"/auth/origin-access":       h.originAccess,
			"/auth/logout":              h.logout,
			"/companies":                h.createCompany,
		} {
			r.Post(Prefix+path, serve)
		}
		rt.Recovery.Mount(r, Prefix)
		rt.Links.Mount(r, Prefix, h.linkActor)
	})
}

// answer is what an origin's own account route replied.
type answer struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (a *answer) Header() http.Header { return a.header }
func (a *answer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
}
func (a *answer) Write(b []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	return a.body.Write(b)
}
func (a *answer) ok() bool { return a.status/100 == 2 }

func (a *answer) decode(out any) error {
	if !a.ok() {
		return apperrors.Internal(errors.New("origin refused the request"))
	}
	body := struct {
		Data any `json:"data"`
	}{out}
	return json.Unmarshal(a.body.Bytes(), &body)
}

// relay passes on a refusal, or an answer without credentials, unchanged.
func (a *answer) relay(w http.ResponseWriter) {
	for _, name := range []string{"Content-Type", "Retry-After", "Idempotency-Replayed"} {
		if v := a.header.Values(name); len(v) > 0 {
			w.Header()[name] = v
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(a.status)
	_, _ = w.Write(a.body.Bytes())
}

// identity is the person's own account and its live session.
type identity struct{ account, session ids.ID }

// atOrigin drops the canonical actor and workspace, which mean nothing to an
// origin, before any of its code runs. The signed caller stays.
func atOrigin(r *http.Request) *http.Request {
	ctx := requestcontext.With(r.Context(), requestcontext.Values{RequestID: requestcontext.RequestID(r.Context()), TraceID: requestcontext.TraceID(r.Context())})
	return r.Clone(context.WithValue(ctx, chi.RouteCtxKey, chi.NewRouteContext()))
}

func (h identities) call(r *http.Request, who identity, path string, body any) *answer {
	raw, err := json.Marshal(body)
	a := &answer{header: http.Header{}}
	if err != nil {
		domainkit.Fail(a, r, err)
		return a
	}
	req := atOrigin(r)
	req.Method, req.Body, req.ContentLength = http.MethodPost, io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Del("Content-Length")
	req.Header.Del(serviceauth.HeaderServiceAuthorization)
	req.Header.Del(serviceauth.HeaderAuthorization)
	req.Header.Set(requestcontext.HeaderRequestID, requestcontext.RequestID(r.Context()))
	if req.Header.Get("Idempotency-Key") == "" {
		req.Header.Set("Idempotency-Key", ids.New().String())
	}
	h.personal.ServeSignIn(a, req, path, who.account, who.session)
	return a
}

type setupView struct {
	Status    string     `json:"status"`
	Token     string     `json:"setup_token,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Required  []string   `json:"required"`
}

type signedIn struct {
	Status string           `json:"status"`
	Tokens domainkit.Tokens `json:"tokens"`
}

func noStore(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, status, body)
}

func passwordGone(w http.ResponseWriter, r *http.Request) {
	domainkit.Fail(w, r, apperrors.New(http.StatusGone, "PASSWORDS_NOT_USED", "Passwords are no longer used. Sign in with a code sent to your email address or phone number."))
}

func (h identities) read(w http.ResponseWriter, r *http.Request, in any) bool {
	err := httpx.DecodeJSON(w, r, in, 16<<10)
	if err != nil {
		domainkit.Fail(w, r, err)
	}
	return err == nil
}

// register starts one identity for a person, whatever they will use it for.
func (h identities) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email       string `json:"email"`
		Phone       string `json:"phone"`
		DisplayName string `json:"display_name"`
		Locale      string `json:"locale,omitempty"`
	}
	if h.read(w, r, &in) {
		h.call(r, identity{}, "/auth/register", in).relay(w)
	}
}

// login sends a code. Somebody who so far only had a company sign-in gets their
// own identity here; it stays empty until they prove the address.
func (h identities) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email,omitempty"`
		Phone string `json:"phone,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	if email := strings.ToLower(strings.TrimSpace(in.Email)); email != "" && in.Phone == "" {
		if err := h.adoptCompanyPerson(r, email); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	h.call(r, identity{}, "/auth/login", in).relay(w)
}

func (h identities) adoptCompanyPerson(r *http.Request, email string) error {
	known, err := h.personal.Known(r.Context(), email)
	if err != nil || known {
		return err
	}
	id, name, err := h.company.Holder(r.Context(), email)
	if err != nil || id.IsZero() {
		return err
	}
	return h.personal.Provision(atOrigin(r), email, name)
}

func (h identities) verifyCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge ids.ID `json:"challenge_id"`
		Code      string `json:"code"`
	}
	if h.read(w, r, &in) {
		h.signIn(w, r, h.call(r, identity{}, "/auth/otp/verify", in))
	}
}

// sessionAnswer covers the origin's sign-in answers.
type sessionAnswer struct {
	Tokens *struct {
		AccessToken string `json:"access_token"`
	} `json:"tokens"`
	MFA *struct {
		Token   string   `json:"mfa_token"`
		Methods []string `json:"methods"`
	} `json:"mfa"`
}

// signIn answers with the second-factor step, or continues with the origin
// session that a code or second factor just opened.
func (h identities) signIn(w http.ResponseWriter, r *http.Request, a *answer) {
	if !a.ok() {
		a.relay(w)
		return
	}
	var in sessionAnswer
	if err := a.decode(&in); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if in.MFA != nil {
		noStore(w, http.StatusOK, map[string]any{"status": "MFA_REQUIRED", "mfa_token": in.MFA.Token, "methods": in.MFA.Methods})
		return
	}
	if in.Tokens == nil || in.Tokens.AccessToken == "" {
		domainkit.Fail(w, r, apperrors.Internal(errors.New("origin answered without a session")))
		return
	}
	proof, err := h.proof(r, originProofRequest{Origin: authority.Owner, AccessToken: in.Tokens.AccessToken})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	proof.Managed = true
	h.finish(w, r, proof, authority.Setup{})
}

// steps adds the decision about an earlier company sign-in with the person's
// address, once a second factor protects their identity.
func (h identities) steps(ctx context.Context, proof authority.OriginProof, setup authority.Setup) ([]string, error) {
	steps, err := h.store.SignInSteps(ctx, proof)
	if err != nil || len(steps) > 0 || setup.Separate || !setup.CompanySession.IsZero() {
		return steps, err
	}
	earlier, err := h.store.EarlierCompany(ctx, proof)
	if err == nil && !earlier.IsZero() {
		steps = []string{authority.StepCompany}
	}
	return steps, err
}

// finish opens the canonical session, or explains what is still missing.
func (h identities) finish(w http.ResponseWriter, r *http.Request, proof authority.OriginProof, setup authority.Setup) {
	steps, err := h.steps(r.Context(), proof, setup)
	if err == nil && len(steps) > 0 {
		h.pending(w, r, proof, steps)
		return
	}
	var issued sessions.Issued
	if err == nil {
		issued, err = h.store.ExchangeWith(r.Context(), proof, setup.Company(), h.sessionLifetime, true)
	}
	if !setup.CompanySession.IsZero() {
		h.closeCompany(r, setup.CompanyAccount, setup.CompanySession)
	}
	if err != nil {
		h.closePersonal(r, proof.AccountID, proof.SessionID)
		h.sessionResponse(w, r, issued, err)
		return
	}
	h.attach(r, authority.Session{AccountID: issued.Session.Subject, SessionID: issued.Session.ID})
	tokens, err := h.tokens(issued)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	noStore(w, http.StatusOK, signedIn{"AUTHENTICATED", tokens})
}

// pending hands out a set-up token while there is a step it can complete.
func (h identities) pending(w http.ResponseWriter, r *http.Request, proof authority.OriginProof, steps []string) {
	view := setupView{Status: "SETUP_REQUIRED", Required: steps}
	if steps[0] == authority.StepSignIn {
		h.closePersonal(r, proof.AccountID, proof.SessionID)
		view.Status = "SIGN_IN_REQUIRED"
	} else {
		setup, raw, err := h.store.OpenSetup(r.Context(), proof)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		view.Token, view.ExpiresAt = raw, &setup.ExpiresAt
	}
	noStore(w, http.StatusOK, view)
}

func (h identities) closePersonal(r *http.Request, account, session ids.ID) {
	r = atOrigin(r)
	h.warn(r, "close source session", h.personal.CloseManaged(r, account, []ids.ID{session}))
}

func (h identities) closeCompany(r *http.Request, account, session ids.ID) {
	r = atOrigin(r)
	h.warn(r, "close company session", h.company.CloseManaged(r.Context(), account, []ids.ID{session}))
}

func (h identities) warn(r *http.Request, what string, err error) {
	if err != nil && h.log != nil {
		h.log.WarnContext(r.Context(), "canonical sign-in: "+what, "error", err)
	}
}

// attach opens the sessions of the person's companies. A failure leaves those
// workspaces unavailable until the next sign-in; it never widens access, so it
// does not undo the sign-in.
func (h identities) attach(r *http.Request, session authority.Session) {
	r = atOrigin(r)
	created, err := h.company.Created(r.Context(), session.AccountID)
	if err == nil && !created.IsZero() {
		err = h.store.LinkCreated(r.Context(), session, created)
	}
	h.warn(r, "attach company account", err)
	missing, err := h.store.MissingSessions(r.Context(), session)
	h.warn(r, "list workspaces to open", err)
	if len(missing) == 0 {
		return
	}
	var email string
	if scope, err := h.store.IdentityScope(r.Context(), session, authority.Owner); err == nil {
		email, _, err = h.personal.Contact(r.Context(), scope.AccountID)
		h.warn(r, "read contact", err)
	}
	for _, m := range missing {
		found, err := h.company.OpenManaged(r.Context(), m.AccountID, m.Organizations, email, m.SecondFactor, m.ExpiresAt)
		if err == nil {
			var opened []authority.ManagedSession
			for organization, id := range found {
				opened = append(opened, authority.ManagedSession{Origin: m.Origin, AccountID: m.AccountID, SessionID: id, Organization: organization})
			}
			if err = h.store.BindManaged(r.Context(), session, opened); err != nil {
				h.closeAll(r, opened)
			}
		}
		h.warn(r, "open workspaces", err)
	}
}

func (h identities) closeAll(r *http.Request, opened []authority.ManagedSession) {
	r = atOrigin(r)
	type person struct {
		origin  authority.Origin
		account ids.ID
	}
	by := map[person][]ids.ID{}
	for _, o := range opened {
		by[person{o.Origin, o.AccountID}] = append(by[person{o.Origin, o.AccountID}], o.SessionID)
	}
	for who, list := range by {
		var err error
		if who.origin == authority.Business {
			err = h.company.CloseManaged(r.Context(), who.account, list)
		} else {
			err = h.personal.CloseManaged(r, who.account, list)
		}
		h.warn(r, "close workspaces", err)
	}
}

// logout ends the canonical session first, then every session opened for it.
func (h identities) logout(w http.ResponseWriter, r *http.Request) {
	session, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	opened, err := h.store.ManagedSessions(r.Context(), session)
	if err == nil {
		err = h.sessions.Revoke(r.Context(), session.SessionID, sessions.ReasonLogout)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.closeAll(r, opened)
	w.WriteHeader(http.StatusNoContent)
}

func (h identities) sendCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token  string `json:"mfa_token"`
		Method string `json:"method"`
	}
	if h.read(w, r, &in) {
		h.call(r, identity{}, "/auth/mfa/send", in).relay(w)
	}
}

func (h identities) verify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token  string `json:"mfa_token"`
		Method string `json:"method"`
		Code   string `json:"code"`
	}
	if h.read(w, r, &in) {
		h.signIn(w, r, h.call(r, identity{}, "/auth/mfa/verify", in))
	}
}

func (h identities) setup(w http.ResponseWriter, r *http.Request, raw string) (authority.Setup, identity, bool) {
	setup, err := h.store.Setup(r.Context(), raw)
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.InvalidToken()
	}
	if err == nil && setup.Origin != authority.Owner {
		err = apperrors.InvalidToken() // begun before company sign-ins ended
	}
	if err != nil {
		domainkit.Fail(w, r, err)
	}
	return setup, identity{setup.AccountID, setup.SessionID}, err == nil
}

func (h identities) emailStep(w http.ResponseWriter, r *http.Request, raw, path string, body any) {
	_, who, ok := h.setup(w, r, raw)
	if !ok {
		return
	}
	h.call(r, who, path, body).relay(w)
}

func (h identities) sendEmail(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"setup_token"`
	}
	if h.read(w, r, &in) {
		h.emailStep(w, r, in.Token, "/me/email/verification", struct{}{})
	}
}

func (h identities) confirmEmail(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token     string `json:"setup_token"`
		Challenge string `json:"challenge_id"`
		Code      string `json:"code"`
	}
	if h.read(w, r, &in) {
		h.emailStep(w, r, in.Token, "/me/email/verification/confirm", map[string]any{"challenge_id": in.Challenge, "code": in.Code})
	}
}

func (h identities) startFactor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"setup_token"`
	}
	if !h.read(w, r, &in) {
		return
	}
	if _, who, ok := h.setup(w, r, in.Token); ok {
		h.call(r, who, "/me/mfa/totp/setup", struct{}{}).relay(w)
	}
}

// confirmFactor returns the recovery codes once, with the steps that remain.
func (h identities) confirmFactor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"setup_token"`
		Code  string `json:"code"`
	}
	if !h.read(w, r, &in) {
		return
	}
	setup, who, ok := h.setup(w, r, in.Token)
	if !ok {
		return
	}
	a := h.call(r, who, "/me/mfa/totp/confirm", map[string]any{"code": in.Code})
	if !a.ok() {
		a.relay(w)
		return
	}
	var out struct {
		Codes []string `json:"recovery_codes"`
	}
	err := a.decode(&out)
	var steps []string
	if err == nil {
		steps, err = h.steps(r.Context(), setup.Proof(), setup)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	noStore(w, http.StatusOK, map[string]any{"recovery_codes": out.Codes, "required": append([]string{}, steps...)})
}

// startCompany asks for the second factor that the earlier company sign-in had.
// The person already proved its address when they signed in.
func (h identities) startCompany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"setup_token"`
	}
	if !h.read(w, r, &in) {
		return
	}
	setup, _, ok := h.setup(w, r, in.Token)
	if !ok {
		return
	}
	earlier, err := h.earlierCompany(r, setup)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.askFactor(w, r, earlier, map[string]any{"status": "CONSENT_REQUIRED"})
}

func (h identities) earlierCompany(r *http.Request, setup authority.Setup) (ids.ID, error) {
	steps, err := h.steps(r.Context(), setup.Proof(), setup)
	if err != nil {
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.InvalidToken()
		}
		return ids.Nil, err
	}
	if len(steps) != 1 || steps[0] != authority.StepCompany {
		return ids.Nil, apperrors.Conflict("STEP_NOT_REQUIRED", "There is no earlier company sign-in to decide about now.")
	}
	return h.store.EarlierCompany(r.Context(), setup.Proof())
}

// askFactor reports whether the account's own factor was asked for. Otherwise it
// answers with fallback, if there is one.
func (h identities) askFactor(w http.ResponseWriter, r *http.Request, account ids.ID, fallback any) bool {
	factor, err := h.company.BeginFactor(atOrigin(r).Context(), account)
	if err != nil {
		domainkit.Fail(w, r, err)
		return true
	}
	if factor != nil {
		noStore(w, http.StatusOK, map[string]any{"status": "MFA_REQUIRED", "mfa_token": factor.Token, "methods": []string{factor.Kind, "RECOVERY_CODE"},
			"delivery_queued": factor.Queued, "expires_at": factor.ExpiresAt})
		return true
	}
	if fallback != nil {
		noStore(w, http.StatusOK, fallback)
	}
	return false
}

func (h identities) confirmCompany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"setup_token"`
		Factor   string `json:"mfa_token,omitempty"`
		Method   string `json:"method,omitempty"`
		Code     string `json:"code,omitempty"`
		Decision string `json:"decision"`
	}
	if !h.read(w, r, &in) {
		return
	}
	setup, _, ok := h.setup(w, r, in.Token)
	if !ok {
		return
	}
	earlier, err := h.earlierCompany(r, setup)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	switch in.Decision {
	case "KEEP_SEPARATE":
		setup.Separate = true
	case "ATTACH":
		if in.Factor == "" {
			if h.askFactor(w, r, earlier, nil) {
				return
			}
		} else if err = h.proveFactor(r, in.Factor, in.Method, in.Code, earlier); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if setup.CompanySession, err = h.company.OpenProven(atOrigin(r).Context(), earlier, time.Now().UTC()); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		setup.CompanyAccount = earlier
	default:
		domainkit.Fail(w, r, apperrors.InvalidRequest("decision must be ATTACH or KEEP_SEPARATE."))
		return
	}
	if err := h.store.DecideCompany(r.Context(), setup); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	noStore(w, http.StatusOK, map[string]any{"decision": in.Decision, "required": []string{}})
}

// proveFactor checks the earlier second factor, for expected if it is given.
func (h identities) proveFactor(r *http.Request, token, method, code string, expected ids.ID) error {
	account, err := h.company.CompleteFactor(atOrigin(r).Context(), token, code, method == "RECOVERY_CODE")
	if err == nil && account != expected {
		err = apperrors.InvalidToken()
	}
	return err
}

func (h identities) complete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"setup_token"`
	}
	if !h.read(w, r, &in) {
		return
	}
	setup, _, ok := h.setup(w, r, in.Token)
	if !ok {
		return
	}
	steps, err := h.steps(r.Context(), setup.Proof(), setup)
	if err != nil {
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.InvalidToken()
		}
		domainkit.Fail(w, r, err)
		return
	}
	if len(steps) > 0 && steps[0] != authority.StepSignIn {
		noStore(w, http.StatusOK, setupView{Status: "SETUP_REQUIRED", Required: steps})
		return
	}
	if err := h.store.CloseSetup(r.Context(), setup.ID); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.finish(w, r, setup.Proof(), setup)
}

// person is the signed-in person's own identity. It is the same in every
// workspace.
func (h identities) person(w http.ResponseWriter, r *http.Request) (authority.Session, identity, bool) {
	session, _, ok := h.actor(w, r)
	if !ok {
		return session, identity{}, false
	}
	scope, err := h.store.IdentityScope(r.Context(), session, authority.Owner)
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.Conflict("SIGN_IN_AGAIN", "Sign in again to continue.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return session, identity{}, false
	}
	return session, identity{scope.AccountID, scope.SessionID}, true
}

// contact proves or changes a contact of the signed-in person. Replacing a
// proven one needs a recent second factor.
func (h identities) contact(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Phone     string  `json:"phone,omitempty"`
			Email     string  `json:"email,omitempty"`
			Challenge *ids.ID `json:"challenge_id,omitempty"`
			Code      string  `json:"code,omitempty"`
		}
		if !h.read(w, r, &in) {
			return
		}
		session, who, ok := h.person(w, r)
		if !ok {
			return
		}
		a := h.call(r, who, path, in)
		a.relay(w)
		if a.ok() && path == "/me/email/verification/confirm" {
			// Company notices go to the new address too.
			email, _, err := h.personal.Contact(r.Context(), who.account)
			if err == nil {
				var company ids.ID
				if company, err = h.store.CompanyAccount(r.Context(), session); err == nil && !company.IsZero() {
					err = h.company.Contacted(atOrigin(r).Context(), company, email)
				}
			}
			h.warn(r, "update company contact", err)
		}
	}
}

func (h identities) challenge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Method string `json:"method"`
	}
	if !h.read(w, r, &in) {
		return
	}
	if _, who, ok := h.person(w, r); ok {
		h.call(r, who, "/auth/step-up/challenge", in).relay(w)
	}
}

// stepUp confirms the person's second factor once, for all their workspaces.
func (h identities) stepUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Method    string  `json:"method"`
		Code      string  `json:"code"`
		Challenge *ids.ID `json:"challenge_id,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	session, who, ok := h.person(w, r)
	if !ok {
		return
	}
	a := h.call(r, who, "/auth/step-up", in)
	if !a.ok() {
		a.relay(w)
		return
	}
	var out struct {
		At        time.Time `json:"step_up_at"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	err := a.decode(&out)
	if err == nil {
		err = h.confirmCompanies(r, session, out.At)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	noStore(w, http.StatusOK, map[string]any{"verified": true, "expires_at": out.ExpiresAt})
}

func (h identities) confirmCompanies(r *http.Request, session authority.Session, at time.Time) error {
	opened, err := h.store.ManagedSessions(r.Context(), session)
	if err != nil {
		return err
	}
	by := map[ids.ID][]ids.ID{}
	for _, o := range opened {
		if o.Origin == authority.Business {
			by[o.AccountID] = append(by[o.AccountID], o.SessionID)
		}
	}
	for account, list := range by {
		if err := h.company.Confirmed(atOrigin(r).Context(), account, list, at); err != nil {
			return err
		}
	}
	return nil
}

// identityLogin starts attaching an earlier company sign-in to the signed-in
// person. The code goes to that sign-in's own address.
func (h identities) identityLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !h.read(w, r, &in) {
		return
	}
	session, who, ok := h.person(w, r)
	if !ok {
		return
	}
	attached, err := h.store.CompanyAccount(r.Context(), session)
	if err == nil && !attached.IsZero() {
		err = apperrors.Conflict("COMPANY_IDENTITY_ATTACHED", "Your account already has a company sign-in attached.")
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if parsed, perr := mail.ParseAddress(email); err == nil && (perr != nil || parsed.Address != email || len(email) > 254) {
		err = apperrors.InvalidRequest("Send the email address of the company sign-in.")
	}
	var earlier ids.ID
	if err == nil {
		earlier, _, err = h.company.Holder(r.Context(), email)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	about := map[string]any{}
	if !earlier.IsZero() {
		about["account"] = earlier.String()
	}
	view, err := h.personal.StartCompanyLink(atOrigin(r).Context(), who.account, who.session, email, !earlier.IsZero(), about)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	noStore(w, http.StatusAccepted, view)
}

func (h identities) identityVerify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge ids.ID `json:"challenge_id,omitzero"`
		Factor    string `json:"mfa_token,omitempty"`
		Method    string `json:"method,omitempty"`
		Code      string `json:"code"`
		Consent   bool   `json:"consent"`
	}
	if !h.read(w, r, &in) {
		return
	}
	session, who, ok := h.person(w, r)
	if !ok {
		return
	}
	if !in.Consent {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Account linking requires explicit consent."))
		return
	}
	var earlier ids.ID
	var err error
	if in.Factor != "" {
		earlier, err = h.company.CompleteFactor(atOrigin(r).Context(), in.Factor, in.Code, in.Method == "RECOVERY_CODE")
	} else {
		var about map[string]any
		if about, err = h.personal.ConfirmCompanyLink(atOrigin(r).Context(), who.account, who.session, in.Challenge, in.Code); err == nil {
			raw, _ := about["account"].(string)
			if earlier, err = ids.ParseV7(raw); err != nil {
				err = apperrors.InvalidToken()
			}
		}
		if err == nil && h.askFactor(w, r, earlier, nil) {
			return
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	proven, err := h.company.OpenProven(atOrigin(r).Context(), earlier, time.Now().UTC())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	replaced, err := h.store.LinkReplacing(r.Context(), session, authority.OriginProof{Origin: authority.Business, AccountID: earlier, SessionID: proven,
		TokenID: ids.New(), ExpiresAt: time.Now().Add(time.Minute), Managed: true})
	if err != nil {
		h.closeCompany(r, earlier, proven)
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.PermissionDenied("This identity could not be linked. Confirm your second factor, then try again.")
		}
		domainkit.Fail(w, r, err)
		return
	}
	h.closeAll(r, replaced)
	h.attach(r, session)
	noStore(w, http.StatusOK, map[string]any{"status": "LINKED"})
}

// member is the signed-in person as the company origin knows them.
func (h identities) member(w http.ResponseWriter, r *http.Request) (authority.Session, business.Person, bool) {
	session, who, ok := h.person(w, r)
	if !ok {
		return session, business.Person{}, false
	}
	out := business.Person{ID: session.AccountID}
	var err error
	if out.Email, out.DisplayName, err = h.personal.Contact(r.Context(), who.account); err == nil {
		out.Account, err = h.store.CompanyAccount(r.Context(), session)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
	}
	return session, out, err == nil
}

// createCompany adds a company to the signed-in person's own identity.
func (h identities) createCompany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !h.read(w, r, &in) {
		return
	}
	session, who, ok := h.member(w, r)
	if !ok {
		return
	}
	made, err := h.company.CreateCompany(atOrigin(r).Context(), who, in.Name, r.Header.Get("Idempotency-Key"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.attach(r, session)
	noStore(w, http.StatusCreated, map[string]any{"organisation_id": made.OrganisationID, "organisation_state": made.OrganisationState})
}

// acceptInvitation joins a company with the signed-in person's own identity.
func (h identities) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"invitation_token"`
	}
	if !h.read(w, r, &in) {
		return
	}
	session, who, ok := h.member(w, r)
	if !ok {
		return
	}
	joined, err := h.company.AcceptInvitation(atOrigin(r).Context(), in.Token, r.Header.Get("X-Forwarded-For"), who)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.attach(r, session)
	noStore(w, http.StatusOK, joined)
}

// originAccess gives the signed-in person a short access token for the earlier
// personal or company API, so that nothing there needs a sign-in of its own.
func (h identities) originAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin       authority.Origin `json:"origin"`
		Organisation ids.ID           `json:"organisation_id,omitzero"`
	}
	if !h.read(w, r, &in) {
		return
	}
	if in.Origin != authority.Owner && in.Origin != authority.Business || (in.Origin == authority.Business) == in.Organisation.IsZero() {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Send origin OWNER, or BUSINESS with an organisation_id."))
		return
	}
	session, who, ok := h.person(w, r)
	if !ok {
		return
	}
	var token string
	var expires time.Time
	var err error
	if in.Origin == authority.Owner {
		token, expires, err = h.personal.Access(r.Context(), who.account, who.session)
	} else {
		scope, serr := h.store.CompanyScope(r.Context(), session, in.Organisation)
		if errors.Is(serr, authority.ErrUnavailable) {
			h.attach(r, session) // the membership may be newer than this session
			scope, serr = h.store.CompanyScope(r.Context(), session, in.Organisation)
		}
		if serr != nil {
			h.inaccessible(w, r, serr)
			return
		}
		token, expires, err = h.company.Access(r.Context(), scope.AccountID, scope.SessionID)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := map[string]any{"origin": in.Origin, "access_token": token, "token_type": "Bearer", "expires_at": expires}
	if !in.Organisation.IsZero() {
		out["organisation_id"] = in.Organisation
	}
	noStore(w, http.StatusOK, out)
}
