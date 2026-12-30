package app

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
	key := testkit.SigningKey(t, "pm-counterpart")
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
		Service: platform.PropertyManagerService, Domain: platform.DomainPropertyManager,
		Identity: &serviceauth.Identity{Signer: signer},
		Loader:   config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": endpoint}),
	}}
}

func TestPropertyOperationsBinding(t *testing.T) {
	const base = "https://property-operations.test:8443"
	signer, _ := sourceSigner(t, platform.PropertyManagerService)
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

func TestPropertyOperationsRejectsScopeConfusion(t *testing.T) {
	signer, _ := sourceSigner(t, platform.PropertyManagerService)
	actor := requestcontext.Actor{Domain: string(platform.DomainPropertyManager), ID: ids.New()}
	alien := requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: ids.New()}
	org := ids.New()
	for _, tc := range []struct {
		personal bool
		values   requestcontext.Values
	}{
		{true, requestcontext.Values{}},
		{true, requestcontext.Values{Actor: alien}},
		{true, requestcontext.Values{Actor: actor, OrganizationID: org}},
		{false, requestcontext.Values{Actor: actor, OrganizationID: org}},
		{false, requestcontext.Values{Actor: actor}},
		{false, requestcontext.Values{}},
	} {
		binding := sourceBinding{personal: tc.personal, signer: signer}
		token, err := binding.Token(requestcontext.With(t.Context(), tc.values), string(platform.PropertyOperationsService))
		if !errors.Is(err, serviceauth.ErrBadDelegation) || token != "" {
			t.Errorf("invalid delegation: %v", err)
		}
	}
	binding := sourceBinding{personal: true, signer: signer}
	if _, err := binding.Token(requestcontext.With(t.Context(), requestcontext.Values{Actor: actor}), string(platform.IndividualOwnerService)); !errors.Is(err, serviceauth.ErrWrongAudience) {
		t.Fatalf("audience: %v", err)
	}
	id := ids.New().String()
	for _, tc := range []struct {
		personal     bool
		method, path string
	}{
		{true, "GET", domainkit.BusinessPrefix + "/manager-authorizations/" + id},
		{false, "GET", domainkit.OwnerPrefix + "/manager-authorizations/" + id},
		{false, "GET", domainkit.BusinessPrefix + "/partner-records/other/" + id},
		{true, "GET", domainkit.OwnerPrefix + "/manager-records/" + id},
		{true, "GET", domainkit.OwnerPrefix + "/manager-authorizations/{id}"},
		{true, "GET", domainkit.OwnerPrefix + "/manager-authorizations/not-an-id"},
		{true, "POST", domainkit.OwnerPrefix + "/manager-authorizations/" + id},
		{true, "GET", domainkit.OwnerPrefix + "/../delegated-commands/" + id},
		{true, "GET", domainkit.OwnerPrefix + "/delegated-commands%2F" + id},
		{true, "GET", domainkit.OwnerPrefix + "/managed/properties/" + id},
		{false, "DELETE", domainkit.BusinessPrefix + "/delegated-commands/" + id},
	} {
		if target, ok := (sourceBinding{personal: tc.personal}).destination(tc.method, tc.path); ok || target != "" {
			t.Errorf("accepted %s %s", tc.method, tc.path)
		}
	}
}

// Exercise the actual typed clients and signing pipeline for every PM route.
func TestPropertyOperationsSignedRoutes(t *testing.T) {
	signer, registry := sourceSigner(t, platform.PropertyManagerService)
	verifier := func(service platform.Service) *serviceauth.Verifier {
		v, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: service, Registry: registry})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	canonical, owner, business := verifier(platform.PropertyOperationsService), verifier(platform.IndividualOwnerService), verifier(platform.BusinessOperationsService)
	manager, org, assignment, command := ids.New(), ids.New(), ids.New(), ids.New()
	trace := ids.New().String()
	ctx := requestcontext.With(t.Context(), requestcontext.Values{RequestID: trace, Actor: requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: ids.New()}, OrganizationID: ids.New()})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, err := canonical.Verify(r.Context(), token)
		if err != nil || p.Service != platform.PropertyManagerService {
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
		case strings.HasPrefix(r.URL.Path, "/internal/v1/property-operations/personal/"):
			if d.ActorID != manager || d.ActorDomain != platform.DomainPropertyManager || !d.OrganizationID.IsZero() {
				t.Error("incorrect personal scope")
			}
		case strings.HasPrefix(r.URL.Path, "/internal/v1/property-operations/business/"):
			if d.OrganizationID != org || !d.ActorID.IsZero() || d.ActorDomain != "" {
				t.Error("incorrect business scope")
			}
		default:
			t.Errorf("wrong receiver %s", r.URL.Path)
		}
		if r.Method == "POST" {
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["digest"] != "bound" || body["assignment_id"] != assignment.String() || body["command_id"] != command.String() || r.Header.Get("Idempotency-Key") != "pm-command:"+command.String() {
				t.Error("command identity changed")
			}
		} else if q := r.URL.Query(); q.Get("account_id") != manager.String() || q.Get("capability") != "maintenance:write&other" || len(q) != 2 {
			t.Error("query changed")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"operation": r.Method + " " + r.URL.Path}})
	}))
	defer server.Close()
	rt := sourceRuntime(signer, server.URL+"/")
	if err := BindPropertyOperations(rt); err != nil {
		t.Fatal(err)
	}
	common := []string{"GET /manager-authorizations/ID", "GET /manager-agreements/ID/verified-revenue", "GET /delegated-commands/ID", "POST /delegated-commands", "GET /manager-approval-requests/ID", "POST /manager-approval-requests", "POST /manager-approval-requests/ID/withdraw"}
	personal := []string{"GET /manager-assignments/ID/hospitality-kpis", "GET /managed/maintenance/ID"}
	for _, kind := range strings.Fields("applications commercial deposit-obligations land listings maintenance professional-appointments rent-obligations reservations sales supply-handovers tenancies viewings") {
		personal = append(personal, "GET /managed/properties/ID/"+kind)
	}
	corporate := []string{"GET /manager-records/ID", "GET /partner-records/manager_assignment/ID", "GET /manager-kpis/ID", "POST /manager-assignments/ID/maintenance-requests"}
	if len(common) != len(commonOperations) || len(personal) != len(personalOperations) || len(corporate) != len(businessOperations) {
		t.Fatal("unreviewed PM source route")
	}
	for _, origin := range []struct {
		view       string
		operations []string
	}{{"personal", personal}, {"business", corporate}} {
		for _, op := range append(origin.operations, common...) {
			method, path, _ := strings.Cut(strings.ReplaceAll(op, "ID", assignment.String()), " ")
			expected := method + " /internal/v1/property-operations/" + origin.view + path
			var key string
			var body any
			if method == "POST" {
				key = "pm-command:" + command.String()
				body = map[string]string{"command_id": command.String(), "assignment_id": assignment.String(), "digest": "bound"}
			} else {
				path += "?account_id=" + manager.String() + "&capability=maintenance%3Awrite%26other"
			}
			var out struct{ Operation string }
			var err error
			if origin.view == "personal" {
				err = rt.CallOwner(ctx, manager, method, path, key, body, &out)
			} else {
				err = rt.CallBusiness(ctx, org, method, path, key, body, &out)
			}
			if err != nil || out.Operation != expected {
				t.Errorf("%s returned %q: %v", expected, out.Operation, err)
			}
		}
	}
}
