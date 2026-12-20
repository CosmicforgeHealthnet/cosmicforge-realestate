package business

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Verify a real gateway or service assertion for the canonical receiver.
// The saved context is the only evidence available to the in-process bridge.
func canonicalRequest(t *testing.T, caller platform.Service, d serviceauth.Delegation, method, path, body string) *http.Request {
	t.Helper()
	key := testkit.SigningKey(t, "bridge-caller")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(caller, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: caller, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	token, err := signer.TokenFor(string(platform.PropertyOperationsService), d)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	p, err := verifier.Verify(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(serviceauth.HeaderServiceAuthorization, "Bearer "+token)
	return r.WithContext(serviceauth.WithPrincipal(r.Context(), p))
}

func gatewayActor() serviceauth.Delegation {
	return serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: ids.New(), ActorSessionID: ids.New(), OrganizationID: ids.New()}
}

func TestBusinessBridgeRequiresPrivateBinding(t *testing.T) {
	loader, _ := testIdentity(t)
	pool := new(pgxpool.Pool)
	a := app.App{Pool: pool, Outbox: outbox.NewStore(pool, "realestate"), Health: health.New(string(platform.BusinessOperationsService), "test", time.Second)}
	if err := a.EnableIdentity(loader); err != nil {
		t.Fatal(err)
	}
	api := API{router: a.Router}
	const path = "/api/v1/business/organisation"
	check := func(r *http.Request, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeCanonical(w, r, ids.New(), ids.New(), ids.New())
		if w.Code != status {
			t.Fatalf("%s got %d want %d", r.URL.Path, w.Code, status)
		}
	}
	forged := httptest.NewRequest("GET", path, nil)
	forged.Header.Set("X-Actor-ID", ids.New().String())
	forged.Header.Set("X-Actor-Session-ID", ids.New().String())
	check(forged, 401)
	for _, field := range []string{"domain", "session", "workspace"} {
		d := gatewayActor()
		switch field {
		case "domain":
			d.ActorDomain = platform.DomainBusinessOperations
		case "session":
			d.ActorSessionID = ids.Nil
		case "workspace":
			d.OrganizationID = ids.Nil
		}
		check(canonicalRequest(t, platform.APIGateway, d, "GET", path, ""), 401)
	}
	for _, p := range []string{"/api/v1/business/auth/login", "/api/v1/business/account", "/api/v1/business/staff/invitations/accept", "/api/v1/business/partner/v1/me", "/api/v1/business/../owner/profile", "/api/v1/business-operations/profile", "/internal/v1/business-supply/manager-authorizations/x"} {
		check(canonicalRequest(t, platform.APIGateway, gatewayActor(), "GET", p, ""), 404)
	}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, canonicalRequest(t, platform.APIGateway, gatewayActor(), "GET", path, ""))
	if w.Code != 401 {
		t.Fatal("normal HTTP accepted a canonical assertion")
	}
	const receipt = "/internal/v1/business-supply/channel-receipts"
	for _, tc := range []struct {
		caller platform.Service
		want   int
	}{
		{platform.APIGateway, 401}, {platform.PropertyManagerService, 403}, {platform.MarketplaceService, 400},
	} {
		req := canonicalRequest(t, tc.caller, serviceauth.Delegation{}, "POST", receipt, "{")
		w = httptest.NewRecorder()
		api.ServeInternal(w, req)
		if w.Code != tc.want {
			t.Fatalf("internal bridge %s got %d want %d", tc.caller, w.Code, tc.want)
		}
		w = httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != 401 {
			t.Fatal("ordinary request inherited internal bridge authority")
		}
	}
}
