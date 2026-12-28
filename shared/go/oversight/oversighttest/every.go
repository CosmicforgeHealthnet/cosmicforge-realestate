// Package oversighttest checks the administration lists of a service against
// its real database.
package oversighttest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Get calls the service as caller with the delegation.
type Get func(caller platform.Service, d serviceauth.Delegation, path string) (int, []byte)

// Every opens each list the service offers with every filter it names, its
// summary and one record, and proves that nobody else is answered. It returns
// the names, which must include want.
func Every(t *testing.T, get Get, want ...string) {
	t.Helper()
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	ok := func(path string, status int) []byte {
		t.Helper()
		got, raw := get(platform.AdminService, admin, oversight.Prefix+path)
		if got != status {
			t.Fatalf("GET %s: %d, want %d: %s", path, got, status, raw)
		}
		return raw
	}
	var catalogue struct {
		Data struct {
			Items []struct {
				Name    string
				Filters []string
			}
		}
	}
	if err := json.Unmarshal(ok("", 200), &catalogue); err != nil || len(catalogue.Data.Items) == 0 {
		t.Fatal("no lists offered", err)
	}
	var names []string
	for _, v := range catalogue.Data.Items {
		names = append(names, v.Name)
		ok("/"+v.Name+"?limit=3", 200)
		ok("/"+v.Name+"?limit=1&cursor="+ids.New().String(), 200)
		ok("/"+v.Name+"/summary", 200)
		ok("/"+v.Name+"/"+ids.New().String(), http.StatusNotFound)
		q := url.Values{}
		for _, f := range v.Filters {
			q.Set(f, "nothing-like-this")
		}
		ok("/"+v.Name+"?"+q.Encode(), 200)
		ok("/"+v.Name+"/summary?"+q.Encode(), 200)
		ok("/"+v.Name+"?no_such_filter=x", http.StatusBadRequest)
	}
	for _, n := range want {
		if !slices.Contains(names, n) {
			t.Errorf("the service does not offer %s", n)
		}
	}
	ok("/no-such-list", http.StatusNotFound)
	first := oversight.Prefix + "/" + names[0]
	for _, d := range []serviceauth.Delegation{{}, {ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}} {
		if got, _ := get(platform.AdminService, d, first); got != http.StatusForbidden {
			t.Errorf("a call that names no administrator got %d", got)
		}
	}
	for _, s := range []platform.Service{platform.APIGateway, platform.MarketplaceService} {
		if got, _ := get(s, admin, first); got != http.StatusForbidden && got != http.StatusUnauthorized {
			t.Errorf("%s got %d", s, got)
		}
	}
}

// Signed returns a verifier for self that trusts test keys, and a way to call
// a handler built with it.
func Signed(t *testing.T, self platform.Service) (*serviceauth.Verifier, func(http.Handler) Get) {
	t.Helper()
	registry, signers := serviceauth.NewRegistry(), map[platform.Service]*serviceauth.Signer{}
	for _, s := range []platform.Service{platform.AdminService, platform.APIGateway, platform.MarketplaceService} {
		key := testkit.SigningKey(t, string(s)+"-oversight")
		if err := registry.Add(s, key.KID, key.PublicKey()); err != nil {
			t.Fatal(err)
		}
		signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: s, Key: key})
		if err != nil {
			t.Fatal(err)
		}
		signers[s] = signer
	}
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: self, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	return verifier, func(h http.Handler) Get {
		return func(caller platform.Service, d serviceauth.Delegation, path string) (int, []byte) {
			token, err := signers[caller].TokenFor(string(self), d)
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set(serviceauth.HeaderAuthorization, "Bearer "+token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code, w.Body.Bytes()
		}
	}
}
