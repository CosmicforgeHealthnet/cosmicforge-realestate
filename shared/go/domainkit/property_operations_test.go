package domainkit_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Transport convergence must preserve the calling manager, audience and
// delegation shape of each origin, even for an identical assignment ID.
func TestPropertyOperationsLegacyOriginsOnOneUpstream(t *testing.T) {
	const pm = platform.PropertyManagerService
	key := testkit.SigningKey(t, "origin-contract")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(pm, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: pm, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	verify := func(self platform.Service) *serviceauth.Verifier {
		v, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: self, Registry: registry})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	personal, business := verify(platform.IndividualOwnerService), verify(platform.BusinessOperationsService)
	manager, org, assignment, property := ids.New(), ids.New(), ids.New(), ids.New()
	path := "/manager-authorizations/" + assignment.String()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Get("property_id") != property.String() || r.URL.Query().Get("capability") != "property.view" {
			t.Error("wrong authorization target")
		}
		var good, bad *serviceauth.Verifier
		var scope string
		switch r.URL.Path {
		case "/internal/v1/owner" + path:
			good, bad, scope = personal, business, "personal"
		case "/internal/v1/business-supply" + path:
			good, bad, scope = business, personal, "business"
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, e := good.Verify(r.Context(), token)
		if e != nil || p.Service != pm {
			t.Errorf("%s manager identity: %v", scope, e)
			w.WriteHeader(401)
			return
		}
		if _, e = bad.Verify(r.Context(), token); !errors.Is(e, serviceauth.ErrWrongAudience) {
			t.Errorf("%s allowed opposite origin: %v", scope, e)
		}
		d := p.Delegation
		if scope == "personal" && (d.ActorID != manager || d.ActorDomain != platform.DomainPropertyManager || !d.OrganizationID.IsZero()) {
			t.Error("personal delegation lost the manager or leaked a company")
		}
		if scope == "business" && (d.OrganizationID != org || !d.ActorID.IsZero() || d.ActorDomain != "") {
			t.Error("business delegation leaked a personal actor or lost the company")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("limit") == "1" {
			if r.URL.Query().Has("cursor") {
				_, _ = w.Write([]byte(`{"data":[],"page":{"has_more":true,"next_cursor":null}}`))
			} else {
				_, _ = w.Write([]byte(`{"data":[{"id":"one"}],"page":{"has_more":true,"next_cursor":"opaque"}}`))
			}
			return
		}
		_, _ = w.Write([]byte(`{"data":{"scope":"` + scope + `"}}`))
	}))
	defer server.Close()
	client := func(audience platform.Service) *httpx.Client {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: string(audience), Tokens: signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	rt := domainkit.Runtime{Cfg: &domainkit.Config{Service: pm, Domain: platform.DomainPropertyManager}, Owner: client(platform.IndividualOwnerService), Business: client(platform.BusinessOperationsService)}
	pathWithQuery := path + "?capability=property.view&property_id=" + property.String()
	v := requestcontext.From(t.Context())
	v.Actor = requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: ids.New()}
	v.OrganizationID = ids.New()
	ctx := requestcontext.With(t.Context(), v)
	page, err := rt.OwnerPage(ctx, manager, pathWithQuery+"&limit=1")
	if err != nil || len(page.Data) != 1 || !page.Page.HasMore || page.Page.NextCursor == nil || *page.Page.NextCursor != "opaque" {
		t.Fatalf("owner page lost: %+v %v", page, err)
	}
	if _, err = rt.OwnerPage(ctx, manager, pathWithQuery+"&limit=1&cursor=opaque"); err == nil {
		t.Fatal("missing continuation accepted")
	}
	var got struct{ Scope string }
	if e := rt.CallOwner(ctx, manager, "GET", pathWithQuery, "", nil, &got); e != nil || got.Scope != "personal" {
		t.Fatalf("personal %q %v", got.Scope, e)
	}
	if e := rt.CallBusiness(ctx, org, "GET", pathWithQuery, "", nil, &got); e != nil || got.Scope != "business" {
		t.Fatalf("business %q %v", got.Scope, e)
	}
}
