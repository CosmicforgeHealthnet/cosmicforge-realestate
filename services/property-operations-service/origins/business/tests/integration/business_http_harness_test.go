package integration

import (
	"bytes"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
)

type businessHarness struct {
	t        *testing.T
	service  *businessauth.Service
	db       *testkit.Database
	server   *httptest.Server
	signer   *serviceauth.Signer
	domain   *businesshttp.Handler
	registry *serviceauth.Registry
}

type businessUser struct {
	person     businessauth.Person
	registered businessauth.Registered
	tokens     businessauth.Tokens
	email      string
}

func newBusinessHTTP(t *testing.T, provider verification.API, schemas ...fs.FS) *businessHarness {
	service, db := newBusinessAuth(t, schemas...)
	sealer, err := credentials.NewSealer("test-mfa-key", []byte("01234567890123456789012345678901"), nil)
	if err != nil {
		t.Fatal(err)
	}
	service.Sealer = sealer
	key := testkit.SigningKey(t, "test-gateway-key")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(platform.APIGateway, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.BusinessOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.APIGateway, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := businessauth.NewHandler(service, verifier)
	if err != nil {
		t.Fatal(err)
	}
	domain := businesshttp.Register(handler, provider, nil)
	domain.InvitationAcceptURL = "https://business.example.test/invitations/accept"
	server := httptest.NewServer(app.NewRouter(health.New("business-operations-service", "test", 0), handler.Router, domain.InternalDistributionRouter(verifier), domain.DistributionWebhookRouter(verifier)))
	t.Cleanup(server.Close)
	t.Cleanup(func() { validateStoredBusinessEvents(t, db.Pool) })
	return &businessHarness{t: t, service: service, db: db, server: server, signer: signer, domain: domain, registry: registry}
}

func (h *businessHarness) user() *businessUser {
	h.t.Helper()
	u := &businessUser{email: "business-" + ids.New().String() + "@example.test"}
	u.person = businessauth.Person{ID: ids.New(), Email: u.email, DisplayName: "Test Owner"}
	var err error
	if u.registered, err = h.service.CreateCompany(h.t.Context(), u.person, "Test Business", ids.New().String()); err != nil {
		h.t.Fatal(err)
	}
	if u.tokens, err = h.service.Open(h.t.Context(), u.registered.AccountID, u.registered.OrganisationID, "", nil); err != nil {
		h.t.Fatal(err)
	}
	return u
}

// secure records that the person just used their second factor.
func (h *businessHarness) secure(u *businessUser) {
	h.t.Helper()
	if err := h.service.Confirmed(h.t.Context(), u.registered.AccountID, []ids.ID{u.tokens.SessionID}, h.service.Now().UTC()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *businessHarness) call(u *businessUser, method, path string, body any, headers map[string]string) (int, []byte) {
	h.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, h.server.URL+"/api/v1/business"+path, bytes.NewReader(raw))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "command-"+ids.New().String())
	req.Header.Set("X-Request-ID", "business-domain-request")
	delegation := serviceauth.Delegation{}
	if u != nil {
		req.Header.Set("Authorization", "Bearer "+u.tokens.AccessToken)
		delegation.ActorDomain = platform.DomainBusinessOperations
		delegation.ActorID = u.registered.AccountID
		delegation.OrganizationID = u.registered.OrganisationID
	}
	signed, err := h.signer.TokenFor(string(platform.BusinessOperationsService), delegation)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+signed)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer response.Body.Close()
	out, err := io.ReadAll(response.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	return response.StatusCode, out
}

// lendPerson lets the helpers above create companies in an early schema;
// returnPerson leaves the accounts as that schema had them.
func lendPerson(migration []byte) []byte {
	return bytes.Replace(migration, []byte("-- +goose Down"), []byte("ALTER TABLE business_accounts ADD COLUMN person_id uuid UNIQUE;\n-- +goose Down"), 1)
}

func (h *businessHarness) returnPerson() {
	h.t.Helper()
	if _, err := h.db.Pool.Exec(h.t.Context(), `ALTER TABLE business_accounts DROP COLUMN person_id; INSERT INTO business_credentials(account_id,password_hash) SELECT id,'earlier' FROM business_accounts`); err != nil {
		h.t.Fatal(err)
	}
}
