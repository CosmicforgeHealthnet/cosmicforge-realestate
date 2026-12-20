package business

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Both Business HTTP entry points install the original account and company
// into the verified request context. Check the actual outgoing signed token.
func TestCompanyVerificationEvidenceDelegation(t *testing.T) {
	key := testkit.SigningKey(t, "company-evidence")
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.BusinessOperationsService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	keys := serviceauth.NewRegistry()
	if err = keys.Add(platform.BusinessOperationsService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.VerificationService, Registry: keys})
	if err != nil {
		t.Fatal(err)
	}
	actor, org, caseID, doc := ids.New(), ids.New(), ids.New(), ids.New()
	ctx := requestcontext.WithActor(t.Context(), requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: actor})
	ctx = requestcontext.WithOrganization(ctx, org)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil || p.Service != platform.BusinessOperationsService || p.Delegation.ActorDomain != platform.DomainBusinessOperations ||
			p.Delegation.ActorID != actor || p.Delegation.OrganizationID != org || r.Method != "POST" {
			t.Error("outgoing company delegation lost or changed")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/internal/v1/verifications/" + caseID.String() + "/evidence":
			httpx.WriteData(w, 201, verification.Evidence{EvidenceID: ids.New(), MediaID: doc})
		case "/internal/v1/verifications/" + caseID.String() + "/submit":
			httpx.WriteData(w, 200, verification.Case{VerificationID: caseID, Status: "SUBMITTED"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client, err := verification.New(srv.URL, signer, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if attached, err := client.AttachEvidence(ctx, caseID, doc, "OPERATING_LICENCE", ids.New().String()); err != nil || attached.MediaID != doc {
		t.Fatalf("attach: %v", err)
	}
	if submitted, err := client.Submit(ctx, caseID, ids.New().String()); err != nil || submitted.VerificationID != caseID || submitted.Status != "SUBMITTED" {
		t.Fatalf("submit: %v", err)
	}
}
