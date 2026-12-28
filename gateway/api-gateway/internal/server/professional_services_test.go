package server

import (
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

// PS-J55: the professional's session reaches their service, so that a
// revoked session or a missing second factor stops the request there. The
// key of a partner system passes; claimed identities do not.
func TestProfessionalSessionDelegation(t *testing.T) {
	const service = platform.ProfessionalServicesService
	up, key := newUpstream(t), testkit.SigningKey(t, "professional-1")
	e := setup(t, func(c *config.Config) {
		var err error
		if c.Routes, err = routing.Build(map[platform.Service]*url.URL{service: up.url()}, nil); err != nil {
			t.Fatal(err)
		}
		c.TrustedIssuers = append(c.TrustedIssuers, auth.TrustedIssuer{Issuer: string(service), Domain: platform.DomainProfessionalServices, Keys: jwt.NewStaticKeys().Add(string(service), key.KID, key.PublicKey())})
	})
	issuer, err := auth.NewIssuer(auth.IssuerConfig{Issuer: string(service), Key: key})
	if err != nil {
		t.Fatal(err)
	}
	subject, session := ids.New(), ids.New()
	token, _, err := issuer.Issue(auth.IssueRequest{Subject: subject, SessionID: session})
	if err != nil {
		t.Fatal(err)
	}
	registry := serviceauth.NewRegistry()
	if err = registry.Add(platform.APIGateway, e.gwKey.KID, e.gwKey.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: service, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/professional-services/me"
	headers := map[string]string{"X-Actor-ID": ids.New().String(), "X-Actor-Session-ID": ids.New().String(), "X-Service-Authorization": "Bearer forged", "X-Institution-Key": "partner-key"}
	if r, _ := e.do("GET", path, token, headers, ""); r.StatusCode != 200 {
		t.Fatalf("own token: %d", r.StatusCode)
	}
	req, _, _ := up.snapshot()
	if req.Header.Get("X-Actor-ID") != "" || req.Header.Get("X-Actor-Session-ID") != "" || req.Header.Get("X-Institution-Key") != "partner-key" {
		t.Fatalf("headers %v", req.Header)
	}
	p, err := verifier.Verify(t.Context(), strings.TrimPrefix(req.Header.Get(serviceauth.HeaderServiceAuthorization), "Bearer "))
	if err != nil || p.Service != platform.APIGateway || p.Delegation.ActorID != subject || p.Delegation.ActorSessionID != session || p.Delegation.ActorDomain != platform.DomainProfessionalServices {
		t.Fatalf("delegation %+v: %v", p.Delegation, err)
	}
	foreign, _ := e.userToken(e.io)
	if r, _ := e.do("GET", path, foreign, headers, ""); r.StatusCode != 403 {
		t.Fatalf("token of another service: %d", r.StatusCode)
	}
	if r, _ := e.do("GET", "/internal/v1/professionals/mandates", token, headers, ""); r.StatusCode != 404 {
		t.Fatalf("internal route: %d", r.StatusCode)
	}
}
