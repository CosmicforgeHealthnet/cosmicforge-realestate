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

func TestBuyerOrderPreference(t *testing.T) {
	checkout, order := ids.New(), ids.New()
	until := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
	quote := domainkit.CommerceQuote{ID: ids.New(), Checkout: checkout, Digest: strings.Repeat("c", 64), Currency: "NGN", Amount: 3400, Expires: until}
	var attempts atomic.Int32
	var firstKey atomic.Value
	var account atomic.Value
	var forged atomic.Bool
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/vendor-artisan/commerce/order-preferences/"+order.String() || r.Header.Get("Authorization") == "" {
			t.Error("wrong preference authority")
		}
		v := domainkit.CustomerPreferenceStatus{Order: order, Version: 1, State: "ACTIVE", Channel: "IN_APP", Expires: &until}
		if r.Method == "POST" {
			var in domainkit.BuyerPreferenceCommand
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Buyer != account.Load().(ids.ID) || in.Order != order || in.Quote != quote.ID || in.Digest != quote.Digest || in.Checkout != checkout || !in.Valid(time.Now()) {
				t.Error("unbound source decision")
			}
			key := r.Header.Get("Idempotency-Key")
			if key == "" {
				t.Error("missing service key")
			}
			switch attempts.Add(1) {
			case 1:
				firstKey.Store(key)
				w.WriteHeader(503)
				return
			case 2:
				if firstKey.Load() != key {
					t.Error("retry changed decision key")
				}
			default:
				if firstKey.Load() == key || in.Decision != "REVOKE" {
					t.Error("revocation key or action mismatch")
				}
				v = domainkit.CustomerPreferenceStatus{Order: order, Version: 2, State: "REVOKED"}
			}
		} else {
			q := r.URL.Query()
			if q.Get("checkout_ref") != checkout.String() || q.Get("quote_id") != quote.ID.String() || q.Get("quote_digest") != quote.Digest || q.Get("buyer_ref") != "" {
				t.Error("incorrect readback")
			}
			if forged.Load() {
				v.Order = ids.New()
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
	}))
	defer vendor.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: vendor.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("preference-buyer@example.test")
	account.Store(buyer)
	other := k.Account("preference-other@example.test")
	_, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote,hold_ref) VALUES($1,$2,'PAID',4,'[]',$3,$4)`, checkout, buyer, quote, ids.New())
	if e != nil {
		t.Fatal(e)
	}
	path := "/commerce-checkouts/" + checkout.String() + "/aftercare-preference"
	key := ids.New().String()
	in := domainkit.CustomerPreference{Order: order, Decision: "GRANT", Channel: "IN_APP", Expires: &until}
	check := func(r domaintest.Response, want int) {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d got %d: %s", want, r.Status, r.Raw)
		}
		if strings.Contains(string(r.Raw), buyer.String()) {
			t.Fatal("exposed buyer reference")
		}
	}
	check(k.Actor(other, "POST", path, ids.New().String(), in), 404)
	in.Channel = "EMAIL"
	check(k.Actor(buyer, "POST", path, ids.New().String(), in), 409)
	in.Channel = "IN_APP"
	if r := k.Actor(buyer, "POST", path, key, in); r.Status < 500 {
		t.Fatal("missing upstream failure", r.Status)
	}
	for range 2 {
		check(k.Actor(buyer, "POST", path, key, in), 200)
	}
	if attempts.Load() != 2 {
		t.Fatal("duplicate delegation")
	}
	read := path + "?order_id=" + order.String()
	check(k.Actor(other, "GET", read, "", nil), 404)
	forged.Store(true)
	check(k.Actor(buyer, "GET", read, "", nil), 409)
	forged.Store(false)
	check(k.Actor(buyer, "GET", read, "", nil), 200)
	check(k.Actor(buyer, "POST", path, ids.New().String(), domainkit.CustomerPreference{Order: order, Version: 1, Decision: "REVOKE"}), 200)
}
