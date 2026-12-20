package app

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestVerifiedCaseReaderSignsExactOriginActor(t *testing.T) {
	for _, origin := range []struct {
		service platform.Service
		domain  platform.Domain
		org     ids.ID
		wrong   ids.ID
	}{
		{platform.IndividualOwnerService, platform.DomainIndividualOwner, ids.ID{}, ids.New()},
		{platform.BusinessOperationsService, platform.DomainBusinessOperations, ids.New(), ids.ID{}},
	} {
		t.Run(string(origin.domain), func(t *testing.T) {
			public, private, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			registry := serviceauth.NewRegistry()
			if err := registry.Add(origin.service, "source", public); err != nil {
				t.Fatal(err)
			}
			verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.VerificationService, Registry: registry})
			if err != nil {
				t.Fatal(err)
			}
			sourceAccount, verificationID := ids.New(), ids.New()
			trace := ids.New().String()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				p, err := verifier.Verify(r.Context(), token)
				if err != nil {
					t.Errorf("verify origin signature: %v", err)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				want := serviceauth.Delegation{ActorDomain: origin.domain, ActorID: sourceAccount, OrganizationID: origin.org, OriginalRequestID: trace}
				if p.Service != origin.service || p.Delegation != want ||
					r.Method != http.MethodGet || r.URL.Path != "/internal/v1/verifications/"+verificationID.String() {
					t.Error("verification read received incorrect signed source scope")
					w.WriteHeader(http.StatusForbidden)
					return
				}
				httpx.WriteData(w, http.StatusOK, verifiedCase{ID: verificationID})
			}))
			t.Cleanup(server.Close)

			read, err := loadCaseReader(config.FromMap(map[string]string{
				"APP_ENV": "test", "VERIFICATION_SERVICE_URL": server.URL,
				"SERVICE_AUTH_KEY_ID": "source", "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(private),
				"SERVICE_AUTH_TRUSTED_KEYS": "[]",
			}), origin.service)
			if err != nil {
				t.Fatal(err)
			}
			ctx := requestcontext.With(t.Context(), requestcontext.Values{
				RequestID: trace, Actor: requestcontext.Actor{Domain: string(platform.DomainPropertyOperations), ID: ids.New()},
				OrganizationID: ids.New(),
			})
			if got, err := read(ctx, verificationID, sourceAccount, origin.org); err != nil || got.ID != verificationID {
				t.Fatalf("read verification: %v", err)
			}
			if _, err := read(ctx, verificationID, sourceAccount, origin.wrong); err == nil {
				t.Fatal("accepted the wrong origin scope shape")
			}
		})
	}
}
