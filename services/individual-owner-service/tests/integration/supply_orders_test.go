package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerSupplyOrder(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	other := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "3 Supply Crescent")
	h.verifyProperty(o, p.ID)
	revision := h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID)
	variant := ids.New()
	body := domainkit.SupplyInput{Action: domainkit.ManagedPurchase, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: int64(revision), Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Amount: 9800, Quantity: "2", Unit: "BAG", Variant: &variant}}
	r := h.post(o, "/supply/orders", body)
	h.expect(r, 201, "")
	var pending domainkit.SupplyOrder
	r.data(t, &pending)
	path := "/supply/orders/" + pending.ID.String()
	h.expect(h.get(other, path), 404, "")
	signed := func() result {
		return h.do(call{method: "GET", path: internal + "/managed-supply/" + pending.ID.String(), as: platform.ArtisanService})
	}
	h.expect(signed(), 404, "")
	decision := domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}
	h.expect(h.post(o, path+"/authorize", decision), 200, "")
	h.expect(h.post(o, path+"/authorize", decision), 409, "")
	h.expect(signed(), 200, "")
	out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "RESERVED", Version: 1}, Digest: pending.Digest}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier call")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + domainkit.SupplyPrefix:
			if r.Header.Get("Idempotency-Key") != pending.ID.String() {
				t.Error("unstable provider key")
			}
		case "GET " + domainkit.SupplyPrefix + "/" + pending.ID.String() + "/status":
		default:
			t.Error(r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer provider.Close()
	var e error
	h.app.Service.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ArtisanService)})
	if e != nil {
		t.Fatal(e)
	}
	r = h.post(o, path+"/reconcile", map[string]any{"version": 2})
	h.expect(r, 200, "")
	var resultOrder domainkit.SupplyOrder
	r.data(t, &resultOrder)
	if resultOrder.Provider == nil || resultOrder.Provider.ID != out.ID || resultOrder.State != "RESERVED" {
		t.Fatal(resultOrder)
	}
	h.expect(h.get(o, "/supply/orders?property_id="+p.ID.String()), 200, "")
	h.expect(h.post(o, path+"/authorize", domainkit.SupplyReview{Version: 3, Action: "CANCEL", Digest: pending.Digest, Reason: "Order no longer needed"}), 200, "")
	r = signed()
	h.expect(r, 200, "")
	var g domainkit.ManagedGrant
	r.data(t, &g)
	if g.Decision == nil || g.Decision.Action != "CANCEL" || g.Decision.Version != 1 {
		t.Fatal("missing cancellation")
	}
}
