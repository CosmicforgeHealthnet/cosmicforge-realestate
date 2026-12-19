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

func TestMarketplaceProviderInvalidation(t *testing.T) {
	ctx := t.Context()
	product, sku, hire, checkout := ids.New(), ids.New(), ids.New(), ids.New()
	var products, rentals atomic.Int32
	// The Provider changes a listing, then terminates a rental while the
	// original reads are in flight. The new response omits old private facts.
	type hook func() error
	changes := make(chan hook, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") == "" {
			t.Error("unsigned Provider read")
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		notify := func() {
			select {
			case apply := <-changes:
				if err := apply(); err != nil {
					t.Error(err)
				}
			case <-time.After(3 * time.Second):
				t.Error("missing event")
			}
		}
		var data any
		switch r.URL.Path {
		case "/internal/v1/vendor-artisan/products/" + product.String():
			version := int64(2)
			if products.Add(1) == 1 {
				notify()
				version = 1
			}
			data = domainkit.PublicProduct{ID: product, Version: version, Unit: "PIECE", Variants: []domainkit.PublicVariant{{ID: sku}}}
		case "/internal/v1/vendor-artisan/rentals":
			item := map[string]any{"id": hire, "state": "CLOSED", "version": 5}
			if rentals.Add(1) == 1 {
				notify()
				item = map[string]any{"id": hire, "state": "OUT", "version": 4, "detail": "redacted-on-close"}
			}
			data = map[string]any{"items": []any{item}}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1, Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer, other := k.Account("wishlist@example.test"), k.Account("neighbor@example.test")
	handler := customer.SourceRefreshHandler()
	event := domaintest.Envelope(t, platform.ArtisanService, "artisan.product.changed.v1", "product", product, map[string]any{"id": product, "version": 2, "state": "PUBLISHED", "variant_ids": []ids.ID{sku}})
	durable := "marketplace-refresh-product-changed"
	invalid := event
	invalid.Producer = string(platform.AdminService)
	if k.Deliver(durable, handler, invalid) == nil {
		t.Fatal("untrusted producer")
	}
	invalid = event
	invalid.AggregateID = sku
	if k.Deliver(durable, handler, invalid) == nil {
		t.Fatal("wrong aggregate")
	}
	changes <- func() error { return k.Deliver(durable, handler, event) }
	line := map[string]any{"product_id": product, "variant_id": sku, "product_version": 1}
	if r := k.Actor(buyer, "POST", "/saved-items", ids.New().String(), line); r.Status != 409 || products.Load() != 2 {
		t.Fatal("stale product", string(r.Raw))
	}
	if err := k.Deliver(durable, handler, event); err != nil {
		t.Fatal(err)
	}
	older := event
	older.EventID = ids.New()
	older.OccurredAt = event.OccurredAt.Add(-time.Hour)
	if err := k.Deliver(durable, handler, older); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT generation=2 AND source_time=$1 FROM customer_source_watermarks WHERE family='products'`, event.OccurredAt).Scan(&ok); err != nil || !ok {
		t.Fatal("duplicate or late event", err)
	}
	line["product_version"] = 2
	line["quantity"] = "1"
	for _, path := range []string{"/saved-items", "/comparisons", "/commerce-carts"} {
		add := k.Actor(buyer, "POST", path, ids.New().String(), line)
		if add.Status != 201 {
			t.Fatal(path, string(add.Raw))
		}
		id := add.Data()["id"].(string)
		if r := k.Actor(other, "GET", path, "", nil); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatal("selection leaked", path, string(r.Raw))
		}
		if r := k.Actor(other, "DELETE", path+"/"+id, ids.New().String(), nil); r.Status != 404 {
			t.Fatal("cross-account deletion", path, string(r.Raw))
		}
		if r := k.Actor(buyer, "GET", path, "", nil); r.Status != 200 || len(r.Items()) != 1 {
			t.Fatal("selection lost", path, string(r.Raw))
		}
		if r := k.Actor(buyer, "DELETE", path+"/"+id, ids.New().String(), nil); r.Status != 200 {
			t.Fatal("cannot remove", path, string(r.Raw))
		}
	}
	termination := domaintest.Envelope(t, platform.ArtisanService, "artisan.rental.state_changed.v1", "rental", hire, map[string]any{"id": hire, "version": 5, "state": "CLOSED"})
	changes <- func() error { return k.Deliver("marketplace-refresh-rental-state-changed", handler, termination) }
	if r := k.Actor(buyer, "GET", "/rentals", "", nil); r.Status != 200 || rentals.Load() != 2 || len(r.Items()) != 1 || strings.Contains(string(r.Raw), "redacted-on-close") || r.Items()[0].(map[string]any)["state"] != "CLOSED" {
		t.Fatal("retained superseded rental", string(r.Raw))
	}
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote,pending_action,reconcile_at) VALUES($1,$2,'QUOTED',2,'[]','{}','hold',now()+interval '1 hour')`, checkout, buyer); err != nil {
		t.Fatal(err)
	}
	changed := domaintest.Envelope(t, platform.ArtisanService, "artisan.seller_order.updated.v1", "seller_order", ids.New(), map[string]any{"checkout_ref": checkout, "state": "PAID", "version": 4})
	if err := k.Deliver("marketplace-refresh-seller-order-updated", handler, changed); err != nil {
		t.Fatal(err)
	}
	if err := k.RT.Pool.QueryRow(ctx, `SELECT state='QUOTED' AND pending_action='hold' AND reconcile_at<=now()+interval '5 seconds' FROM commerce_checkouts WHERE id=$1`, checkout).Scan(&ok); err != nil || !ok {
		t.Fatal("an event may only schedule recovery", err)
	}
}
