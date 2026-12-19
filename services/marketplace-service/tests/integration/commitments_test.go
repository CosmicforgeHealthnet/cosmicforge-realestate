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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestCommerceReconcilesLostResponse(t *testing.T) {
	ctx := t.Context()
	checkout, hold := ids.New(), ids.New()
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: checkout, Digest: strings.Repeat("a", 64), Expires: time.Now().UTC().Truncate(time.Microsecond).Add(15 * time.Minute)}
	var writes atomic.Int32
	var readable, closed atomic.Bool
	var buyer ids.ID
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned request")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			var in domainkit.CommerceHoldRequest
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Checkout != checkout || in.Quote != q.ID || in.Buyer != buyer || in.Digest != q.Digest {
				t.Errorf("bad scope %+v %v", in, err)
			}
			writes.Add(1)
			if strings.HasSuffix(r.URL.Path, "/cancel") {
				closed.Store(true)
			}
			// The reservation is durable but the HTTP response never reaches the client.
			<-r.Context().Done()
			return
		}
		query := r.URL.Query()
		if !strings.HasSuffix(r.URL.Path, "/"+q.ID.String()) || query.Get("buyer_ref") != buyer.String() || query.Get("quote_digest") != q.Digest || query.Get("checkout_ref") != checkout.String() {
			t.Errorf("bad readback %s", r.URL)
		}
		if !readable.Load() {
			w.WriteHeader(503)
			return
		}
		state := "HELD"
		if closed.Load() {
			state = "CANCELLED"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.CommerceHold{ID: hold, State: state, Quote: q.ID, Expires: q.Expires}})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1, Timeout: 300 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer = k.Account("buyer@example.test")
	other := k.Account("other@example.test")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote) VALUES($1,$2,'QUOTED',2,'[]',$3)`, checkout, buyer, q)
	const list = "/commerce-checkouts"
	path := list + "/" + checkout.String()
	body := map[string]any{"version": 2, "quote_digest": q.Digest}
	if r := k.Actor(other, "POST", path+"/hold", ids.New().String(), body); r.Status != 404 {
		t.Fatal(string(r.Raw))
	}
	if r := k.Actor(buyer, "POST", path+"/hold", ids.New().String(), body); r.Status != 503 {
		t.Fatal(string(r.Raw))
	}
	if r := k.Actor(buyer, "GET", list, "", nil); r.Status != 200 || len(r.Items()) != 1 || r.Items()[0].(map[string]any)["pending_action"] != "hold" {
		t.Fatal(string(r.Raw))
	}
	if r := k.Actor(other, "GET", list, "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatal(string(r.Raw))
	}
	readable.Store(true)
	invalid := domaintest.Envelope(t, platform.AdminService, "artisan.commerce_hold.updated.v1", "commerce_hold", hold, map[string]any{"checkout_ref": checkout, "quote_id": q.ID, "state": "HELD", "expires_at": q.Expires})
	if err := k.Deliver(customer.CommerceConsumer, customer.CommerceHandler(), invalid); err == nil {
		t.Fatal("accepted a non-Provider event")
	}
	event := domaintest.Envelope(t, platform.ArtisanService, "artisan.commerce_hold.updated.v1", "commerce_hold", hold, map[string]any{"checkout_ref": checkout, "quote_id": q.ID, "state": "HELD", "expires_at": q.Expires})
	// Publish before the consumer starts, restart the file-backed broker
	// and prove the durable notification reaches the worker after recovery.
	broker := k.Broker()
	prefix := k.RT.Cfg.SubjectPrefix
	if err := broker.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "artisan"), Subjects: []string{prefix + ".artisan.>"}}); err != nil {
		t.Fatal(err)
	}
	broker.Publish(t, prefix, event)
	broker.Server.Restart()
	testkit.Eventually(t, 15*time.Second, func() bool { return broker.Conn.Ready(ctx) == nil }, "JetStream did not reconnect")
	if err := k.App.Consumers(ctx, broker.Conn); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, 15*time.Second, func() bool {
		var applied bool
		return k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM processed_events WHERE consumer=$1 AND event_id=$2)`, customer.CommerceConsumer, event.EventID).Scan(&applied) == nil && applied
	}, "hold event was not recovered")
	if err := k.Deliver(customer.CommerceConsumer, customer.CommerceHandler(), event); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE commerce_checkouts SET reconcile_at=reconcile_at-interval '6 seconds'")
	for range 2 {
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	r := k.Actor(buyer, "GET", path, "", nil)
	if r.Status != 200 || r.Data()["state"] != "HELD" || r.Data()["hold_ref"] != hold.String() || writes.Load() != 1 {
		t.Fatalf("writes=%d: %s", writes.Load(), r.Raw)
	}
	key := ids.New().String()
	for range 2 {
		r = k.Actor(buyer, "POST", path+"/cancel", key, map[string]int{"version": 3})
		if r.Status != 200 || r.Data()["state"] != "CANCELLED" || writes.Load() != 2 {
			t.Fatalf("writes=%d: %s", writes.Load(), r.Raw)
		}
	}
	late := domaintest.Envelope(t, platform.ArtisanService, "artisan.commerce_hold.updated.v1", "commerce_hold", hold, map[string]any{"checkout_ref": checkout, "quote_id": q.ID, "state": "HELD", "expires_at": q.Expires})
	if err := k.Deliver(customer.CommerceConsumer, customer.CommerceHandler(), late); err != nil {
		t.Fatal(err)
	}
	if r = k.Actor(buyer, "GET", list, "", nil); len(r.Items()) != 0 {
		t.Fatal(string(r.Raw))
	}
}

