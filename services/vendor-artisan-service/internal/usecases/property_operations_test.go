package usecases

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func sourceSigner(t *testing.T, caller platform.Service) (*serviceauth.Signer, *serviceauth.Registry) {
	t.Helper()
	key := testkit.SigningKey(t, "artisan-counterpart")
	reg := serviceauth.NewRegistry()
	if err := reg.Add(caller, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: caller, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return signer, reg
}

func sourceRuntime(signer *serviceauth.Signer, endpoint string) *domainkit.Runtime {
	return &domainkit.Runtime{Cfg: &domainkit.Config{
		Service: platform.ArtisanService, Domain: platform.DomainArtisan,
		Identity: &serviceauth.Identity{Signer: signer},
		Loader:   config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": endpoint}),
	}}
}

func TestPropertyOperationsBinding(t *testing.T) {
	const base = "https://property-operations.test:8443"
	signer, _ := sourceSigner(t, platform.ArtisanService)
	badSigner, _ := sourceSigner(t, platform.MarketplaceService)
	a, b := &httpx.Client{}, &httpx.Client{}
	legacy := sourceRuntime(signer, "")
	legacy.Owner, legacy.Business = a, b
	legacy.Cfg.OwnerURL, legacy.Cfg.BusinessURL = "https://personal.test", "https://business.test"
	if err := BindPropertyOperations(legacy); err != nil || legacy.Owner != a || legacy.Business != b {
		t.Fatal("default changed legacy clients")
	}
	for _, raw := range []string{"ftp://wrong.test", "http://", base + "/unsafe", base + "?x=1", base + "#fragment", "https://foo@example.test", "http://invalid.test:65536", "https://test:0"} {
		if err := BindPropertyOperations(sourceRuntime(signer, raw)); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for name, change := range map[string]func(*domainkit.Config){
		"split personal": func(c *domainkit.Config) { c.OwnerURL = "https://personal.test" },
		"split business": func(c *domainkit.Config) { c.BusinessURL = "https://business.test" },
		"service":        func(c *domainkit.Config) { c.Service = platform.MarketplaceService },
		"domain":         func(c *domainkit.Config) { c.Domain = platform.DomainMarketplace },
		"identity":       func(c *domainkit.Config) { c.Identity = nil },
		"signer":         func(c *domainkit.Config) { c.Identity.Signer = badSigner },
	} {
		rt := sourceRuntime(signer, base)
		rt.Owner, rt.Business = a, b
		change(rt.Cfg)
		if _, err := Configure(rt); err == nil || rt.Owner != a || rt.Business != b {
			t.Errorf("invalid %s accepted or partial binding", name)
		}
	}
	rt := sourceRuntime(signer, base)
	rt.Owner, rt.Business = a, b
	rt.Cfg.BusinessURL, rt.Cfg.OwnerURL = base, base+"/"
	if _, err := Configure(rt); err != nil || rt.Owner == nil || rt.Business == nil || rt.Owner == rt.Business || rt.Owner == a || rt.Business == b {
		t.Fatalf("binding: %v", err)
	}
}

func TestPropertyOperationsIdentityIsolation(t *testing.T) {
	id := ids.New().String()
	actor := requestcontext.Actor{Domain: string(platform.DomainArtisan), ID: ids.New()}
	resident := requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: ids.New()}
	org := ids.New()
	personal := propertySource{personal: true}
	business := propertySource{}
	for _, tc := range []struct {
		source propertySource
		path   string
		values requestcontext.Values
	}{
		{personal, domainkit.OwnerPrefix + "/managed-supply/" + id, requestcontext.Values{Actor: actor}},
		{personal, domainkit.OwnerPrefix + "/procurement/requests/" + id, requestcontext.Values{OrganizationID: org}},
		{personal, domainkit.OwnerPrefix + "/maintenance-jobs/" + id + "/provider-payment", requestcontext.Values{}},
		{personal, domainkit.OwnerPrefix + "/maintenance-jobs/" + id + "/asset-service", requestcontext.Values{Actor: resident}},
		{personal, domainkit.OwnerPrefix + "/resident-visits/" + id + "/authority", requestcontext.Values{Actor: actor}},
		{personal, domainkit.OwnerPrefix + "/resident-visits/" + id + "/authority", requestcontext.Values{Actor: resident, OrganizationID: org}},
		{personal, domainkit.OwnerPrefix + "/maintenance-jobs/{id}/asset-service", requestcontext.Values{Actor: actor}},
		{personal, domainkit.OwnerPrefix + "/managed-supply/%2e%2e/" + id, requestcontext.Values{}},
		{personal, domainkit.BusinessPrefix + "/managed-supply/" + id, requestcontext.Values{}},
		{business, domainkit.BusinessPrefix + "/provider-assignments/" + id + "/payment", requestcontext.Values{Actor: actor, OrganizationID: org}},
		{business, domainkit.BusinessPrefix + "/provider-assignments/" + id + "/payment", requestcontext.Values{}},
		{business, domainkit.BusinessPrefix + "/partner-records/manager_assignment/" + id, requestcontext.Values{OrganizationID: org}},
		{business, domainkit.BusinessPrefix + "/partner-records/vendor_quote/" + id, requestcontext.Values{OrganizationID: org}},
		{business, domainkit.BusinessPrefix + "/managed-supply/not-an-id", requestcontext.Values{OrganizationID: org}},
		{business, domainkit.OwnerPrefix + "/managed-supply/" + id, requestcontext.Values{OrganizationID: org}},
	} {
		if dst, ok := tc.source.destination("GET", tc.path, tc.values); ok || dst != "" {
			t.Errorf("delegation accepted for %s", tc.path)
		}
	}
	if _, ok := personal.destination("POST", domainkit.OwnerPrefix+"/maintenance-jobs/"+id+"/provider-events", requestcontext.Values{Actor: actor}); ok {
		t.Error("event-only action exposed over HTTP")
	}
}

func TestPropertyOperationsSignedRoutes(t *testing.T) {
	signer, registry := sourceSigner(t, platform.ArtisanService)
	verifier := func(service platform.Service) *serviceauth.Verifier {
		v, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: service, Registry: registry})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	canonical, owner, business := verifier(platform.PropertyOperationsService), verifier(platform.IndividualOwnerService), verifier(platform.BusinessOperationsService)
	actor, resident, org, id := ids.New(), ids.New(), ids.New(), ids.New()
	trace := ids.New().String()
	ctx := requestcontext.WithRequestID(t.Context(), trace)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, err := canonical.Verify(r.Context(), token)
		if err != nil || p.Service != platform.ArtisanService {
			t.Errorf("wrong sender: %v", err)
			w.WriteHeader(401)
			return
		}
		for _, legacy := range []*serviceauth.Verifier{owner, business} {
			if _, err := legacy.Verify(r.Context(), token); !errors.Is(err, serviceauth.ErrWrongAudience) {
				t.Errorf("accepted by legacy audience: %v", err)
			}
		}
		d := p.Delegation
		if d.OriginalRequestID != trace || r.Header.Get("X-Request-ID") != trace {
			t.Error("request correlation lost")
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/internal/v1/property-operations/personal/maintenance-jobs/"):
			if d.ActorID != actor || d.ActorDomain != platform.DomainArtisan || !d.OrganizationID.IsZero() {
				t.Error("incorrect provider scope")
			}
		case strings.HasPrefix(r.URL.Path, "/internal/v1/property-operations/personal/resident-visits/"):
			if d.ActorID != resident || d.ActorDomain != platform.DomainMarketplace || !d.OrganizationID.IsZero() || r.URL.Query().Get("relationship") != "TENANT" {
				t.Error("incorrect resident scope")
			}
		case strings.HasPrefix(r.URL.Path, "/internal/v1/property-operations/personal/"):
			if !d.ActorID.IsZero() || d.ActorDomain != "" || !d.OrganizationID.IsZero() {
				t.Error("unexpected delegation for service-only grant")
			}
		case strings.HasPrefix(r.URL.Path, "/internal/v1/property-operations/business/"):
			if d.OrganizationID != org || !d.ActorID.IsZero() || d.ActorDomain != "" {
				t.Error("incorrect company scope")
			}
		default:
			t.Errorf("wrong receiver %s", r.URL.Path)
		}
		if r.Method == "POST" {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["evidence"] != id.String() || r.Header.Get("Idempotency-Key") != "artisan:"+id.String() {
				t.Error("command identity changed")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": r.Method + " " + r.URL.RequestURI()})
	}))
	defer server.Close()
	rt := sourceRuntime(signer, server.URL+"/")
	if err := BindPropertyOperations(rt); err != nil {
		t.Fatal(err)
	}
	personal := []string{"GET /project-authorizations/ID/charges/ID", "GET /maintenance-jobs/ID/provider-payment", "GET /maintenance-jobs/ID/asset-service", "POST /maintenance-jobs/ID/asset-service", "GET /managed-supply/ID", "GET /procurement/requests/ID", "GET /resident-visits/ID/authority?relationship=TENANT"}
	corporate := []string{"GET /project-authorizations/ID/charges/ID", "GET /provider-assignments/ID/payment?account_id=ACTOR", "GET /provider-assignments/ID/asset-service?account_id=ACTOR", "POST /provider-assignments/ID/asset-service?account_id=ACTOR", "GET /managed-supply/ID", "GET /procurement/requests/ID", "GET /partner-records/provider_assignment/ID?account_id=ACTOR", "POST /partner-records/provider_assignment/ID/transitions", "POST /partner-records/vendor_quote/ID/transitions"}
	if len(personal) != len(personalOperations) || len(corporate) != len(businessOperations) {
		t.Fatal("unreviewed provider operation")
	}
	replace := strings.NewReplacer("ID", id.String(), "ACTOR", actor.String())
	for _, origin := range []struct {
		view       string
		operations []string
	}{{"personal", personal}, {"business", corporate}} {
		for _, op := range origin.operations {
			method, path, _ := strings.Cut(replace.Replace(op), " ")
			expected := method + " /internal/v1/property-operations/" + origin.view + path
			var key string
			var body any
			if method == "POST" {
				key = "artisan:" + id.String()
				body = map[string]string{"evidence": id.String()}
			}
			var out string
			var err error
			switch {
			case origin.view == "business":
				c := requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainArtisan), ID: actor})
				err = rt.CallBusiness(c, org, method, path, key, body, &out)
			case strings.HasPrefix(path, "/maintenance-jobs/"):
				err = rt.CallOwner(ctx, actor, method, path, key, body, &out)
			default:
				endpoint, q, _ := strings.Cut(path, "?")
				var response struct{ Data string }
				req := httpx.Request{Method: method, Path: domainkit.OwnerPrefix + endpoint}
				c := ctx
				if q != "" {
					c = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: resident})
					req.Query = map[string][]string{"relationship": {"TENANT"}}
				}
				err = rt.Owner.Do(c, req, &response)
				out = response.Data
			}
			if err != nil || out != expected {
				t.Errorf("%s returned %q: %v", expected, out, err)
			}
		}
	}
}

