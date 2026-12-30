package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/logging"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

type fixture struct {
	inbox   *mailbox
	t       *testing.T
	rt      *domainkit.Runtime
	gateway *serviceauth.Signer
	foreign *serviceauth.Signer
	signers map[platform.Service]*serviceauth.Signer
	server  *httptest.Server
}

func newFixture(t *testing.T, setup ...func(*domainkit.Runtime) domainkit.App) *fixture {
	t.Helper()
	return newFixtureOn(t, testkit.NewDatabase(t, migrations.FS), setup...)
}

func newFixtureOn(t *testing.T, db *testkit.Database, setup ...func(*domainkit.Runtime) domainkit.App) *fixture {
	t.Helper()
	registry := serviceauth.NewRegistry()
	signers := map[platform.Service]*serviceauth.Signer{}
	for _, service := range []platform.Service{platform.APIGateway, platform.PropertyManagerService, platform.PropertyOperationsService, platform.MarketplaceService, platform.AdminService, platform.ProfessionalServicesService, platform.ArtisanService, platform.PaymentService} {
		key := testkit.SigningKey(t, string(service)+"-service")
		if err := registry.Add(service, key.KID, key.PublicKey()); err != nil {
			t.Fatal(err)
		}
		signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: service, Key: key})
		if err != nil {
			t.Fatal(err)
		}
		signers[service] = signer
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &domainkit.Config{
		Service: platform.PropertyOperationsService, Domain: platform.DomainPropertyOperations, Area: domainkit.Areas[platform.DomainPropertyOperations],
		DatabaseURL: security.NewSecret(db.URL), Environment: "test", DBMaxConns: 3, SubjectPrefix: "realestate",
		Identity: &serviceauth.Identity{Signer: signers[platform.PropertyOperationsService], Verifier: verifier},
		TokenKey: testkit.SigningKey(t, "po-user"), AccessTTL: time.Minute, SessionTTL: time.Hour,
	}
	rt, err := domainkit.Open(t.Context(), cfg, logging.Discard())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	build := app.Build
	if len(setup) > 0 {
		build = setup[0]
	}
	srv := httptest.NewServer(rt.Handler(build(rt)))
	t.Cleanup(srv.Close)
	return &fixture{t: t, rt: rt, gateway: signers[platform.APIGateway], foreign: signers[platform.PropertyManagerService], server: srv, signers: signers}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.rt.Pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) request(method, path string, signer *serviceauth.Signer, actor serviceauth.Delegation, want int) map[string]any {
	f.t.Helper()
	return f.requestBody(method, path, signer, actor, nil, want)
}

func (f *fixture) requestBody(method, path string, signer *serviceauth.Signer, actor serviceauth.Delegation, body any, want int) map[string]any {
	f.t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.server.URL+path, bytes.NewReader(data))
	if err != nil {
		f.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Workspace-ID", ids.New().String())
	if signer != nil {
		token, err := signer.TokenFor(string(platform.PropertyOperationsService), actor)
		if err != nil {
			f.t.Fatal(err)
		}
		req.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		f.t.Fatalf("%s %s returned %d, want %d", method, path, res.StatusCode, want)
	}
	if want == http.StatusNoContent {
		return nil
	}
	var out struct{ Data map[string]any }
	if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
		f.t.Fatal(err)
	}
	return out.Data
}
