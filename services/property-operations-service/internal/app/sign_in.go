package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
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

// Canonical sign-in. The origins stay the only owners of passwords, second
// factors, locks and rate limits: every credential goes to the origin's own
// route in this process and its tokens never leave it. What a client gets is
// one canonical session, or a set-up token that reaches these steps only.

type personalIdentity interface {
	ServeSignIn(w http.ResponseWriter, r *http.Request, path string, account, session ids.ID)
	PasswordMatches(ctx context.Context, email, password string) (bool, error)
	OpenManaged(r *http.Request, account ids.ID, method string, at, expires time.Time) (ids.ID, error)
	CloseManaged(r *http.Request, account ids.ID, sessions []ids.ID) error
}

type companyIdentity interface {
	ServeSignIn(w http.ResponseWriter, r *http.Request, path string, account, session ids.ID)
	OpenManaged(ctx context.Context, account ids.ID, companies []ids.ID, at time.Time, sameIdentity bool, expires time.Time) (map[ids.ID]ids.ID, error)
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
			"/auth/mfa/send":            h.sendCode,
			"/auth/mfa/verify":          h.verify,
			"/auth/setup/email/send":    h.sendEmail,
			"/auth/setup/email/confirm": h.confirmEmail,
			"/auth/setup/mfa/start":     h.startFactor,
			"/auth/setup/mfa/confirm":   h.confirmFactor,
			"/auth/setup/complete":      h.complete,
			"/auth/step-up/challenge":   h.challenge,
			"/auth/step-up":             h.stepUp,
			"/auth/password/forgot":     h.forgotPassword,
			"/auth/password/reset":      h.resetPassword,
			"/auth/password/change":     h.changePassword,
			"/auth/identities/login":    h.identityLogin,
			"/auth/identities/verify":   h.identityVerify,
			"/auth/invitations/accept":  h.acceptInvitation,
			"/auth/logout":              h.logout,
		} {
			r.Post(Prefix+path, serve)
		}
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

type identity struct {
	origin           authority.Origin
	account, session ids.ID
}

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
	if who.origin == authority.Business {
		h.company.ServeSignIn(a, req, path, who.account, who.session)
	} else {
		h.personal.ServeSignIn(a, req, path, who.account, who.session)
	}
	return a
}

type credentials struct {
	Origin   authority.Origin `json:"origin,omitempty"`
	Email    string           `json:"email"`
	Password string           `json:"password"`
}

type setupView struct {
	Status    string           `json:"status"`
	Origin    authority.Origin `json:"origin"`
	Token     string           `json:"setup_token,omitempty"`
	ExpiresAt *time.Time       `json:"expires_at,omitempty"`
	Required  []string         `json:"required"`
}

type signedIn struct {
	Status string           `json:"status"`
	Origin authority.Origin `json:"origin"`
	Tokens domainkit.Tokens `json:"tokens"`
}

func validOrigin(o authority.Origin) error {
	if o != authority.Owner && o != authority.Business {
		return apperrors.InvalidRequest("origin must be OWNER or BUSINESS.")
	}
	return nil
}

func (h identities) read(w http.ResponseWriter, r *http.Request, in any) bool {
	err := httpx.DecodeJSON(w, r, in, 16<<10)
	if err != nil {
		domainkit.Fail(w, r, err)
	}
	return err == nil
}