func TestPropertyOperationsRejectsUnqualifiedInbound(t *testing.T) {
	signer, _ := sourceSigner(t, platform.ArtisanService)
	rt := sourceRuntime(signer, "https://property-operations.test")
	registry := serviceauth.NewRegistry()
	signers := map[platform.Service]*serviceauth.Signer{}
	for _, caller := range []platform.Service{platform.PropertyOperationsService, platform.IndividualOwnerService, platform.BusinessOperationsService} {
		key := testkit.SigningKey(t, "origin-"+string(caller))
		if err := registry.Add(caller, key.KID, key.PublicKey()); err != nil {
			t.Fatal(err)
		}
		s, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: caller, Key: key})
		if err != nil {
			t.Fatal(err)
		}
		signers[caller] = s
	}
	v, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.ArtisanService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	rt.Cfg.Identity.Verifier = v
	app, err := Configure(rt)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	rt.InternalRoutes(router, app.InternalCallers, app.Internal)
	// Trust in a key is insufficient. Neither a generic PO signer nor an
	// Owner signer can acquire Business authority by naming an organization.
	for _, tc := range []struct {
		sender, audience platform.Service
		path             string
		status           int
	}{
		{platform.PropertyOperationsService, platform.ArtisanService, "/artisans/search", 403},
		{platform.PropertyOperationsService, platform.ArtisanService, "/vendor-artisan/managed-supply/wholesale", 403},
		{platform.IndividualOwnerService, platform.ArtisanService, "/vendor-artisan/managed-supply/wholesale", 403},
		{platform.BusinessOperationsService, platform.PropertyOperationsService, "/vendor-artisan/managed-supply/wholesale", 401},
	} {
		token, err := signers[tc.sender].TokenFor(string(tc.audience), serviceauth.Delegation{OrganizationID: ids.New()})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/internal/v1"+tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s to %s on %s got %d want %d", tc.sender, tc.audience, tc.path, w.Code, tc.status)
		}
	}
}