// A process can stop after recording the intent but before the POST goes out.
// A scoped 404 permits a retry. A mismatched reply must never be accepted.
func TestCommerceRecoveryBeforeSend(t *testing.T) {
	ctx := t.Context()
	checkout, hold := ids.New(), ids.New()
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: checkout, Digest: strings.Repeat("a", 64), Expires: time.Now().UTC().Truncate(time.Microsecond).Add(15 * time.Minute)}
	var writes, reads atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		result := domainkit.CommerceHold{ID: hold, State: "HELD", Quote: q.ID, Expires: q.Expires}
		if r.Method == "GET" {
			reads.Add(1)
			if writes.Load() == 0 {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"error":{"code":"COMMITMENT_NOT_FOUND","message":"Not found."}}`))
				return
			}
		} else {
			if reads.Load() != 1 || r.Header.Get("Idempotency-Key") != "commerce-hold:"+checkout.String() {
				t.Error("hold was repeated without prior readback or its original key")
			}
			writes.Add(1)
			result.Quote = ids.New()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("recovery@example.test")
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote,pending_action,reconcile_at)
 VALUES($1,$2,'QUOTED',2,'[]',$3,'hold',now())`, checkout, buyer, q); err != nil {
		t.Fatal(err)
	}
	if err := k.App.Sweep(ctx); err == nil {
		t.Fatal("mismatched quote was accepted")
	}
	var state, pending string
	if err := k.RT.Pool.QueryRow(ctx, `SELECT state,pending_action FROM commerce_checkouts WHERE id=$1`, checkout).Scan(&state, &pending); err != nil || state != "QUOTED" || pending != "hold" {
		t.Fatalf("checkout %s %s: %v", state, pending, err)
	}
	r := k.Actor(buyer, "GET", "/commerce-checkouts/"+checkout.String(), "", nil)
	if r.Status != 200 || r.Data()["state"] != "HELD" || r.Data()["hold_ref"] != hold.String() || reads.Load() != 2 || writes.Load() != 1 {
		t.Fatalf("recovered %s reads=%d writes=%d", r.Raw, reads.Load(), writes.Load())
	}
}

