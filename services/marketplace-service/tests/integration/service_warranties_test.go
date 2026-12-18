package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestServiceWarrantyEvidenceAndResponse(t *testing.T) {
	id, media, claim := ids.New(), ids.New(), ids.New()
	var forwarded atomic.Int32
	var mismatch atomic.Bool
	path := "/service-warranties/" + id.String() + "/actions"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned request")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" && r.URL.Path == "/internal/v1/vendor-artisan/service-warranties" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"items": []any{map[string]any{"id": id}}}})
			return
		}
		var b domainkit.ServiceWarrantyAction
		if r.URL.Path != "/internal/v1/vendor-artisan"+path || json.NewDecoder(r.Body).Decode(&b) != nil || b.Action != "submit" || b.Media == nil || *b.Media != media || b.Version != 2 {
			t.Error("wrong claim binding")
		}
		forwarded.Add(1)
		d := domainkit.ServiceWarrantyReceipt{ID: claim, Warranty: id, Version: 1, State: "SUBMITTED"}
		if mismatch.Load() {
			d.Warranty = ids.New()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("buyer@example.test")

	if r := k.Actor(buyer, "GET", "/service-warranties", "", nil); r.Status != 200 || len(r.Data()["items"].([]any)) != 1 {
		t.Fatal(string(r.Raw))
	}
	var wrong atomic.Bool
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		worker := buyer
		if wrong.Load() {
			worker = ids.New()
		}
		return 200, map[string]any{"media_id": media, "owner_domain": "marketplace", "owner_type": "USER", "owner_id": worker, "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
	}
	in := map[string]any{"action": "submit", "version": 2, "detail": "Filter failed", "media_id": media}
	post := func(key string, want int) {
		t.Helper()
		r := k.Actor(buyer, "POST", path, key, in)
		if r.Status != want {
			t.Fatal(r.Status, string(r.Raw))
		}
	}
	wrong.Store(true)
	post(ids.New().String(), 403)
	wrong.Store(false)
	mismatch.Store(true)
	post(ids.New().String(), 503)
	mismatch.Store(false)
	key := ids.New().String()
	post(key, 200)
	post(key, 200)
	if forwarded.Load() != 2 {
		t.Fatal(forwarded.Load())
	}
}
