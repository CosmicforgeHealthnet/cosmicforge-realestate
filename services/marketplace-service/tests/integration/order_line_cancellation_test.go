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

func TestBuyerLineCancellation(t *testing.T) {
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: ids.New(), Digest: strings.Repeat("b", 64)}
	in := domainkit.LineCancellationInput{Line: ids.New(), Order: ids.New(), Reason: "DELIVERY_DELAY", Version: 4, Amount: 220}
	var buyer ids.ID
	id := ids.New()
	var requests, disputes atomic.Int32
	filing := domainkit.OrderDisputeInput{Action: "OPEN", Order: in.Order, Line: in.Line, Version: 4, Reason: "QUALITY", Detail: "Paint mismatch on delivery"}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/v1/vendor-artisan/commerce/order-disputes" {
			var input domainkit.BuyerOrderDispute
			if e := json.NewDecoder(r.Body).Decode(&input); e != nil || input.Buyer != buyer || input.Checkout != q.Checkout || input.Quote != q.ID || input.Digest != q.Digest || input.Order != in.Order || input.Line != in.Line || input.Detail != filing.Detail || input.Reason != filing.Reason || r.Header.Get("Authorization") == "" || r.Header.Get("Idempotency-Key") == "" {
				t.Error("dispute binding", input, e)
			}
			out := domainkit.OrderDispute{ID: id, Order: input.Order, Line: input.Line, Version: 1, State: "PENDING", Reason: input.Reason, Created: time.Now()}
			switch disputes.Add(1) {
			case 1:
				out.Order = ids.New()
			case 2:
				out.Line = ids.New()
			case 3:
				out.State = "UPHELD"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
			return
		}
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
	path := "/commerce-checkouts/" + q.Checkout.String() + "/order-disputes"
	if k.Actor(k.Account("other@dispute.test"), "POST", path, ids.New().String(), filing).Status != 404 {
		t.Fatal("foreign dispute")
	}
	for range 3 {
		if r := k.Actor(buyer, "POST", path, ids.New().String(), filing); r.Status != 409 {
			t.Fatalf("expected rejected receipt, got %d: %s", r.Status, r.Raw)
		}
	}
	key = ids.New().String()
	for range 2 {
		if r := k.Actor(buyer, "POST", path, key, filing); r.Status != 200 || r.Data()["id"] != id.String() {
			t.Fatalf("incorrect filing receipt %d: %s", r.Status, r.Raw)
		}
	}
	if disputes.Load() != 4 {
		t.Fatal("unexpected repeat dispute", disputes.Load())
	}
	if requests.Load() != 5 {
		t.Fatal("duplicate cancellation reached Provider", requests.Load())
	}
}
