package integration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/logging"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeNotify struct {
	mu       sync.Mutex
	sent     []notification.SendRequest
	keys     map[string]int
	mode     string // "" ok | "down" | "reject"
	accepted int
}

func (f *fakeNotify) Send(_ context.Context, req notification.SendRequest, key string) (notification.Accepted, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch f.mode {
	case "down":
		return notification.Accepted{}, errors.New("dial tcp: connection refused")
	case "reject":
		return notification.Accepted{}, &httpx.RemoteError{Service: "notification-service", Status: 422, Code: "TEMPLATE_VARIABLES_INVALID"}
	}
	if f.keys == nil {
		f.keys = map[string]int{}
	}
	f.keys[key]++
	f.sent = append(f.sent, req)
	f.accepted++
	return notification.Accepted{NotificationID: ids.New()}, nil
}

func (f *fakeNotify) set(mode string) { f.mu.Lock(); f.mode = mode; f.mu.Unlock() }

func (f *fakeNotify) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

func (f *fakeNotify) lastCode(t *testing.T, destination string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		r := f.sent[i]
		if r.TemplateKey == notification.TemplateVerificationCode && (r.Destinations.Email == destination || r.Destinations.Phone == destination) {
			return r.Variables["code"]
		}
	}
	t.Fatalf("no code sent to %s", destination)
	return ""
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type harness struct {
	verif          *fakeVerification
	media          *fakeMedia
	pay            *fakePayment
	esign          *fakeESign
	cal            *fakeCalendar
	fin            *fakeFinancing
	smart          *fakeSmartAccess
	customerNotify *fakeRecipientDomain
	managers       manager.API
	t              *testing.T
	db             *testkit.Database
	app            *app.App
	srv            *httptest.Server
	notify         *fakeNotify
	clock          *clock
	signers        map[platform.Service]*serviceauth.Signer
	userKey        jwt.SigningKey
}

var callers = []platform.Service{platform.APIGateway, platform.AdminService, platform.MarketplaceService,
	platform.PropertyManagerService, platform.NotificationService, platform.ArtisanService, platform.ProfessionalServicesService,
	platform.BusinessOperationsService, platform.PaymentService}

func testConfig(t *testing.T, dbURL string, identity *serviceauth.Identity, userKey jwt.SigningKey) *config.Config {
	p := usecases.DefaultPolicy()
	p.CodeSendLimit = 20
	p.Domain.PaymentReconcileAfter = 0
	return &config.Config{
		Environment: "test", DatabaseURL: security.NewSecret(dbURL), DBMaxConns: 20, Identity: identity,
		TokenIssuer: string(platform.IndividualOwnerService), TokenAudience: sharedauth.DefaultAudience, AccessTokenTTL: 15 * time.Minute,
		SigningKey: userKey, RetiredKeys: map[string]string{}, SessionLifetime: 30 * 24 * time.Hour, RefreshIdleTTL: 30 * 24 * time.Hour,
		StepUpWindow: 5 * time.Minute, CodePepper: security.NewSecret(strings.Repeat("p", 32)),
		MFAKeyID: "mfa-1", MFAKey: bytes.Repeat([]byte{9}, 32), TOTPIssuer: "CosmicForge Owner", Policy: p,
		SessionRetention: 90 * 24 * time.Hour, NotificationServiceURL: "http://notification.invalid", NotificationTimeout: time.Second,
		SubjectPrefix: "realestate",
	}
}

func newHarness(t *testing.T, opts ...func(*harness)) *harness {
	t.Helper()
	h := &harness{t: t, notify: &fakeNotify{}, clock: &clock{t: time.Now().UTC().Truncate(time.Second)}, signers: map[platform.Service]*serviceauth.Signer{},
		verif: newFakeVerification(), media: newFakeMedia()}
	for _, o := range opts {
		o(h)
	}
	h.db = originfixture.New(t, "po_owner", migrations.FS)
	reg := serviceauth.NewRegistry()
	for _, s := range callers {
		k := testkit.SigningKey(t, string(s)+"-1")
		_ = reg.Add(s, k.KID, k.PublicKey())
		h.signers[s], _ = serviceauth.NewSigner(serviceauth.SignerConfig{Service: s, Key: k})
	}
	self := testkit.SigningKey(t, "io-svc-1")
	selfSigner, _ := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.IndividualOwnerService, Key: self})
	verifier, _ := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.IndividualOwnerService, Registry: reg})
	h.userKey = testkit.SigningKey(t, "io-user-1")
	cfg := testConfig(t, h.db.URL, &serviceauth.Identity{Signer: selfSigner, Verifier: verifier}, h.userKey)
	var err error
	ov := app.Overrides{Notify: h.notify, Now: h.clock.now, Verification: h.verif, Media: h.media}
	if h.pay != nil {
		ov.Payment = h.pay
	}
	if h.esign != nil {
		ov.ESign = h.esign
	}
	if h.cal != nil {
		ov.CalendarSync = h.cal
	}
	if h.fin != nil {
		ov.Financing = h.fin
	}
	if h.smart != nil {
		ov.SmartAccess = h.smart
	}
	if h.customerNotify != nil {
		ov.CustomerNotify = h.customerNotify
	}
	if h.managers != nil {
		ov.Managers = h.managers
	}
	logger := logging.Discard()
	if os.Getenv("CF_TEST_LOG") != "" {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	h.app, err = app.BuildOnPool(cfg, logger, ov, h.db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.app.Close)
	h.srv = httptest.NewServer(h.app.Router)
	t.Cleanup(h.srv.Close)
	return h
}

