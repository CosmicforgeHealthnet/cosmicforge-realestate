package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A separately approved gross buyer refund may include tax and platform fees.
// It can never set a seller earning or replace the original allocation.
func exerciseManagedPaymentOutcome(t *testing.T, k *domaintest.Kit, order, quote, allocation, seller, session ids.ID) {
	t.Helper()
	ctx := t.Context()
	var wallet, workspace ids.ID
	if err := k.RT.Pool.QueryRow(ctx, `SELECT wallet_ref,workspace_id FROM managed_earning_sources
 WHERE authority_id=$1 AND quote_ref=$2 AND protected_allocation=$3 AND net_minor=196 AND return_state='FAILED' AND refunded_minor=0`, order, quote, allocation).Scan(&wallet, &workspace); err != nil {
		t.Fatal(err)
	}
	intent, line := ids.New(), ids.New()
	var mode atomic.Value
	var reads atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") == "" {
			t.Error("unexpected managed Payment command")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/internal/v1/provider-wallets/" + order.String():
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"account_id": seller, "authority_id": order, "wallet_id": wallet, "role": "VENDOR", "state": "ACTIVE", "currency": "NGN"}})
		case "/internal/v1/provider-outcomes/" + order.String():
			reads.Add(1)
			value := domainkit.ProviderOutcome{Authority: order, Wallet: wallet, Quote: quote, Intent: intent, Allocation: allocation, Role: "VENDOR", Currency: "NGN", Collection: "VERIFIED_SUCCESS", Funded: true, Lines: []domainkit.ProviderOutcomeLine{{ID: line, State: "REVIEW_REQUIRED", Allocated: 196, RefundReversed: true}}}
			switch mode.Load() {
			case "foreign":
				value.Allocation = ids.New()
			case "quote":
				value.Quote = ids.New()
			case "gross":
				value.Lines[0].Allocated = 202
			case "new_intent":
				value.Intent = ids.New()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": value})
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer remote.Close()
	t.Setenv("PAYMENT_SERVICE_URL", remote.URL)
	k.RT.Cfg.Loader = config.New()
	worker := usecases.New(k.RT)
	prior := k.Server
	k.Server = httptest.NewServer(k.RT.Handler(worker))
	defer func() { k.Server.Close(); k.Server = prior }()
	run := func(result string, fail bool) {
		t.Helper()
		before := reads.Load()
		mode.Store(result)
		event := domaintest.Envelope(t, platform.PaymentService, "finance.allocation_created.v1", "allocation", allocation, map[string]any{"quote_id": quote, "intent_id": intent, "allocation_id": allocation})
		for range 2 {
			if err := k.Deliver(usecases.PaymentConsumer(event.EventType), usecases.PaymentHandler, event); err != nil {
				t.Fatal(err)
			}
		}
		if err := worker.Sweep(ctx); (err != nil) != fail || reads.Load() != before+1 {
			t.Fatalf("managed read %s %d %v", result, reads.Load()-before, err)
		}
	}
	run("foreign", true)
	run("quote", true)
	run("gross", true)
	url := "/finance/payment-outcomes?workspace_id=" + workspace.String() + "&authority_id=" + order.String()
	if v := k.ActorSession(seller, session, "GET", url, "", nil); v.Status != 404 {
		t.Fatalf("unverified settlement %s", v.Raw)
	}
	run("confirmed", false)
	run("new_intent", true)
	run("confirmed", false)
	r := k.ActorSession(seller, session, "GET", url, "", nil)
	if r.Status != 200 {
		t.Fatal(r.Status, string(r.Raw))
	}
	receipt := r.Data()
	outcome := receipt["outcome"].(map[string]any)
	source := receipt["source_return"].(map[string]any)
	earning := outcome["lines"].([]any)[0].(map[string]any)
	if receipt["refresh_pending"] != false || source["state"] != "FAILED" || source["buyer_refunded_minor"] != 0.0 || outcome["intent_id"] != intent.String() || outcome["allocation_id"] != allocation.String() || earning["allocated_minor"] != 196.0 || earning["refund_reversed"] != true {
		t.Fatal(receipt)
	}
}
