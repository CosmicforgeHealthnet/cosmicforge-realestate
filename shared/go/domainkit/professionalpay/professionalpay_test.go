package professionalpay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestCollectAndAllocateOnce(t *testing.T) {
	now := time.Now()
	terms := Terms{Charge: ids.New(), Mandate: ids.New(), Agreement: strings.Repeat("b", 64), Component: "MILESTONE", Amount: 10001, Currency: "NGN", Country: "NG", Digest: strings.Repeat("a", 64), Authority: ids.New(), Expires: now.Add(time.Hour)}
	payer := Payer{Domain: platform.DomainMarketplace, Account: ids.New(), Type: "BUYER", Wallet: ids.New(), Email: "payer@example.test"}
	intent, allocation := ids.New(), ids.New()
	state, funded, allocated, wrong, loseAnswer := "PENDING", false, 0, false, false
	var keys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			keys = append(keys, k)
		}
		out := any(map[string]any{})
		switch strings.TrimPrefix(r.URL.Path, "/internal/v1") {
		case "/financial-policies/resolve":
			out = map[string]any{"policy_id": ids.New(), "version": "v1", "owner_commission_bps": 1000}
		case "/locked-quotes":
			if in["quote_id"] != terms.Charge.String() || in["amount_minor"].(float64) != 10001 || in["payer_type"] != "BUYER" {
				t.Errorf("quote %v", in)
			}
			out = map[string]any{"quote_id": in["quote_id"], "amount_minor": in["amount_minor"]}
		case "/payment-intents":
			out = map[string]any{"intent_id": intent, "wallet_id": in["wallet_id"], "amount_minor": in["amount_minor"], "currency": "NGN", "state": "INITIALIZED"}
		case "/allocations":
			allocated++
			if n := in["lines"].([]any)[0].(map[string]any)["amount_minor"].(float64); n != 9001 {
				t.Errorf("allocated %v", n)
			}
			if loseAnswer {
				w.WriteHeader(502)
				return
			}
		default:
			amount := terms.Amount
			if wrong {
				amount++
			}
			m := map[string]any{"intent_id": intent, "collection_state": state, "funding_confirmed": funded, "quote": map[string]any{"quote_id": terms.Charge, "business_ref": BusinessRef(terms.Charge), "amount_minor": amount, "currency": "NGN", "quote_version": terms.Digest}}
			if allocated > 0 {
				m["allocations"] = []any{map[string]any{"allocation_id": allocation, "quote_id": terms.Charge, "version": 1}}
			}
			out = m
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer server.Close()
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: "payment-service", MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := Start(ctx, c, terms, payer, now)
	if err != nil || a.Intent != intent {
		t.Fatal(a, err)
	}
	first := strings.Join(keys, ",")
	keys = nil
	if _, err = Start(ctx, c, terms, payer, now); err != nil || strings.Join(keys, ",") != first {
		t.Fatal("a repeated start used other keys", err)
	}
	for _, s := range []string{"PENDING", "UNKNOWN_OUTCOME", "VERIFIED_SUCCESS"} {
		state = s
		if r, err := Sync(ctx, c, terms, payer, now); err != nil || !r.Allocation.IsZero() || r.Failed() || allocated != 0 {
			t.Fatalf("%s allocated without confirmed money: %+v %v", s, r, err)
		}
	}
	funded, loseAnswer = true, true
	if r, err := Sync(ctx, c, terms, payer, now); err != nil || r.Allocation != allocation {
		t.Fatal("a lost answer was not read back", r, err)
	}
	if _, err = Sync(ctx, c, terms, payer, now); err != nil || allocated != 1 {
		t.Fatal("allocated twice", allocated, err)
	}
	state = "VERIFIED_FAILURE"
	if r, _ := Sync(ctx, c, terms, payer, now); !r.Failed() {
		t.Fatal("failure not recognised")
	}
	wrong = true
	if _, err = Sync(ctx, c, terms, payer, now); err == nil {
		t.Fatal("another amount was accepted")
	}
	late := terms
	late.Expires = now
	if _, err = Start(ctx, c, late, payer, now); err == nil {
		t.Fatal("expired terms were collected")
	}
}
