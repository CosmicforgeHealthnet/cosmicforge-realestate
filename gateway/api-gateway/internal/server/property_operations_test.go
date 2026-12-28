package server

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/gateway/api-gateway/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/gateway/api-gateway/internal/routing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestPropertyOperationsGatewayActorSeparation(t *testing.T) {
	const (
		po       = platform.PropertyOperationsService
		owner    = platform.IndividualOwnerService
		business = platform.BusinessOperationsService
		prefix   = "/api/v1/property-operations/"
	)
	up := newUpstream(t)
	keys := map[platform.Service]jwt.SigningKey{po: testkit.SigningKey(t, "canonical-1"), business: testkit.SigningKey(t, "business-1")}
	e := setup(t, func(c *config.Config) {
		var err error
		c.Routes, err = routing.Build(map[platform.Service]*url.URL{po: up.url(), owner: up.url(), business: up.url(), platform.PaymentService: up.url()}, map[string]platform.Service{"business-channels": business})
		if err != nil {
			t.Fatal(err)
		}
		for service, key := range keys {
			domain, _ := platform.DomainForService(service)
			c.TrustedIssuers = append(c.TrustedIssuers, auth.TrustedIssuer{Issuer: string(service), Domain: domain, Keys: jwt.NewStaticKeys().Add(string(service), key.KID, key.PublicKey())})
		}
	})
	keys[owner] = e.ioKey
	actor, session, workspace := ids.New(), ids.New(), ids.New()
	issue := func(s platform.Service, sid, org ids.ID) string {
		t.Helper()
		issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: string(s), Key: keys[s]})
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := issuer.Issue(auth.IssueRequest{Subject: actor, SessionID: sid, OrganizationID: org})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	registry := serviceauth.NewRegistry()
	if err := registry.Add(platform.APIGateway, e.gwKey.KID, e.gwKey.PublicKey()); err != nil {
		t.Fatal(err)
	}
	canonical, personal, corporate := issue(po, session, workspace), issue(owner, session, ids.ID{}), issue(business, session, workspace)
	unscoped := issue(po, session, ids.ID{})
	headers := map[string]string{"X-Service-Authorization": "Bearer forged", "X-Actor-Session-ID": ids.New().String(), "X-Workspace-ID": ids.New().String(), "X-Organization-ID": ids.New().String(), "X-Request-ID": "property-operation-request", "Idempotency-Key": "proof-key"}
	for _, tc := range []struct {
		path, token string
		audience    platform.Service
		org         ids.ID
	}{
		{"/api/v1/owner/properties", personal, owner, ids.ID{}},
		{"/api/v1/business/organisation", corporate, business, workspace},
		{"/api/v1/business-operations/organisation", corporate, business, workspace},
		{prefix + "personal/properties", canonical, po, workspace},
		{prefix + "business/organisation", canonical, po, workspace},
		{prefix + "properties/id", canonical, po, workspace},
		{prefix + "workspaces", unscoped, po, ids.ID{}},
		{prefix + "auth/link", unscoped, po, ids.ID{}},
		{prefix + "auth/refresh", "", po, ids.ID{}},
		{prefix + "auth/exchange", "", po, ids.ID{}},
		{prefix + "auth/login", "", po, ids.ID{}},
		{prefix + "auth/setup/complete", "", po, ids.ID{}},
		{prefix + "auth/step-up", canonical, po, workspace},
		{prefix + "auth/identities/login", unscoped, po, ids.ID{}},
		{prefix + "personal/professional-services/requests", canonical, po, workspace},
		{prefix + "business/professional-services/requests", canonical, po, workspace},
		{"/webhooks/v1/business-channels/provider/id", "", business, ids.ID{}},
	} {
		path := tc.path + "?cursor=a%2Bb"
		resp, _ := e.do("POST", path, tc.token, headers, "{}")
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", tc.path, resp.StatusCode)
		}
		req, body, _ := up.snapshot()
		forward := ""
		if tc.audience != po && tc.token != "" {
			forward = "Bearer " + tc.token
		}
		if req.URL.RequestURI() != path || body != "{}" || req.Header.Get("Authorization") != forward || req.Header.Get("Idempotency-Key") != "proof-key" || req.Header.Get("X-Workspace-ID") != "" || req.Header.Get("X-Actor-Session-ID") != "" || req.Header.Get("X-Organization-ID") != "" {
			t.Fatalf("untrusted context or changed contract at %s", tc.path)
		}
		token := strings.TrimPrefix(req.Header.Get(serviceauth.HeaderServiceAuthorization), "Bearer ")
		for service := range keys {
			v, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: service, Registry: registry})
			if err != nil {
				t.Fatal(err)
			}
			p, err := v.Verify(t.Context(), token)
			if service != tc.audience {
				if !errors.Is(err, serviceauth.ErrWrongAudience) {
					t.Fatalf("wrong verifier %s at %s: %v", service, tc.path, err)
				}
				continue
			}
			d := p.Delegation
			if err != nil || p.Service != platform.APIGateway || d.OriginalRequestID != "property-operation-request" || d.OrganizationID != tc.org {
				t.Fatalf("wrong delegation %s %v", tc.path, err)
			}
			if tc.token == "" {
				if d.HasActor() || !d.ActorSessionID.IsZero() {
					t.Fatal("forged actor")
				}
				continue
			}
			domain, _ := platform.DomainForService(service)
			if d.ActorID != actor || d.ActorDomain != domain || (service == po && d.ActorSessionID != session) || (service != po && !d.ActorSessionID.IsZero()) {
				t.Fatalf("wrong actor %s", tc.path)
			}
		}
	}
	_, _, before := up.snapshot()
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{prefix + "auth/link", "", 401},
		{prefix + "workspaces", "", 401},
		{prefix + "workspaces", issue(po, ids.ID{}, workspace), 401},
		{prefix + "personal/properties", unscoped, 403},
		{prefix + "business/organisation", unscoped, 403},
		{prefix + "personal/properties", personal, 403},
		{prefix + "business/organisation", corporate, 403},
		{prefix + "auth/exchange", personal, 403},
		{prefix + "auth/login", corporate, 403},
		{prefix + "auth/step-up", "", 401},
		{prefix + "auth/identities/verify", "", 401},
		{prefix + "auth/password/change", personal, 403},
		{prefix + "business/professional-services/requests", "", 401},
		{prefix + "business/professional-services/requests", unscoped, 403},
		{prefix + "personal/professional-services/requests", personal, 403},
		{prefix + "business/professional-services/requests", corporate, 403},
		{"/api/v1/owner/properties", canonical, 403},
		{"/api/v1/business/organisation", canonical, 403},
		{"/api/v1/payments/accounts", canonical, 403},
		{"/internal/v1/business-supply/channel-receipts", corporate, 404},
		{"/internal/v1/property-operations/business/channel-receipts", canonical, 404},
	} {
		if resp, _ := e.do("POST", tc.path, tc.token, headers, "{}"); resp.StatusCode != tc.want {
			t.Fatalf("%s got %d want %d", tc.path, resp.StatusCode, tc.want)
		}
	}
	if _, _, after := up.snapshot(); after != before {
		t.Fatal("rejected request reached upstream")
	}
}
