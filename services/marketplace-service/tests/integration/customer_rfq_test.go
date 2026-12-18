package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestMarketplacePrivateRFQ(t *testing.T) {
	var buyer ids.ID
	id := ids.New()
	now := time.Now().UTC()
	request := domainkit.CustomerRFQ{Products: []domainkit.RFQProduct{{ID: ids.New(), Version: 2}}, Region: "NG-LA", Budget: 5000, Quantity: "5", Unit: "BAG", Deadline: now.Add(time.Hour), Due: now.AddDate(0, 0, 1)}
	var mismatch, calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("missing delegation")
		}
		if r.Method == "POST" && r.Header.Get("Idempotency-Key") == "" {
			t.Error("missing retry identity")
		}
		w.Header().Set("Content-Type", "application/json")
		v := domainkit.CustomerRFQReceipt{ID: id, Version: 1, State: "OPEN", Digest: request.Digest(buyer)}
		var data any
		base := "/internal/v1/vendor-artisan/customer-rfqs"
		switch r.URL.Path {
		case base:
			if r.Method == "GET" {
				owner := buyer
				if mismatch.Load() == 5 {
					owner = ids.New()
				}
				data = map[string]any{"items": []any{map[string]any{"buyer_id": owner, "id": id, "digest": v.Digest, "version": 1, "state": "OPEN", "region": request.Region, "deadline": request.Deadline, "budget_minor": request.Budget}}}
				break
			}
			calls.Add(1)
			var received domainkit.CustomerRFQ
			if e := json.NewDecoder(r.Body).Decode(&received); e != nil || received.Digest(buyer) != v.Digest {
				t.Error("invalid supplier request")
			}
			if mismatch.Load() == 1 {
				v.Digest = received.Digest(ids.New())
			}
			data = v
		case base + "/" + id.String():
			owner := buyer
			if mismatch.Load() == 2 {
				owner = ids.New()
			}
			o := domainkit.CustomerRFQOffer{RFQProduct: request.Products[0], ID: ids.New(), SKU: ids.New(), Version: 1, Price: 100, Quantity: "5", Expires: now.Add(time.Hour)}
			if mismatch.Load() == 3 {
				o.RFQProduct.ID = ids.New()
			}
			data = domainkit.CustomerRFQView{CustomerRFQReceipt: v, Buyer: &owner, Request: request, Offers: []domainkit.CustomerRFQOffer{o}}
		case base + "/" + id.String() + "/cancel":
			v.Version, v.State = 2, "CANCELLED"
			if mismatch.Load() == 4 {
				v.ID = ids.New()
			}
			data = v
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})

	buyer = k.Account("requester@example.test")
	send := func(method, path, key string, body any, want int) map[string]any {
		t.Helper()
		r := k.Actor(buyer, method, "/rfqs"+path, key, body)
		if r.Status != want {
			t.Fatalf("customer rfq %s %d expected %d: %s", path, r.Status, want, r.Raw)
		}
		if want >= 400 {
			return nil
		}
		return r.Data()
	}
	bad := request
	bad.Budget = 0
	send("POST", "", ids.New().String(), bad, 400)
	mismatch.Store(1)
	send("POST", "", ids.New().String(), request, 409)
	mismatch.Store(0)
	key := ids.New().String()
	send("POST", "", key, request, 201)
	send("POST", "", key, request, 201)
	if calls.Load() != 2 {
		t.Fatalf("unnecessary supplier call: %d", calls.Load())
	}
	mismatch.Store(5)
	send("GET", "", "", nil, 409)
	mismatch.Store(0)
	if send("GET", "", "", nil, 200)["items"].([]any)[0].(map[string]any)["buyer_id"] != nil {
		t.Fatal("buyer alias leaked")
	}
	path := "/" + id.String()
	for _, stage := range []int32{2, 3} {
		mismatch.Store(stage)
		send("GET", path, "", nil, 409)
	}
	mismatch.Store(0)
	view := send("GET", path, "", nil, 200)
	if view["buyer_id"] != nil || len(view["offers"].([]any)) != 1 {
		t.Fatal("unexpected buyer view")
	}
	decision := domainkit.CustomerRFQCancel{Version: 1, Digest: request.Digest(buyer)}
	mismatch.Store(4)
	send("POST", path+"/cancel", ids.New().String(), decision, 409)
	mismatch.Store(0)
	send("POST", path+"/cancel", ids.New().String(), decision, 200)
}
