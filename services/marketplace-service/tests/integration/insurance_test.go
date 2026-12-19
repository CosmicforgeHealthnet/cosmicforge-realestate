package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestCustomerIncidentEvidenceAndClaim(t *testing.T) {
	id := ids.New()
	var forwarded atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned referral")
		}
		if r.Method == "POST" && r.Header.Get("Idempotency-Key") == "" {
			t.Error("missing replay key")
		}
		forwarded.Add(1)
		if strings.HasSuffix(r.URL.Path, "/work-response") {
			var in domainkit.ClaimWorkResponse
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Digest != strings.Repeat("a", 64) || in.Version != 4 {
				t.Error("wrong claim evidence")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.ClaimReceipt{ID: id, Version: 5, State: "FULFILLED"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.ClaimReceipt{ID: id, Version: 1, State: "OPEN"}})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("claimant@example.test")
	file := ids.New()
	var foreign, dirty atomic.Bool
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		owner := buyer
		scan := "CLEAN"
		if foreign.Load() {
			owner = ids.New()
		}
		if dirty.Load() {
			scan = "INFECTED"
		}
		return 200, map[string]any{"media_id": file, "owner_domain": "marketplace", "owner_type": "USER", "owner_id": owner, "access_classification": "DOMAIN_RESTRICTED", "media_class": "IMAGE", "status": "READY", "scan_status": scan}
	}
	in := map[string]any{"source_kind": "BOOKING", "source_id": ids.New(), "detail": "Window damaged during lifting", "reason": "PROPERTY_DAMAGE", "occurred_at": time.Now().UTC(), "evidence_media_ids": []ids.ID{file}}
	post := func(path string, data any, want int) {
		t.Helper()
		if r := k.Actor(buyer, "POST", path, ids.New().String(), data); r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
	}
	in["claimant_id"] = ids.New()
	post("/incidents", in, 400)
	delete(in, "claimant_id")
	foreign.Store(true)
	post("/incidents", in, 403)
	foreign.Store(false)
	dirty.Store(true)
	post("/incidents", in, 403)
	dirty.Store(false)
	post("/incidents", in, 202)
	post("/insurance/claims", map[string]any{"policy_id": ids.New(), "incident_id": id, "requested_remedy": "REPAIR", "detail": "Replace the broken window"}, 202)
	base := "/insurance/claims/" + id.String()
	post(base+"/evidence", map[string]any{"version": 1, "detail": "Further images", "evidence_media_ids": []ids.ID{file}}, 202)
	post(base+"/refer", map[string]any{"version": 2}, 202)
	post(base+"/record-outcome", map[string]any{"version": 3, "settlement_ref": "fake"}, 400)
	if r := k.Actor(buyer, "GET", base, "", nil); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	work := map[string]any{"version": 4, "confirmation_digest": strings.Repeat("a", 64), "action": "CONFIRM", "waive_warranty": true}
	post(base+"/work-response", work, 400)
	delete(work, "waive_warranty")
	post(base+"/work-response", work, 202)
	work["action"] = "DISPUTE"
	post(base+"/work-response", work, 503)
	if forwarded.Load() != 7 {
		t.Fatal("unsafe request reached Provider")
	}
}
