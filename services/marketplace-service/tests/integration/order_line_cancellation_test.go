package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestBuyerLineCancellation(t *testing.T) {
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: ids.New(), Digest: strings.Repeat("b", 64)}
	in := domainkit.LineCancellationInput{Line: ids.New(), Order: ids.New(), Reason: "DELIVERY_DELAY", Version: 4, Amount: 220}
	var buyer ids.ID
	id := ids.New()
	var requests atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/vendor-artisan/commerce/line-cancellations" || r.Header.Get("Authorization") == "" || r.Header.Get("Idempotency-Key") == "" {
			t.Error("wrong route or authority")
		}
		var d domainkit.BuyerLineCancellation
		if e := json.NewDecoder(r.Body).Decode(&d); e != nil || d.LineCancellationInput != in || d.Buyer != buyer || d.Quote != q.ID || d.Checkout != q.Checkout || d.Digest != q.Digest {
			t.Error("wrong cancellation binding", d, e)
		}
		out := domainkit.LineCancellation{Order: in.Order, Line: in.Line, Amount: in.Amount, ID: id, Version: 1, State: "REQUESTED", Reason: in.Reason}
		switch requests.Add(1) {
		case 1:
			out.Order = ids.New()
		case 2:
			out.Line = ids.New()
		case 3:
			out.Refunded = in.Amount
		case 4:
			out.State = "REFUNDED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer remote.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: remote.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer = k.Account("buyer@cancel.test")
	_, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote,hold_ref) VALUES($1,$2,'PAID',3,'[]',$3,$4)`, q.Checkout, buyer, q, ids.New())
	if e != nil {
		t.Fatal(e)
	}
	send := func(actor ids.ID, key string, data any, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(actor, "POST", "/commerce-checkouts/"+q.Checkout.String()+"/line-cancellations", key, data)
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r
	}
	send(k.Account("other@cancel.test"), ids.New().String(), in, 404)
	invalid := in
	invalid.Amount = 0
	send(buyer, ids.New().String(), invalid, 409)
	for range 4 {
		send(buyer, ids.New().String(), in, 409)
	}
	key := ids.New().String()
	for range 2 {
		if r := send(buyer, key, in, 200); r.Data()["id"] != id.String() {
			t.Fatal(r.Data())
		}
	}
	if requests.Load() != 5 {
		t.Fatal("duplicate cancellation reached Provider", requests.Load())
	}
}