func (h identities) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		credentials
		DisplayName  string `json:"display_name"`
		Phone        string `json:"phone,omitempty"`
		Locale       string `json:"locale,omitempty"`
		Organisation string `json:"organisation_name,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	err := validOrigin(in.Origin)
	if err == nil && (in.Origin == authority.Owner) == (in.Organisation != "") {
		err = apperrors.InvalidRequest("Send organisation_name for a BUSINESS identity only.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if in.Origin == authority.Owner {
		h.signIn(w, r, in.Origin, h.call(r, identity{origin: in.Origin}, "/auth/register", map[string]any{
			"email": in.Email, "password": in.Password, "phone": in.Phone, "display_name": in.DisplayName, "locale": in.Locale}), false)
		return
	}
	made := h.call(r, identity{origin: in.Origin}, "/auth/register", map[string]any{
		"email": in.Email, "password": in.Password, "display_name": in.DisplayName, "organisation_name": in.Organisation})
	if !made.ok() {
		made.relay(w)
		return
	}
	h.signIn(w, r, in.Origin, h.passwordLogin(r, in.credentials), false)
}

func (h identities) passwordLogin(r *http.Request, in credentials) *answer {
	return h.call(r, identity{origin: in.Origin}, "/auth/login", map[string]any{"email": in.Email, "password": in.Password})
}

func (h identities) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !h.read(w, r, &in) {
		return
	}
	if in.Origin != "" {
		if err := validOrigin(in.Origin); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		h.signIn(w, r, in.Origin, h.passwordLogin(r, in), false)
		return
	}
	// One form serves both identities. The check signs nobody in and is always
	// followed by a login that counts a failure against its account.
	matches, err := h.personal.PasswordMatches(r.Context(), in.Email, in.Password)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !matches {
		in.Origin = authority.Business
		company := h.passwordLogin(r, in)
		if company.ok() {
			h.signIn(w, r, in.Origin, company, false)
			return
		}
		in.Origin = authority.Owner
		personal := h.passwordLogin(r, in)
		if company.status == http.StatusTooManyRequests || company.status >= 500 {
			personal = company
		}
		h.signIn(w, r, in.Origin, personal, false)
		return
	}
	in.Origin = authority.Owner
	h.signIn(w, r, in.Origin, h.passwordLogin(r, in), false)
}

// sessionAnswer covers the login answers of both origins.
type sessionAnswer struct {
	Tokens *struct {
		AccessToken string `json:"access_token"`
	} `json:"tokens"`
	MFA *struct {
		Token   string   `json:"mfa_token"`
		Methods []string `json:"methods"`
	} `json:"mfa"`
	// A company's second factor answers with the session itself.
	AccessToken    string `json:"access_token"`
	MFAToken       string `json:"mfa_token"`
	MFAKind        string `json:"mfa_kind"`
	DeliveryQueued bool   `json:"delivery_queued"`
}

// source answers with the next step and reports false, or returns the proof
// of the origin session that a password or second factor just opened.
func (h identities) source(w http.ResponseWriter, r *http.Request, origin authority.Origin, a *answer) (authority.OriginProof, bool) {
	var none authority.OriginProof
	if !a.ok() {
		a.relay(w)
		return none, false
	}
	var in sessionAnswer
	if err := a.decode(&in); err != nil {
		domainkit.Fail(w, r, err)
		return none, false
	}
	token, methods := in.MFAToken, []string{in.MFAKind, "RECOVERY_CODE"}
	if in.MFA != nil {
		token, methods = in.MFA.Token, in.MFA.Methods
	}
	if token != "" {
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, http.StatusOK, map[string]any{"status": "MFA_REQUIRED", "origin": origin,
			"mfa_token": string(origin) + "." + token, "methods": methods, "delivery_queued": in.DeliveryQueued})
		return none, false
	}
	if in.Tokens != nil {
		in.AccessToken = in.Tokens.AccessToken
	}
	if in.AccessToken == "" {
		domainkit.Fail(w, r, apperrors.Internal(errors.New("origin answered without a session")))
		return none, false
	}
	proof, err := h.proof(r, originProofRequest{Origin: origin, AccessToken: in.AccessToken})
	if err != nil {
		domainkit.Fail(w, r, err)
		return none, false
	}
	proof.Managed = true
	return proof, true
}

func (h identities) signIn(w http.ResponseWriter, r *http.Request, origin authority.Origin, a *answer, create bool) {
	if proof, ok := h.source(w, r, origin, a); ok {
		h.finish(w, r, proof, create)
	}
}

// finish opens the canonical session, or explains what is still missing.
func (h identities) finish(w http.ResponseWriter, r *http.Request, proof authority.OriginProof, create bool) {
	steps, err := h.store.SignInSteps(r.Context(), proof)
	if err == nil && len(steps) > 0 && (!create || len(steps) > 1 || steps[0] != authority.StepAccount) {
		h.pending(w, r, proof, steps)
		return
	}
	var issued sessions.Issued
	if err == nil {
		issued, err = h.store.Exchange(r.Context(), proof, h.sessionLifetime, create)
	}
	if err != nil {
		h.close(r, proof.Origin, proof.AccountID, proof.SessionID)
		h.sessionResponse(w, r, issued, err)
		return
	}
	h.attach(r, authority.Session{AccountID: issued.Session.Subject, SessionID: issued.Session.ID})
	tokens, err := h.tokens(issued)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, signedIn{"AUTHENTICATED", proof.Origin, tokens})
}

// pending hands out a set-up token while there is a step it can complete.
func (h identities) pending(w http.ResponseWriter, r *http.Request, proof authority.OriginProof, steps []string) {
	view := setupView{Status: "SETUP_REQUIRED", Origin: proof.Origin, Required: steps}
	if steps[0] == authority.StepSignIn {
		h.close(r, proof.Origin, proof.AccountID, proof.SessionID)
		view.Status = "SIGN_IN_REQUIRED"
	} else {
		setup, raw, err := h.store.OpenSetup(r.Context(), proof)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		view.Token, view.ExpiresAt = raw, &setup.ExpiresAt
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, view)
}

func (h identities) close(r *http.Request, origin authority.Origin, account, session ids.ID) {
	r = atOrigin(r)
	var err error
	if origin == authority.Business {
		err = h.company.CloseManaged(r.Context(), account, []ids.ID{session})
	} else {
		err = h.personal.CloseManaged(r, account, []ids.ID{session})
	}
	h.warn(r, "close source session", err)
}

func (h identities) warn(r *http.Request, what string, err error) {
	if err != nil && h.log != nil {
		h.log.WarnContext(r.Context(), "canonical sign-in: "+what, "error", err)
	}
}

// attach opens the sessions of the person's companies and linked identity. A
// failure leaves those workspaces unavailable until the next sign-in; it
// never widens access, so it does not undo the sign-in.
func (h identities) attach(r *http.Request, session authority.Session) {
	r = atOrigin(r)
	missing, err := h.store.MissingSessions(r.Context(), session)
	h.warn(r, "list workspaces to open", err)
	for _, m := range missing {
		var opened []authority.ManagedSession
		if m.Origin == authority.Business {
			var found map[ids.ID]ids.ID
			found, err = h.company.OpenManaged(r.Context(), m.AccountID, m.Organizations, m.SecondFactor, m.SameIdentity, m.ExpiresAt)
			for organization, id := range found {
				opened = append(opened, authority.ManagedSession{Origin: m.Origin, AccountID: m.AccountID, SessionID: id, Organization: organization})
			}
		} else {
			var id ids.ID
			id, err = h.personal.OpenManaged(r, m.AccountID, m.Method, m.SecondFactor, m.ExpiresAt)
			opened = append(opened, authority.ManagedSession{Origin: m.Origin, AccountID: m.AccountID, SessionID: id})
		}
		if err == nil {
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

type codeInput struct {
	Token         string `json:"mfa_token"`
	Method        string `json:"method"`
	Code          string `json:"code"`
	CreateAccount bool   `json:"create_account,omitempty"`
}

func splitToken(raw string) (authority.Origin, string, error) {
	origin, token, ok := strings.Cut(raw, ".")
	if !ok || token == "" || validOrigin(authority.Origin(origin)) != nil {
		return "", "", apperrors.InvalidToken()
	}
	return authority.Origin(origin), token, nil
}

func (h identities) sendCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token  string `json:"mfa_token"`
		Method string `json:"method"`
	}
	if !h.read(w, r, &in) {
		return
	}
	origin, token, err := splitToken(in.Token)
	if err == nil && origin == authority.Business {
		err = apperrors.InvalidRequest("A company code is sent when you sign in. Sign in again for a new one.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.call(r, identity{origin: origin}, "/auth/mfa/send", map[string]any{"mfa_token": token, "method": in.Method}).relay(w)
}

func (h identities) secondFactor(r *http.Request, in codeInput) (authority.Origin, *answer, error) {
	origin, token, err := splitToken(in.Token)
	if err != nil {
		return origin, nil, err
	}
	body := map[string]any{"mfa_token": token, "code": in.Code}
	if origin == authority.Business {
		body["recovery"] = in.Method == "RECOVERY_CODE"
	} else {
		body["method"] = in.Method
	}
	return origin, h.call(r, identity{origin: origin}, "/auth/mfa/verify", body), nil
}

func (h identities) verify(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if !h.read(w, r, &in) {
		return
	}
	origin, a, err := h.secondFactor(r, in)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.signIn(w, r, origin, a, in.CreateAccount)
}

func (h identities) setup(w http.ResponseWriter, r *http.Request, raw string) (authority.Setup, identity, bool) {
	setup, err := h.store.Setup(r.Context(), raw)
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.InvalidToken()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
	}
	return setup, identity{setup.Origin, setup.AccountID, setup.SessionID}, err == nil
}

func (h identities) emailStep(w http.ResponseWriter, r *http.Request, raw, path string, body any) {
	_, who, ok := h.setup(w, r, raw)
	if !ok {
		return
	}
	if who.origin != authority.Owner {
		domainkit.Fail(w, r, apperrors.InvalidRequest("This identity has no email verification step."))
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
		Token    string `json:"setup_token"`
		Password string `json:"password,omitempty"`
		Kind     string `json:"kind,omitempty"`
		Phone    string `json:"phone,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	_, who, ok := h.setup(w, r, in.Token)
	if !ok {
		return
	}
	if who.origin == authority.Business {
		h.call(r, who, "/auth/mfa/enrol", map[string]any{"password": in.Password, "kind": in.Kind, "phone": in.Phone}).relay(w)
		return
	}
	if in.Kind != "" && in.Kind != "TOTP" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Enrol an authenticator app (TOTP) first."))
		return
	}
	h.call(r, who, "/me/mfa/totp/setup", struct{}{}).relay(w)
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
	path := "/me/mfa/totp/confirm"
	if who.origin == authority.Business {
		path = "/auth/mfa/confirm"
	}
	a := h.call(r, who, path, map[string]any{"code": in.Code})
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
		steps, err = h.store.SignInSteps(r.Context(), setup.Proof())
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"recovery_codes": out.Codes, "required": append([]string{}, steps...)})
}