func TestBuyerAcceptsExactPickupTerms(t *testing.T) { exerciseBuyerTerms(t, nil) }
func TestBuyerAcceptsExactDeliveryTerms(t *testing.T) {
	exerciseBuyerTerms(t, &domainkit.CheckoutAddresses{Payer: ids.New(), Recipient: ids.New(), Region: "NG-LA"})
}
func TestBuyerAcceptsWholesaleTerms(t *testing.T) { exerciseBuyerPolicy(t, nil, true) }
func exerciseBuyerTerms(t *testing.T, addresses *domainkit.CheckoutAddresses) {
	exerciseBuyerPolicy(t, addresses, false)
}
func exerciseBuyerPolicy(t *testing.T, addresses *domainkit.CheckoutAddresses, wholesale bool) {
	var changedAddress atomic.Bool
	region := ""
	if addresses != nil {
		region = addresses.Region
	}
	checkout, hold, slot, sku, policy := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: checkout, Digest: strings.Repeat("b", 64), Currency: "NGN", Amount: 10000, Expires: now.Add(10 * time.Minute), Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Variant: sku, Quantity: "2", Unit: "BAG"}, Amount: 10000}}}
	var buyer ids.ID
	if wholesale {
		book := ids.New()
		q.Lines[0].Wholesale = true
		q.Lines[0].Book = &book
	}
	var changed, wrongQuantity atomic.Bool
	var stored atomic.Pointer[domainkit.OrderGroup]
	var writes atomic.Int32
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/orders") {
			if r.Method == "POST" {
				var in domainkit.SellerOrderRequest
				if json.NewDecoder(r.Body).Decode(&in) != nil || !in.Addresses.Same(addresses) || in.Checkout != checkout || in.Buyer != buyer || in.Digest != q.Digest || in.Lines[0].Fee != 200 || in.Lines[0].Tax != 100 || r.Header.Get("Idempotency-Key") != "orders-"+in.Acceptance.String() {
					t.Error("wrong seller request")
				}
				writes.Add(1)
				g := domainkit.PickupGroup{Selected: &slot, Options: []domainkit.PickupWindow{{ID: slot, Point: "Gate", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}}}
				_ = json.Unmarshal([]byte(`[{"variant_id":"`+sku.String()+`","quantity":"2","unit":"BAG"}]`), &g.Items)
				stored.Store(&domainkit.OrderGroup{Acceptance: in.Acceptance, Terms: in.Terms, Orders: []domainkit.SellerOrder{{DeliveryRegion: region, ID: ids.New(), State: "AWAITING_SELLER", Version: 1, Expires: in.Expires, Pickup: []domainkit.PickupGroup{g}, Lines: []domainkit.SellerOrderLine{{ID: ids.New(), Product: q.Lines[0], Tax: 100, Fee: 200}}}}})
				w.WriteHeader(503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": stored.Load()})
			return
		}
		if r.Method == "POST" {
			var d domainkit.PickupRequest
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil || r.Header.Get("Authorization") == "" || r.URL.Path != "/internal/v1/vendor-artisan/commerce/commitments/pickup" || !d.Addresses.Same(addresses) || d.Buyer != buyer || d.Quote != q.ID {
				t.Error("wrong delivery request", e)
			}
		} else if r.Header.Get("Authorization") == "" || r.URL.Query().Get("buyer_ref") != buyer.String() || r.URL.Path != "/internal/v1/vendor-artisan/commerce/commitments/"+q.ID.String()+"/pickup" {
			t.Error("wrong pickup scope")
		}
		qty := "2"
		if wrongQuantity.Load() {
			qty = "3"
		}
		w.Header().Set("Content-Type", "application/json")
		observed := addresses
		if changedAddress.Load() {
			copy := *addresses
			copy.Payer = ids.New()
			observed = &copy
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"addresses": observed, "hold_ref": hold, "expires_at": q.Expires, "groups": []any{map[string]any{"selected": slot, "items": []any{map[string]any{"variant_id": sku, "quantity": qty, "unit": "BAG"}}, "options": []any{map[string]any{"id": slot, "public_point": "Gate", "starts_at": now.Add(time.Hour), "ends_at": now.Add(2 * time.Hour)}}}}}})
	}))
	defer vendor.Close()
	pay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.URL.Path != "/internal/v1/financial-policies/resolve" {
			t.Error("unexpected Payment call")
		}
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		if wholesale && (p["policy_key"] != "VENDOR_WHOLESALE" || p["contract_type"] != "WHOLESALE" || p["product"] != "GOODS") {
			t.Error("wrong wholesale policy", p)
		}
		p["active"] = true
		p["policy_id"] = policy
		p["version"] = "test-1"
		if changed.Load() {
			p["version"] = "test-2"
		}
		p["effective_from"] = now.Add(-time.Hour)
		p["schedules"] = []string{"ONE_TIME"}
		p["component_fees"] = []any{map[string]any{"component": "GOODS", "base": "COMPONENT_GROSS", "bearer": "BENEFICIARY", "rate": map[string]any{"bps": 200, "rounding": "DOWN"}}}
		p["component_taxes"] = []any{map[string]any{"component": "GOODS", "base": "COMPONENT_GROSS", "bearer": "PAYER", "rate": map[string]any{"bps": 100, "rounding": "HALF_UP"}}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": p})
	}))
	defer pay.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client := func(server *httptest.Server, service platform.Service) *httpx.Client {
			c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: string(service), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if e != nil {
				t.Fatal(e)
			}
			return c
		}
		return customer.NewWith(rt, customer.Deps{Artisans: client(vendor, platform.ArtisanService), Payment: client(pay, platform.PaymentService)})
	})
	buyer = k.Account("buyer-terms@example.test")
	other := k.Account("other-terms@example.test")
	_, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote,hold_ref) VALUES($1,$2,'HELD',3,'[]',$3,$4)`, checkout, buyer, q, hold)
	if err != nil {
		t.Fatal(err)
	}
	path := "/commerce-checkouts/" + checkout.String()
	view := func() domaintest.Response { return k.Actor(buyer, "GET", path+"/terms", "", nil) }
	if r := k.Actor(other, "GET", path+"/terms", "", nil); r.Status != 404 {
		t.Fatal(r.Status)
	}
	if addresses != nil {
		reserve := func() domaintest.Response {
			return k.Actor(buyer, "POST", path+"/pickup", ids.New().String(), map[string]any{"quote_digest": q.Digest, "version": 3, "window_ids": []ids.ID{slot}, "addresses": addresses})
		}
		changedAddress.Store(true)
		if r := reserve(); r.Status != 503 {
			t.Fatal("accepted wrong address response", string(r.Raw))
		}
		changedAddress.Store(false)
		if r := reserve(); r.Status != 200 {
			t.Fatal("reservation", string(r.Raw))
		}
	}
	wrongQuantity.Store(true)
	if r := view(); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	wrongQuantity.Store(false)
	preview := view()
	if preview.Status != 200 || preview.Data()["amount_minor"] != float64(10100) {
		t.Fatal(string(preview.Raw))
	}
	body := map[string]any{"version": 3, "digest": preview.Data()["digest"], "collect_in_person": true}
	accept := func() domaintest.Response { return k.Actor(buyer, "POST", path+"/accept", ids.New().String(), body) }
	if addresses != nil {
		if r := accept(); r.Status != 409 {
			t.Fatal("accepted as collection", string(r.Raw))
		}
		body["accept_delivery"] = true
		if r := accept(); r.Status != 409 {
			t.Fatal("ambiguous consent", string(r.Raw))
		}
		body["collect_in_person"] = false
		changedAddress.Store(true)
		if r := accept(); r.Status != 409 {
			t.Fatal("changed address accepted", string(r.Raw))
		}
		changedAddress.Store(false)
	}
	changed.Store(true)
	if r := accept(); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	changed.Store(false)
	accepted := accept()
	if accepted.Status != 200 || accepted.Data()["acceptance_id"] == nil {
		t.Fatal(string(accepted.Raw))
	}
	if r := accept(); r.Status != 200 || r.Data()["acceptance_id"] != accepted.Data()["acceptance_id"] {
		t.Fatal(string(r.Raw))
	}
	orderBody := map[string]any{"acceptance_id": accepted.Data()["acceptance_id"], "digest": body["digest"]}
	key := ids.New().String()
	for range 2 {
		if r := k.Actor(buyer, "POST", path+"/orders", key, orderBody); r.Status != 200 {
			t.Fatal(string(r.Raw))
		}
	}
	if r := k.Actor(buyer, "GET", path+"/orders", "", nil); r.Status != 200 || writes.Load() != 1 {
		t.Fatal(string(r.Raw))
	}
	if r := k.Actor(other, "GET", path+"/orders", "", nil); r.Status != 404 {
		t.Fatal(string(r.Raw))
	}
	changed.Store(true)
	if r := view(); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
}

func TestCartMeasurementSnapshots(t *testing.T) {
	product, sku := ids.New(), ids.New()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.PublicProduct{ID: product, Version: 1, Unit: "CARTON", PackQuantity: "12", Variants: []domainkit.PublicVariant{{ID: sku}}}})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1, Timeout: 300 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})

	buyer := k.Account("units@example.test")
	cart := map[string]any{"product_id": product, "variant_id": sku, "product_version": 1, "quantity": "25", "requested_unit": "PIECE"}
	add := func() domaintest.Response { return k.Actor(buyer, "POST", "/commerce-carts", ids.New().String(), cart) }
	if r := add(); r.Status != 400 {
		t.Fatal(string(r.Raw))
	}
	cart["quantity"] = "24"
	cart["requested_unit"] = "KG"
	if r := add(); r.Status != 400 {
		t.Fatal(string(r.Raw))
	}
	cart["requested_unit"] = "PIECE"
	r := add()
	if r.Status != 201 || r.Data()["quantity"] != "2" {
		t.Fatal(string(r.Raw))
	}
	id := r.Data()["id"].(string)
	start := k.Actor(buyer, "POST", "/commerce-checkouts", ids.New().String(), map[string]any{"cart_line_ids": []string{id}})
	if start.Status != 201 {
		t.Fatal(string(start.Raw))
	}
	cart["version"] = 1
	cart["quantity"] = "36"
	update := k.Actor(buyer, "PATCH", "/commerce-carts/"+id, ids.New().String(), cart)
	if update.Status != 200 || update.Data()["quantity"] != "3" {
		t.Fatal(string(update.Raw))
	}
	var original, qty string
	err := k.RT.Pool.QueryRow(t.Context(), "SELECT lines->0->>'requested_quantity',lines->0->>'quantity' FROM commerce_checkouts WHERE id=$1", start.Data()["id"]).Scan(&original, &qty)
	if err != nil || original != "24" || qty != "2" {
		t.Fatalf("checkout snapshot %s %s %v", original, qty, err)
	}
}
