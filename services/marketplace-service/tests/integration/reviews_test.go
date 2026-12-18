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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestReviewEvidenceAndDelegation(t *testing.T) {
	var buyer ids.ID
	var forwarded atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned feedback")
		}
		var b domainkit.BuyerFeedback
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
			t.Error(e)
			return
		}
		if b.Buyer != buyer || b.EmailHash != security.SHA256Hex([]byte("buyer@example.test")) {
			t.Error("identity mismatch")
		}
		forwarded.Add(1)
		w.Header().Set("Content-Type", "application/json")
		kind := "REVIEW"
		if r.URL.Path == "/internal/v1/vendor-artisan/risk/report" {
			kind = "REPORT"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.FeedbackReceipt{ID: ids.New(), Kind: kind, State: "PENDING"}})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer = k.Account("buyer@example.test")
	review := map[string]any{"source_kind": "BOOKING", "source_id": ids.New(), "dimensions": map[string]int{"quality": 4}, "independent": true, "detail": "Reviewed trade services"}
	review["buyer_ref"] = ids.New()
	if r := k.Actor(buyer, "POST", "/reviews", ids.New().String(), review); r.Status != 400 {
		t.Fatalf("spoof accepted %s", r.Raw)
	}
	delete(review, "buyer_ref")
	key := ids.New().String()
	for range 2 {
		if r := k.Actor(buyer, "POST", "/reviews", key, review); r.Status != 202 {
			t.Fatal(string(r.Raw))
		}
	}
	id := ids.New()
	var other atomic.Bool
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		worker := buyer
		if other.Load() {
			worker = ids.New()
		}
		return 200, map[string]any{"media_id": id, "owner_domain": "marketplace", "owner_type": "USER", "owner_id": worker, "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
	}
	report := map[string]any{"source_kind": "ORDER_LINE", "source_id": ids.New(), "signal": "COUNTERFEIT", "detail": "Incorrect serial number", "evidence_media_ids": []ids.ID{id}}
	other.Store(true)
	if r := k.Actor(buyer, "POST", "/risk/report", ids.New().String(), report); r.Status != 403 {
		t.Fatalf("unowned file accepted %s", r.Raw)
	}
	other.Store(false)
	if r := k.Actor(buyer, "POST", "/risk/report", ids.New().String(), report); r.Status != 202 {
		t.Fatal(string(r.Raw))
	}
	if forwarded.Load() != 2 {
		t.Fatal("unexpected feedback forwards", forwarded.Load())
	}
}