func (h identities) complete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token         string `json:"setup_token"`
		CreateAccount bool   `json:"create_account,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	setup, _, ok := h.setup(w, r, in.Token)
	if !ok {
		return
	}
	steps, err := h.store.SignInSteps(r.Context(), setup.Proof())
	if err != nil {
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.InvalidToken()
		}
		domainkit.Fail(w, r, err)
		return
	}
	if len(steps) > 0 && steps[0] != authority.StepSignIn && (len(steps) > 1 || !in.CreateAccount) {
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, http.StatusOK, setupView{Status: "SETUP_REQUIRED", Origin: setup.Origin, Required: steps})
		return
	}
	if err := h.store.CloseSetup(r.Context(), setup.ID); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	h.finish(w, r, setup.Proof(), in.CreateAccount)
}

// selected is the identity behind the selected workspace, or the one the
// person signed in with when none is selected.
func (h identities) selected(w http.ResponseWriter, r *http.Request) (identity, bool) {
	session, workspace, ok := h.actor(w, r)
	if !ok {
		return identity{}, false
	}
	var scope authority.OriginScope
	var origin authority.Origin
	var err error
	if workspace.IsZero() {
		origin, scope, err = h.store.PrimaryScope(r.Context(), session)
	} else {
		for _, origin = range []authority.Origin{authority.Owner, authority.Business} {
			if scope, err = h.store.WorkspaceScope(r.Context(), session, workspace, origin); !errors.Is(err, authority.ErrUnavailable) {
				break
			}
		}
	}
	if err != nil {
		h.inaccessible(w, r, err)
		return identity{}, false
	}
	return identity{origin, scope.AccountID, scope.SessionID}, true
}

func (h identities) challenge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Method string `json:"method,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	who, ok := h.selected(w, r)
	if !ok {
		return
	}
	if who.origin == authority.Business {
		h.call(r, who, "/auth/mfa/challenge", struct{}{}).relay(w)
		return
	}
	h.call(r, who, "/auth/step-up/challenge", map[string]any{"method": in.Method}).relay(w)
}