type call struct {
	method, path string
	body         any
	rawBody      []byte
	token        string // owner access token (Authorization)
	// gateway emulation (public routes): when noGateway is false the
	// harness adds the api-gateway service token with the actor taken from
	// token's subject, exactly as the gateway does after verifying it.
	noGateway   bool
	gatewayAs   platform.Service // default api-gateway
	actorDomain platform.Domain  // override asserted actor (forgery tests)
	actorID     ids.ID
	// internal routes
	as       platform.Service
	delegate *serviceauth.Delegation
	key      string
	headers  map[string]string
}

type result struct {
	status int
	body   []byte
	header http.Header
}

func (r result) data(t *testing.T, v any) {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r.body, &env); err != nil || env.Data == nil {
		t.Fatalf("no data envelope (%d): %s", r.status, r.body)
	}
	if err := json.Unmarshal(env.Data, v); err != nil {
		t.Fatal(err)
	}
}

func (r result) code() string {
	var env apperrors.Envelope
	_ = json.Unmarshal(r.body, &env)
	return env.Error.Code
}

func tokenSubject(tok string) ids.ID {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return ids.Nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ids.Nil
	}
	var c struct {
		Sub string `json:"sub"`
	}
	_ = json.Unmarshal(b, &c)
	id, _ := ids.ParseV7(c.Sub)
	return id
}

