package customer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestMarketplacePropertyOperationScopes(t *testing.T) {
	key := testkit.SigningKey(t, "market-fixture")
	registry := serviceauth.NewRegistry()
	if err := registry.Add(platform.MarketplaceService, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.MarketplaceService, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.PropertyOperationsService, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	person, org, ref := ids.New(), ids.New(), ids.New()
	type received struct {
		path, query, requestKey string
		delegation              serviceauth.Delegation
	}
	calls := make(chan received, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := verifier.Verify(r.Context(), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil {
			http.Error(w, "service identity", http.StatusUnauthorized)
			return
		}
		calls <- received{r.URL.Path, r.URL.RawQuery, r.Header.Get("Idempotency-Key"), p.Delegation}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
	}))
	defer server.Close()
	cfg := &domainkit.Config{
		Service: platform.MarketplaceService, Domain: platform.DomainMarketplace,
		Loader:   config.FromMap(map[string]string{"PROPERTY_OPERATIONS_SERVICE_URL": server.URL}),
		Identity: &serviceauth.Identity{Signer: signer},
	}
	rt := &domainkit.Runtime{Cfg: cfg}
	if err = bindPropertyOperations(rt); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = rt.CallOwner(ctx, person, "POST", "/resident-issues/"+ref.String(), "request-once", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	first := <-calls
	if first.path != "/internal/v1/property-operations/personal/resident-issues/"+ref.String() ||
		first.requestKey != "request-once" || first.delegation.ActorDomain != platform.DomainMarketplace ||
		first.delegation.ActorID != person || !first.delegation.OrganizationID.IsZero() {
		t.Fatalf("invalid personal scope: %+v", first)
	}
	if err = rt.CallBusiness(ctx, org, "GET", "/reservations/"+ref.String()+"?connection_id=a%2Bb", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	second := <-calls
	if second.path != "/internal/v1/property-operations/business/reservations/"+ref.String() ||
		second.query != "connection_id=a%2Bb" || second.delegation.HasActor() || second.delegation.OrganizationID != org {
		t.Fatalf("invalid company scope: %+v", second)
	}
	// The only personal operation without a delegated actor is a service
	// lookup of one published listing. No organisation accompanies the lookup.
	candidate := personalPublication{listing: ref, property: ids.New(), version: 1, title: "Public listing"}
	if _, err = (&svc{rt: rt}).readPersonalListing(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	third := <-calls
	if third.path != "/internal/v1/property-operations/personal/listings/"+ref.String() || third.query != "" ||
		third.delegation.HasActor() || !third.delegation.OrganizationID.IsZero() || third.requestKey != "" {
		t.Fatal("listing lookup exceeded its service scope")
	}
	if err = rt.CallOwner(ctx, person, "GET", "/listings/"+ref.String(), "", nil, nil); err == nil {
		t.Fatal("delegated caller used the service-only listing operation")
	}
	public := context.WithValue(ctx, ownerListingReadKey{}, ref)
	if err = rt.CallOwner(public, person, "POST", "/resident-issues/"+ref.String(), "request-once", struct{}{}, nil); err == nil {
		t.Fatal("public listing context escalated to a resident operation")
	}
	if err = rt.CallBusiness(ctx, ids.Nil, "POST", "/channel-receipts", "x", struct{}{}, nil); err == nil {
		t.Fatal("unscoped business call accepted")
	}
	if _, ok := (sourceBinding{personal: true}).destination(http.MethodPost, domainkit.OwnerPrefix+"/admin/accounts/"+person.String()); ok {
		t.Fatal("unrelated Owner operation accepted")
	}
	cfg.OwnerURL = "http://legacy.local"
	if err = bindPropertyOperations(rt); err == nil {
		t.Fatal("split Marketplace endpoints accepted")
	}
	if len(calls) != 0 {
		t.Fatal("denied calls reached upstream")
	}
}
