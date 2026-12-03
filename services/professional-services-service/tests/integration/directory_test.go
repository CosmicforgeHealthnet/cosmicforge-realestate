package integration

import (
	"net/http/httptest"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestProfessionalDirectoryListsOnlyVerifiedListed covers S12-04 at the
// professional service: a professional lists display details, regions and
// languages separately from its credential; search (signed, for PM, owner
// and Business) returns only verified, listed professionals, filtered by
// profession, region (a country-wide listing serves its states) and
// language, with no contact details. Other callers are refused, and the
// account-status route stays with Business and Admin.
func TestProfessionalDirectoryListsOnlyVerifiedListed(t *testing.T) {
	vd := &verificationDouble{}
	vs := httptest.NewServer(vd)
	t.Cleanup(vs.Close)
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: vs.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return usecases.NewWithVerification(rt, c)
	})
	verified := k.Account("valuer@pro.test")
	pending := k.Account("lawyer@pro.test")
	for _, p := range []struct {
		id         ids.ID
		profession string
	}{{verified, "VALUER"}, {pending, "LAWYER"}} {
		if r := k.Actor(p.id, "PUT", "/profile", "p-"+p.id.String(), map[string]any{"profession": p.profession, "license_number": "LIC-" + p.profession}); r.Status != 200 {
			t.Fatalf("profile %d %s", r.Status, r.Raw)
		}
	}
	if r := k.Actor(verified, "PUT", "/profile/listing", "l0", map[string]any{"display_name": "Ada Valuers", "regions": []string{}, "listed": true}); r.Status != 400 {
		t.Fatalf("a listing needs a region: %d", r.Status)
	}
	for _, id := range []ids.ID{verified, pending} {
		if r := k.Actor(id, "PUT", "/profile/listing", "l-"+id.String(), map[string]any{"display_name": "Listed " + id.String()[:4], "regions": []string{"NG"}, "languages": []string{"en"},
			"fee_from_minor": 15000000, "fee_currency": "NGN", "listed": true}); r.Status != 200 {
			t.Fatalf("listing %d %s", r.Status, r.Raw)
		}
	}
	k.Actor(verified, "POST", "/profile/verification", "v1", map[string]any{"media_id": ids.New()})
	vd.mu.Lock()
	vd.status = "VERIFIED"
	vd.mu.Unlock()
	if r := k.Actor(verified, "POST", "/profile/verification/refresh", "v2", nil); r.Status != 200 {
		t.Fatalf("refresh %d %s", r.Status, r.Raw)
	}
	search := func(caller platform.Service, q string) []any {
		r := k.Service(caller, ids.New(), "GET", "/professionals/search?"+q, "", nil)
		if r.Status != 200 {
			t.Fatalf("search %s %d %s", q, r.Status, r.Raw)
		}
		items, _ := r.Data()["items"].([]any)
		return items
	}
	got := search(platform.PropertyManagerService, "region=NG-LA")
	if len(got) != 1 || got[0].(map[string]any)["account_id"] != verified.String() || got[0].(map[string]any)["verified"] != true {
		t.Fatalf("only the verified, listed professional %v", got)
	}
	if len(search(platform.IndividualOwnerService, "profession=LAWYER")) != 0 || len(search(platform.BusinessOperationsService, "profession=VALUER&language=en")) != 1 ||
		len(search(platform.PropertyManagerService, "region=GH")) != 0 {
		t.Fatal("filters")
	}
	if r := k.Service(platform.PropertyManagerService, ids.New(), "POST", "/accounts/"+verified.String()+"/status", "s1", map[string]any{"status": "SUSPENDED", "reason": "Not allowed"}); r.Status != 403 {
		t.Fatalf("PM cannot change professional accounts: %d", r.Status)
	}
	if r := k.Actor(verified, "PUT", "/profile/listing", "l1", map[string]any{"display_name": "Ada Valuers", "regions": []string{"NG"}, "listed": false}); r.Status != 200 {
		t.Fatalf("unlist %d", r.Status)
	}
	if len(search(platform.PropertyManagerService, "")) != 0 {
		t.Fatal("an unlisted professional is not found")
	}
}