func (h *harness) do(c call) result {
	h.t.Helper()
	var rdr io.Reader
	switch {
	case c.rawBody != nil:
		rdr = bytes.NewReader(c.rawBody)
	case c.body != nil:
		b, _ := json.Marshal(c.body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(c.method, h.srv.URL+c.path, rdr)
	if rdr != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set("Idempotency-Key", c.key)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	if strings.HasPrefix(c.path, "/internal/") {
		if c.as != "" {
			d := serviceauth.Delegation{}
			if c.delegate != nil {
				d = *c.delegate
			}
			tok, _ := h.signers[c.as].TokenFor(string(platform.IndividualOwnerService), d)
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	} else {
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		if !c.noGateway {
			as := c.gatewayAs
			if as == "" {
				as = platform.APIGateway
			}
			d := serviceauth.Delegation{}
			if c.token != "" {
				d.ActorDomain, d.ActorID = platform.DomainIndividualOwner, tokenSubject(c.token)
			}
			if c.actorDomain != "" {
				d.ActorDomain, d.ActorID = c.actorDomain, c.actorID
			}
			if d.ActorID.IsZero() {
				d.ActorDomain = ""
			}
			tok, _ := h.signers[as].TokenFor(string(platform.IndividualOwnerService), d)
			req.Header.Set("X-Service-Authorization", "Bearer "+tok)
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return result{status: resp.StatusCode, body: b, header: resp.Header}
}

func (h *harness) expect(r result, status int, code string) {
	h.t.Helper()
	if r.status != status || (code != "" && r.code() != code) {
		h.t.Fatalf("want %d %s, got %d %s", status, code, r.status, r.body)
	}
}

type owner struct {
	secureFixture bool
	id            ids.ID
	email         string
	phone         string
	access        string
	refresh       string
	session       ids.ID
	device        string
}

type authResult struct {
	Status            string                     `json:"status"`
	Account           *usecases.AccountView      `json:"account"`
	Tokens            *usecases.TokenPair        `json:"tokens"`
	MFA               *usecases.MFAChallengeView `json:"mfa"`
	EmailVerification *usecases.ChallengeView    `json:"email_verification"`
}

func (o *owner) apply(a authResult) {
	o.access, o.refresh, o.session = a.Tokens.AccessToken, a.Tokens.RefreshToken, a.Tokens.SessionID
}

func (h *harness) auth(path, device string, body map[string]any) (result, authResult) {
	h.t.Helper()
	hdr := map[string]string{}
	if device != "" {
		hdr["X-Device-ID"], hdr["X-Device-Platform"] = device, "ios"
	}
	r := h.do(call{method: "POST", path: "/api/v1/owner/auth/" + path, headers: hdr, body: body})
	var a authResult
	if r.status == 200 {
		r.data(h.t, &a)
	}
	return r, a
}

// register creates an account with an email address and a phone number. The code
// sent to the address activates it; without that the test gives it a session
// directly, because nobody can sign in to an unproven account.
func (h *harness) register(activate bool) *owner {
	h.t.Helper()
	tail := ids.New().String()[24:]
	o := &owner{email: "owner-" + tail + "@example.com", phone: fmt.Sprintf("+23480%08d", h.count("SELECT count(*) FROM owner_accounts")+1), device: "device-" + ids.New().String()}
	r, _ := h.auth("register", o.device, map[string]any{"email": strings.ToUpper(o.email), "phone": o.phone, "display_name": "Ada Owner"})
	h.expect(r, 202, "")
	var ch usecases.ChallengeView
	r.data(h.t, &ch)
	h.app.Service.Wait()
	if activate {
		r, a := h.auth("otp/verify", o.device, map[string]any{"challenge_id": ch.ChallengeID, "code": h.notify.lastCode(h.t, o.email)})
		h.expect(r, 200, "")
		o.id = a.Account.AccountID
		o.apply(a)
		return o
	}
	if err := h.db.Pool.QueryRow(context.Background(), "SELECT account_id FROM owner_accounts WHERE email=$1", o.email).Scan(&o.id); err != nil {
		h.t.Fatal(err)
	}
	o.session = ids.New()
	if _, err := h.db.Pool.Exec(context.Background(), `INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,auth_method,authenticated_at)
		VALUES($1,$2,$3,$4,$3,'EMAIL_OTP',$3)`, o.session, o.id, h.clock.now(), h.clock.now().Add(time.Hour)); err != nil {
		h.t.Fatal(err)
	}
	access, _, err := h.app.Service.Access(context.Background(), o.id, o.session)
	if err != nil {
		h.t.Fatal(err)
	}
	o.access = access
	return o
}

func (h *harness) login(o *owner, device string) (result, authResult) {
	h.t.Helper()
	r, _ := h.auth("login", device, map[string]any{"email": o.email})
	h.expect(r, 202, "")
	var ch usecases.ChallengeView
	r.data(h.t, &ch)
	h.app.Service.Wait()
	r, a := h.auth("otp/verify", device, map[string]any{"challenge_id": ch.ChallengeID, "code": h.notify.lastCode(h.t, o.email)})
	if o.secureFixture && a.MFA != nil {
		sent, _ := h.auth("mfa/send", "", map[string]any{"mfa_token": a.MFA.MFAToken, "method": "SMS"})
		h.expect(sent, 202, "")
		r, a = h.auth("mfa/verify", device, map[string]any{"mfa_token": a.MFA.MFAToken, "method": "SMS", "code": h.notify.lastCode(h.t, o.phone)})
		h.expect(r, 200, "")
	}
	return r, a
}

// stepUp proves the person again with a code sent to their email address.
func (h *harness) stepUp(o *owner) {
	h.t.Helper()
	r := h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up/challenge", token: o.access, body: map[string]any{"method": "EMAIL"}})
	h.expect(r, 202, "")
	var ch usecases.ChallengeView
	r.data(h.t, &ch)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up", token: o.access,
		body: map[string]any{"method": "EMAIL", "challenge_id": ch.ChallengeID, "code": h.notify.lastCode(h.t, o.email)}}), 200, "")
}

func (h *harness) secure(o *owner) {
	h.t.Helper()
	post := func(path string, status int, body map[string]any) (ch usecases.ChallengeView) {
		h.t.Helper()
		r := h.do(call{method: "POST", path: "/api/v1/owner" + path, token: o.access, body: body})
		h.expect(r, status, "")
		if status == 202 {
			r.data(h.t, &ch)
		}
		return ch
	}
	if !o.secureFixture {
		ch := post("/me/phone/verification", 202, map[string]any{"phone": o.phone})
		post("/me/phone/verification/confirm", 200, map[string]any{"challenge_id": ch.ChallengeID, "code": h.notify.lastCode(h.t, o.phone)})
		post("/me/mfa/totp/setup", 201, nil)
		post("/me/mfa/totp/confirm", 200, map[string]any{"code": totp(h.totpSecret(o), h.clock.now(), 0)})
		o.secureFixture = true
	}
	ch := post("/auth/step-up/challenge", 202, map[string]any{"method": "SMS"})
	post("/auth/step-up", 200, map[string]any{"method": "SMS", "challenge_id": ch.ChallengeID, "code": h.notify.lastCode(h.t, o.phone)})
}

func (h *harness) status(id ids.ID) string {
	h.t.Helper()
	var s string
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT status FROM owner_accounts WHERE account_id=$1`, id).Scan(&s); err != nil {
		h.t.Fatal(err)
	}
	return s
}

func (h *harness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func (h *harness) totpSecret(o *owner) []byte {
	h.t.Helper()
	var id ids.ID
	var ct []byte
	var kid string
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT credential_id, secret_ciphertext, key_id FROM mfa_totp_credentials
		WHERE account_id=$1 AND status IN ('PENDING','ACTIVE') ORDER BY created_at DESC LIMIT 1`, o.id).Scan(&id, &ct, &kid); err != nil {
		h.t.Fatal(err)
	}
	s, _ := credentials.NewSealer("mfa-1", bytes.Repeat([]byte{9}, 32), nil)
	secret, err := s.Open(kid, ct, []byte("owner-totp:"+o.id.String()+":"+id.String()))
	if err != nil {
		h.t.Fatal(err)
	}
	return secret
}

func adminActor() *serviceauth.Delegation {
	return &serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
}
