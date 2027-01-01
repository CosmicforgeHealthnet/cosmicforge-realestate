package domainkit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Kit is a domainkit runtime behind an httptest server with a gateway signer.
type Kit struct {
	t       *testing.T
	RT      *domainkit.Runtime
	Server  *httptest.Server
	Gateway *serviceauth.Signer
	Signers map[platform.Service]*serviceauth.Signer
	inbox   *inbox
	// session is the signed-in session the gateway delegates.
	session ids.ID
	// agent is the User-Agent of the next calls.
	agent string
}

// inbox keeps every message by destination.
type inbox struct {
	mu   sync.Mutex
	sent map[string][]domainkit.CodeMessage
}

func (i *inbox) SendCode(_ context.Context, m domainkit.CodeMessage) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.sent[m.Destination] = append(i.sent[m.Destination], m)
	return nil
}

// mail returns all messages for destination once sending has settled.
func (k *Kit) mail(destination string) []domainkit.CodeMessage {
	k.RT.Accounts.Drain()
	k.inbox.mu.Lock()
	defer k.inbox.mu.Unlock()
	return k.inbox.sent[destination]
}

// code returns the newest code for destination.
func (k *Kit) code(destination string) string {
	k.t.Helper()
	sent := k.mail(destination)
	if len(sent) == 0 {
		k.t.Fatalf("no message for %s", destination)
	}
	return sent[len(sent)-1].Variables["code"]
}