func (h identities) stepUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Method    string  `json:"method,omitempty"`
		Password  string  `json:"password,omitempty"`
		Code      string  `json:"code,omitempty"`
		Challenge *ids.ID `json:"challenge_id,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	who, ok := h.selected(w, r)
	if !ok {
		return
	}
	var a *answer
	if who.origin == authority.Business {
		a = h.call(r, who, "/auth/mfa/verify", map[string]any{"code": in.Code, "recovery": in.Method == "RECOVERY_CODE"})
	} else {
		body := map[string]any{"method": in.Method, "password": in.Password, "code": in.Code}
		if in.Challenge != nil {
			body["challenge_id"] = in.Challenge
		}
		a = h.call(r, who, "/auth/step-up", body)
	}
	if !a.ok() {
		a.relay(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"verified": true, "origin": who.origin})
}

func (h identities) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin authority.Origin `json:"origin,omitempty"`
		Email  string           `json:"email,omitempty"`
		Phone  string           `json:"phone,omitempty"`
	}
	if !h.read(w, r, &in) || !h.recoverable(w, r, in.Origin) {
		return
	}
	h.call(r, identity{origin: authority.Owner}, "/auth/password/forgot", map[string]any{"email": in.Email, "phone": in.Phone}).relay(w)
}

func (h identities) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin    authority.Origin `json:"origin,omitempty"`
		Challenge string           `json:"challenge_id"`
		Code      string           `json:"code"`
		Password  string           `json:"new_password"`
	}
	if !h.read(w, r, &in) || !h.recoverable(w, r, in.Origin) {
		return
	}
	h.call(r, identity{origin: authority.Owner}, "/auth/password/reset", map[string]any{"challenge_id": in.Challenge, "code": in.Code, "new_password": in.Password}).relay(w)
}

// The company identity has never had password recovery. Say so rather than
// answer as if a message were on its way.
func (h identities) recoverable(w http.ResponseWriter, r *http.Request, origin authority.Origin) bool {
	if origin == "" || origin == authority.Owner {
		return true
	}
	domainkit.Fail(w, r, apperrors.New(http.StatusUnprocessableEntity, "RECOVERY_UNAVAILABLE", "Password recovery is not available for a company identity."))
	return false
}

func (h identities) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if !h.read(w, r, &in) {
		return
	}
	who, ok := h.selected(w, r)
	if !ok {
		return
	}
	path := "/me/password"
	if who.origin == authority.Business {
		path = "/auth/password/change"
	}
	h.call(r, who, path, map[string]any{"current_password": in.Current, "new_password": in.Next}).relay(w)
}

// identityLogin starts linking a second identity to a signed-in person.
func (h identities) identityLogin(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := h.actor(w, r); !ok {
		return
	}
	var in credentials
	if !h.read(w, r, &in) {
		return
	}
	if err := validOrigin(in.Origin); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	// A password alone never links an identity.
	if proof, ok := h.source(w, r, in.Origin, h.passwordLogin(r, in)); ok {
		h.unlinked(w, r, proof)
	}
}

func (h identities) unlinked(w http.ResponseWriter, r *http.Request, proof authority.OriginProof) {
	steps, err := h.store.SignInSteps(r.Context(), proof)
	if err == nil && len(steps) > 0 && steps[len(steps)-1] == authority.StepAccount {
		steps = steps[:len(steps)-1]
	}
	if err != nil || len(steps) == 0 {
		h.close(r, proof.Origin, proof.AccountID, proof.SessionID)
		if err == nil || errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.PermissionDenied("This identity could not be linked.")
		}
		domainkit.Fail(w, r, err)
		return
	}
	h.pending(w, r, proof, steps)
}

func (h identities) identityVerify(w http.ResponseWriter, r *http.Request) {
	session, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	var in struct {
		Token   string `json:"mfa_token"`
		Method  string `json:"method"`
		Code    string `json:"code"`
		Consent bool   `json:"consent"`
	}
	if !h.read(w, r, &in) {
		return
	}
	if !in.Consent {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Account linking requires explicit consent."))
		return
	}
	origin, a, err := h.secondFactor(r, codeInput{Token: in.Token, Method: in.Method, Code: in.Code})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	proof, ok := h.source(w, r, origin, a)
	if !ok {
		return
	}
	replaced, err := h.store.LinkReplacing(r.Context(), session, proof)
	if err != nil {
		h.close(r, proof.Origin, proof.AccountID, proof.SessionID)
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.PermissionDenied("This identity could not be linked. Confirm the identity you signed in with by a recent second factor, then try again.")
		}
		domainkit.Fail(w, r, err)
		return
	}
	h.closeAll(r, replaced)
	h.attach(r, session)
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"status": "LINKED", "origin": origin})
}

// acceptInvitation joins a company with the signed-in company identity, or
// activates a new one that then signs in here.
func (h identities) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token       string `json:"invitation_token"`
		Password    string `json:"password,omitempty"`
		DisplayName string `json:"display_name,omitempty"`
	}
	if !h.read(w, r, &in) {
		return
	}
	who := identity{origin: authority.Business}
	var session authority.Session
	p, _ := serviceauth.PrincipalFrom(r.Context())
	signedIn := p.Delegation.HasActor()
	if signedIn {
		var ok bool
		if session, _, ok = h.actor(w, r); !ok {
			return
		}
		scope, err := h.store.IdentityScope(r.Context(), session, authority.Business)
		if err != nil {
			if errors.Is(err, authority.ErrUnavailable) {
				err = apperrors.Conflict("COMPANY_IDENTITY_REQUIRED", "Link your company identity, then accept the invitation.")
			}
			domainkit.Fail(w, r, err)
			return
		}
		who.account, who.session = scope.AccountID, scope.SessionID
	}
	a := h.call(r, who, "/staff/invitations/accept", in)
	if a.ok() && signedIn {
		h.attach(r, session)
	}
	a.relay(w)
}
