package usecases

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	key := testkit.SigningKey(t, "professional-counterpart")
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
		Service: platform.ProfessionalServicesService, Domain: platform.DomainProfessionalServices,
		Identity: &serviceauth.Identity{Signer: signer},
		Loader:   config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": endpoint}),
	}}
}

func TestPropertyOperationsBinding(t *testing.T) {
	const base = "https://property-operations.test:8443"
	signer, _ := sourceSigner(t, platform.ProfessionalServicesService)
	badSigner, _ := sourceSigner(t, platform.MarketplaceService)
	a, b := &httpx.Client{}, &httpx.Client{}
	legacy := sourceRuntime(signer, "")
	legacy.Owner, legacy.Business = a, b
	legacy.Cfg.OwnerURL, legacy.Cfg.BusinessURL = "https://personal.test", "https://business.test"
	if _, err := Configure(legacy); err != nil || legacy.Owner != a || legacy.Business != b {
		t.Fatal("default changed legacy clients")
	}
	for _, raw := range []string{"ftp://wrong.test", "http://", base + "/unsafe", base + "?x=1", base + "#fragment", "https://foo@example.test", "http://invalid.test:65536", "https://test:0"} {
		if _, err := Configure(sourceRuntime(signer, raw)); err == nil {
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

func TestPropertyOperationsProjectSources(t *testing.T) {
	signer, registry := sourceSigner(t, platform.ProfessionalServicesService)
	verifier := func(service platform.Service) *serviceauth.Verifier {
		v, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: service, Registry: registry})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	canonical, owner, business := verifier(platform.PropertyOperationsService), verifier(platform.IndividualOwnerService), verifier(platform.BusinessOperationsService)
	signed := requestcontext.Actor{Domain: string(platform.DomainProfessionalServices), ID: ids.New()}
	provider := requestcontext.Actor{Domain: string(platform.DomainArtisan), ID: ids.New()}
	id, org := ids.New(), ids.New()
	digest := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, err := canonical.Verify(r.Context(), token)
		if err != nil || p.Service != platform.ProfessionalServicesService {
			t.Errorf("caller %v", err)
			w.WriteHeader(401)
			return
		}
		for _, legacy := range []*serviceauth.Verifier{owner, business} {
			if _, e := legacy.Verify(r.Context(), token); !errors.Is(e, serviceauth.ErrWrongAudience) {
				t.Errorf("legacy accepted canonical token: %v", e)
			}
		}
		d := p.Delegation
		if r.Method != "GET" || !d.OrganizationID.IsZero() {
			t.Error("grant scope changed")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/schedule"):
			if d.ActorID != provider.ID || d.ActorDomain != platform.DomainArtisan || r.URL.Query().Get("digest") != digest {
				t.Error("wrong schedule proof")
			}
		case strings.HasSuffix(r.URL.Path, "/defect-authority"):
			if d.HasActor() {
				t.Error("actor on service-only proof")
			}
		default:
			if d.ActorID != signed.ID || d.ActorDomain != platform.DomainProfessionalServices {
				t.Error("wrong grant actor")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": r.URL.Path})
	}))
	defer server.Close()
	rt := sourceRuntime(signer, server.URL)
	if _, err := Configure(rt); err != nil {
		t.Fatal(err)
	}
	s := svc{rt: rt}
	for domain, view := range map[platform.Domain]string{platform.DomainIndividualOwner: "personal", platform.DomainBusinessOperations: "business"} {
		client, base, err := s.projectSource(domain, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"", "/schedule", "/defect-authority"} {
			var out struct{ Data string }
			ctx := t.Context()
			req := httpx.Request{Method: "GET", Path: base + suffix}
			switch suffix {
			case "":
				ctx = requestcontext.WithActor(ctx, signed)
			case "/schedule":
				ctx = requestcontext.WithActor(ctx, provider)
				req.Query = map[string][]string{"digest": {digest}}
			}
			expected := "/internal/v1/property-operations/" + view + "/project-authorizations/" + id.String() + suffix
			if err := client.Do(ctx, req, &out); err != nil || out.Data != expected {
				t.Fatalf("%s got %s: %v", expected, out.Data, err)
			}
		}
	}
	if _, _, err := s.projectSource(platform.DomainPropertyOperations, id); err == nil {
		t.Fatal("unqualified source accepted")
	}
	biz, personal := propertySource{}, propertySource{personal: true}
	corporate := requestcontext.Values{OrganizationID: org}
	for _, tc := range []struct {
		source       propertySource
		method, path string
		values       requestcontext.Values
	}{
		{biz, "POST", domainkit.BusinessPrefix + "/partner-records/provider_assignment/" + id.String() + "/transitions", corporate},
		{biz, "POST", domainkit.BusinessPrefix + "/partner-records/progress_certification/" + id.String() + "/transitions", requestcontext.Values{Actor: signed, OrganizationID: org}},
		{biz, "GET", domainkit.BusinessPrefix + "/data-room-grants/" + id.String() + "/authorization", requestcontext.Values{Actor: signed}},
		{biz, "GET", domainkit.BusinessPrefix + "/project-authorizations/" + id.String() + "/defect-authority", corporate},
		{personal, "GET", domainkit.OwnerPrefix + "/project-authorizations/" + id.String(), corporate},
		{personal, "GET", domainkit.OwnerPrefix + "/project-authorizations/" + id.String(), requestcontext.Values{Actor: provider}},
		{personal, "GET", domainkit.OwnerPrefix + "/project-authorizations/not-an-id", requestcontext.Values{}},
		{personal, "GET", domainkit.OwnerPrefix + "/project-authorizations/{id}/schedule", requestcontext.Values{}},
		{personal, "GET", domainkit.BusinessPrefix + "/project-authorizations/" + id.String(), requestcontext.Values{}},
	} {
		if dst, ok := tc.source.destination(tc.method, tc.path, tc.values); ok || dst != "" {
			t.Errorf("improper source scope accepted %s", tc.path)
		}
	}
}