// newKit builds a runtime for svc with extra migrations and mounts routes.
func newKit(t *testing.T, svc platform.Service, actor func(r chi.Router)) *Kit {
	t.Helper()
	db := testkit.NewDatabase(t, fstest.MapFS{"00001_platform.sql": &fstest.MapFile{Data: []byte(domainkit.BaseMigration)}, "00002_passwordless.sql": &fstest.MapFile{Data: []byte(domainkit.PasswordlessMigration)},
		"00003_holds.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nALTER TABLE domain_accounts ADD COLUMN held_status text;\n")}})
	registry := serviceauth.NewRegistry()
	signers := map[platform.Service]*serviceauth.Signer{}
	for _, s := range []platform.Service{platform.APIGateway, platform.BusinessOperationsService} {
		key := testkit.SigningKey(t, string(s)+"-k")
		if err := registry.Add(s, key.KID, key.PublicKey()); err != nil {
			t.Fatal(err)
		}
		signers[s], _ = serviceauth.NewSigner(serviceauth.SignerConfig{Service: s, Key: key})
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: svc, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	domain, _ := platform.DomainForService(svc)
	cfg := &domainkit.Config{Service: svc, Domain: domain, Area: domainkit.Areas[domain], Environment: "test", DatabaseURL: security.NewSecret(db.URL), DBMaxConns: 5,
		Identity: &serviceauth.Identity{Verifier: verifier}, TokenKey: testkit.SigningKey(t, "user-k"), AccessTTL: 15 * time.Minute, SessionTTL: 24 * time.Hour, SubjectPrefix: "realestate"}
	rt, err := domainkit.Open(context.Background(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	messages := &inbox{sent: map[string][]domainkit.CodeMessage{}}
	rt.Accounts.Codes = messages
	r := rt.Router()
	rt.ActorRoutes(r, actor)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &Kit{t: t, RT: rt, Server: srv, Gateway: signers[platform.APIGateway], Signers: signers, inbox: messages}
}

func (k *Kit) call(actor ids.ID, domain platform.Domain, method, path, key string, body any) (int, map[string]any) {
	k.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, k.Server.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if k.agent != "" {
		req.Header.Set("User-Agent", k.agent)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	d := serviceauth.Delegation{}
	if !actor.IsZero() {
		d.ActorDomain, d.ActorID, d.ActorSessionID = domain, actor, k.session
	}
	tok, err := k.Gateway.TokenFor(string(k.RT.Cfg.Service), d)
	if err != nil {
		k.t.Fatal(err)
	}
	req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return res.StatusCode, out
}

func TestDomainKitAccountsActorAuthAndIdempotentCommands(t *testing.T) {
	var k *Kit
	k = newKit(t, platform.ArtisanService, func(r chi.Router) {
		r.With(domainkit.RequireRole("ARTISAN")).Post("/notes", func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Text string `json:"text"`
			}
			k.RT.Command(w, r, "notes.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				return domainkit.Change{Status: 201, Body: map[string]any{"id": ids.New(), "text": in.Text}}, nil
			})
		})
	})
	k.RT.Accounts.DefaultRoles = []string{"ARTISAN"}
	base := "/api/v1/artisan"
	status, reg := k.call(ids.Nil, "", "POST", base+"/auth/register", "reg-1", map[string]any{"email": "Ada@Example.test", "phone": "+234 801-234-5678", "display_name": "Ada Artisan"})
	if status != 202 {
		t.Fatalf("register %d %v", status, reg)
	}
	status, login := k.call(ids.Nil, "", "POST", base+"/auth/otp/verify", "", map[string]any{"challenge_id": reg["data"].(map[string]any)["challenge_id"], "code": k.code("ada@example.test")})
	if status != 200 {
		t.Fatalf("login %d %v", status, login)
	}
	data := login["data"].(map[string]any)
	id, _ := ids.Parse(data["account_id"].(string))
	if status, _ = k.call(ids.Nil, "", "POST", base+"/auth/login", "", map[string]any{"email": "ada@example.test", "password": "correct horse battery"}); status != 400 {
		t.Fatalf("password sign-in %d", status)
	}
	refresh := data["refresh_token"].(string)
	if status, _ = k.call(ids.Nil, "", "POST", base+"/auth/refresh", "", map[string]any{"refresh_token": refresh}); status != 200 {
		t.Fatalf("refresh %d", status)
	}
	if status, _ = k.call(ids.Nil, "", "POST", base+"/auth/refresh", "", map[string]any{"refresh_token": refresh}); status != 401 {
		t.Fatalf("refresh token reuse %d", status)
	}
	if status, me := k.call(id, platform.DomainArtisan, "GET", base+"/me", "", nil); status != 200 || me["data"].(map[string]any)["email"] != "ada@example.test" {
		t.Fatalf("me %d %v", status, me)
	}
	// Another domain's actor is never accepted.
	if status, _ = k.call(id, platform.DomainMarketplace, "GET", base+"/me", "", nil); status != 401 {
		t.Fatalf("cross-domain actor %d", status)
	}
	s1, n1 := k.call(id, platform.DomainArtisan, "POST", base+"/notes", "note-1", map[string]any{"text": "hello"})
	s2, n2 := k.call(id, platform.DomainArtisan, "POST", base+"/notes", "note-1", map[string]any{"text": "hello"})
	if s1 != 201 || s2 != 201 || n1["data"].(map[string]any)["id"] != n2["data"].(map[string]any)["id"] {
		t.Fatalf("idempotent replay %d %d %v %v", s1, s2, n1, n2)
	}
	if status, _ = k.call(id, platform.DomainArtisan, "POST", base+"/notes", "note-1", map[string]any{"text": "different"}); status != 409 {
		t.Fatalf("key reuse with different body %d", status)
	}
	if err := database.WithTx(t.Context(), k.RT.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		return k.RT.Accounts.SetStatus(ctx, tx, id, "SUSPENDED")
	}); err != nil {
		t.Fatal(err)
	}
	if status, _ = k.call(id, platform.DomainArtisan, "GET", base+"/me", "", nil); status != 403 {
		t.Fatalf("suspended account %d", status)
	}
	var audits int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action='account.registered'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit %d %v", audits, err)
	}
	if _, err := k.RT.Pool.Exec(t.Context(), `DELETE FROM audit_events`); err == nil {
		t.Fatal("audit deleted")
	}
}

// CallBusiness sends a query as a query string (the client escapes paths).
func TestCallBusinessSendsQueryAsQueryString(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path + "|" + r.URL.RawQuery
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	t.Cleanup(srv.Close)
	key := testkit.SigningKey(t, "q-test")
	signer, _ := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.MarketplaceService, Key: key})
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.BusinessOperationsService), Tokens: signer, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	rt := &domainkit.Runtime{Business: c}
	id := ids.New()
	if err := rt.CallBusiness(context.Background(), ids.New(), "GET", "/reservations/"+id.String()+"?connection_id=abc", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got != domainkit.BusinessPrefix+"/reservations/"+id.String()+"|connection_id=abc" {
		t.Fatalf("request %s", got)
	}
}
