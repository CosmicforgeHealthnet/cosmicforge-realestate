package integration

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestMarketplaceResidentShareConsent(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { return customer.NewWith(rt, customer.Deps{}) })
	tenant := k.Account("lease-current@example.test")
	req := ids.New()
	path := "/resident-issues/" + req.String() + "/cost-share"
	v := domainkit.MaintenanceShare{ID: ids.New(), Request: req, Quote: ids.New(), Version: 4, Scope: "Repair broken fitting", QuoteDigest: strings.Repeat("a", 64), Owner: 6500, Resident: 3500, Total: 10000, Currency: "NGN", Expires: time.Now().UTC().Add(time.Hour), State: "PENDING"}
	v.Digest = v.ComputeDigest()
	var changed, ended atomic.Bool
	var decisions atomic.Int32
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.MarketplaceService || c.Actor != tenant || c.Path != domainkit.OwnerPrefix+path {
			t.Error("wrong tenant or request")
		}
		if ended.Load() {
			return 404, nil
		}
		out := v
		if c.Method == "POST" {
			if len(c.Key) != 64 || c.Body["decision"] != "ACCEPTED" || c.Body["digest"] != v.Digest {
				t.Error("incorrect source decision")
			}
			out.State = "ACCEPTED"
			decisions.Add(1)
		} else if c.Method != "GET" {
			t.Error(c.Method)
		}
		if changed.Load() {
			out.Resident++
		}
		return 200, out
	}
	accept := domainkit.MaintenanceShareDecision{Digest: v.Digest, Decision: "ACCEPTED"}
	key := ids.New().String()
	post := func(body any, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(tenant, "POST", path, key, body)
		if r.Status != want {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		return r
	}
	changed.Store(true)
	post(accept, 409)
	changed.Store(false)
	if r := k.Actor(tenant, "GET", path, "", nil); r.Status != 200 || r.Data()["resident_minor"] != 3500.0 || r.Data()["digest"] != v.Digest {
		t.Fatalf("incomplete offer %s", r.Raw)
	}
	post(map[string]any{"digest": v.Digest, "decision": "ACCEPTED", "owner_minor": 0}, 400)
	got := post(accept, 200)
	if got.Data()["state"] != "ACCEPTED" || got.Data()["scope"] != nil {
		t.Fatal("unbound or excessive receipt")
	}
	post(accept, 200)
	ended.Store(true)
	post(accept, 404)
	if decisions.Load() != 1 {
		t.Fatal("duplicate decisions", decisions.Load())
	}
}
