package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// payCore is the CosmicForge Pay core the test talks to. By default it is a
// local double of the core's published API. With CF_COSMICFORGE_PAY_URL and
// CF_COSMICFORGE_PAY_TENANT_FILE (the output of the core's own seed command)
// the same test runs against the real sandbox core.
type payCore struct {
	URL      string
	Tenant   string `json:"tenant_id"`
	Maker    string `json:"maker_token"`
	Checker  string `json:"checker_token"`
	Operator string `json:"sandbox_operator_token"`
}

func newPayCore(t *testing.T) payCore {
	t.Helper()
	if address := os.Getenv("CF_COSMICFORGE_PAY_URL"); address != "" {
		core := payCore{URL: address}
		b, e := os.ReadFile(os.Getenv("CF_COSMICFORGE_PAY_TENANT_FILE"))
		if e == nil {
			e = json.Unmarshal(b, &core)
		}
		if e != nil {
			t.Fatal(e)
		}
		t.Log("real CosmicForge Pay sandbox core")
		return core
	}
	t.Log("DOUBLE of the CosmicForge Pay core")
	core := payCore{Tenant: "0b0e4c9e-5f0c-4c54-9a51-0d7c1f1d2a3b", Maker: "maker", Checker: "checker", Operator: "operator"}
	type intent struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		Amount    int64  `json:"amount_minor"`
		Currency  string `json:"currency"`
		Reference string `json:"reference"`
		State     string `json:"state"`
		Mode      string `json:"mode"`
		PaymentID string `json:"payment_id,omitempty"`
	}
	var mu sync.Mutex
	var all []*intent
	keys := map[string]*intent{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		answer := func(status int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		refuse := func(status int, code string) { answer(status, map[string]string{"code": code, "request_id": "r"}) }
		path, ok := strings.CutPrefix(r.URL.Path, "/v1/merchants/"+core.Tenant+"/intents")
		role := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if role != "maker" && role != "checker" && role != "operator" {
			refuse(401, "unauthenticated")
			return
		}
		if mode := r.Header.Get("X-Processing-Mode"); mode != "" && mode != "sandbox" {
			refuse(403, "live_disabled")
			return
		}
		find := func(id string) *intent {
			for _, i := range all {
				if i.ID == id {
					return i
				}
			}
			return nil
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		switch {
		case !ok:
			refuse(404, "not_found")
		case r.Method == "GET" && path == "":
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			items := []*intent{}
			for n := len(all) - 1 - offset; n >= 0 && len(items) < limit; n-- {
				items = append(items, all[n])
			}
			answer(200, map[string]any{"items": items, "limit": limit, "offset": offset})
		case r.Method == "GET" && find(parts[0]) != nil:
			answer(200, find(parts[0]))
		case r.Method == "POST" && path == "":
			in := &intent{}
			if json.NewDecoder(r.Body).Decode(in) != nil || in.Amount <= 0 || in.Currency != "NGN" || len(r.Header.Get("Idempotency-Key")) < 12 {
				refuse(422, "invalid_intent")
				return
			}
			if role != "maker" {
				refuse(403, "forbidden")
				return
			}
			if old := keys[r.Header.Get("Idempotency-Key")]; old != nil {
				if old.Amount != in.Amount || old.Reference != in.Reference {
					refuse(409, "conflict")
					return
				}
				answer(200, old)
				return
			}
			in.ID, in.Mode, in.State = ids.New().String(), "sandbox", "created"
			if in.Kind == "refund" {
				payment := find(in.PaymentID)
				if payment == nil || payment.State != "sandbox_confirmed" {
					refuse(409, "payment_not_refundable")
					return
				}
				left := payment.Amount
				for _, i := range all {
					if i.PaymentID == payment.ID && i.State != "rejected" {
						left -= i.Amount
					}
				}
				if in.Amount > left {
					refuse(409, "refund_exceeds_payment")
					return
				}
				in.State = "approval_pending"
			}
			all = append(all, in)
			keys[r.Header.Get("Idempotency-Key")] = in
			answer(201, in)
		case r.Method == "POST" && len(parts) == 2 && find(parts[0]) != nil:
			state := map[string]string{"simulate-confirm": "sandbox_confirmed", "approve": "approved", "reject": "rejected"}[parts[1]]
			if (parts[1] == "simulate-confirm") != (role == "operator") || role == "maker" {
				refuse(403, "forbidden")
				return
			}
			find(parts[0]).State = state
			answer(200, find(parts[0]))
		default:
			refuse(404, "not_found")
		}
	}))
	t.Cleanup(server.Close)
	core.URL = server.URL
	return core
}

// act does what the core's own operator or checker does there.
func (c payCore) act(t *testing.T, token, id, action string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"reason": "contract test"})
	r, _ := http.NewRequest("POST", c.URL+"/v1/merchants/"+c.Tenant+"/intents/"+id+"/"+action, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	res, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("%s: %d", action, res.StatusCode)
	}
}

func (c payCore) id(t *testing.T, reference string) string {
	t.Helper()
	r, _ := http.NewRequest("GET", c.URL+"/v1/merchants/"+c.Tenant+"/intents?limit=100&offset=0", nil)
	r.Header.Set("Authorization", "Bearer "+c.Maker)
	res, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	var out struct {
		Items []struct{ ID, Reference string } `json:"items"`
	}
	if e = json.NewDecoder(res.Body).Decode(&out); e != nil {
		t.Fatal(e)
	}
	for _, i := range out.Items {
		if i.Reference == reference {
			return i.ID
		}
	}
	t.Fatal("the core does not hold the reference")
	return ""
}

func TestCosmicForgePayAdapter(t *testing.T) {
	core := newPayCore(t)
	f := setup(t)
	p, e := providers.NewCosmicForgePay(core.URL, security.NewSecret(core.Maker), core.Tenant, "test", nil)
	if e != nil {
		t.Fatal(e)
	}
	f.cfg.Operational = false
	if e = f.s.Register(system(), f.cfg, finance.Adapter{Collection: f.fake}); e != nil {
		t.Fatal(e)
	}
	c := f.cfg
	c.ID, c.PoolID, c.Name, c.MerchantRef, c.Operational, c.DVAApproved, c.Capabilities = ids.New(), ids.New(), "cosmicforge-pay", core.Tenant, true, false, []string{"COLLECTION"}
	if e = f.s.Register(system(), c, finance.Adapter{Collection: p, Refund: p}); e != nil {
		t.Fatal(e)
	}
	// Transfers and custody cannot be switched on: the core has neither.
	for _, capability := range []string{"TRANSFER", "CUSTODY"} {
		bad := c
		bad.ID, bad.Capabilities, bad.PayoutApproved, bad.PayoutApprovalRef, bad.PayoutFeeApproved = ids.New(), []string{"COLLECTION", capability}, true, "x", true
		if e = f.s.Register(system(), bad, finance.Adapter{Collection: p, Refund: p}); e == nil {
			t.Fatal(capability)
		}
	}

	i, in := f.intent("cosmicforge-pay")
	if i.State != "INITIALIZED" || i.ProviderAccountID != c.ID || i.CheckoutURL != nil && *i.CheckoutURL != "" {
		t.Fatalf("%+v", i)
	}
	// Nobody has paid: asking again registers nothing and credits nothing.
	if again, e := f.s.CreateIntent(f.user, in, "cosmicforge-pay"); e != nil || again.ID != i.ID {
		t.Fatalf("%+v %v", again, e)
	}
	if i, e = f.s.VerifyIntent(f.user, i.ID); e != nil || i.State != "PENDING" {
		t.Fatalf("%+v %v", i, e)
	}
	id := core.id(t, i.Reference)
	core.act(t, core.Operator, id, "simulate-confirm")
	for range 2 {
		if i, e = f.s.VerifyIntent(f.user, i.ID); e != nil || i.State != "VERIFIED_SUCCESS" || i.SettlementState != "PENDING" {
			t.Fatalf("%+v %v", i, e)
		}
	}
	bs, e := f.s.Balances(f.user, f.w.WalletID)
	if e != nil {
		t.Fatal(e)
	}
	for _, b := range bs {
		if b.Withdrawable || b.Kind == "PAYMENT_PENDING" && b.AmountMinor != "10000" {
			t.Fatalf("%+v", b)
		}
	}

	ctx := context.Background()
	refund := providers.Refund{Reference: "cfr-" + ids.New().String(), ChargeReference: i.Reference, AmountMinor: 4000, Currency: "NGN"}
	first, e := p.InitiateRefund(ctx, refund)
	if e != nil || first.State != "PROCESSING" || first.ID == "" || first.MerchantKey() != core.Tenant {
		t.Fatalf("%+v %v", first, e)
	}
	if replay, e := p.InitiateRefund(ctx, refund); e != nil || replay.ID != first.ID {
		t.Fatalf("a repeated request made another refund: %+v %v", replay, e)
	}
	core.act(t, core.Checker, first.ID, "approve")
	if got, e := p.VerifyRefund(ctx, first); e != nil || got.State != "PROCESSING" {
		t.Fatalf("the core's approval is not a refund: %+v %v", got, e)
	}
	over := refund
	over.Reference, over.AmountMinor = "cfr-"+ids.New().String(), 6001
	if _, e = p.InitiateRefund(ctx, over); !errors.Is(e, providers.ErrUnknown) {
		t.Fatalf("more than was paid: %v", e)
	}
	second := refund
	second.Reference, second.AmountMinor = "cfr-"+ids.New().String(), 6000
	if second, e = p.InitiateRefund(ctx, second); e != nil {
		t.Fatal(e)
	}
	core.act(t, core.Checker, second.ID, "reject")
	second.ID = ""
	if got, e := p.VerifyRefund(ctx, second); e != nil || got.State != "CONFIRMED_FAILED" || !got.NoEffectConfirmed {
		t.Fatalf("%+v %v", got, e)
	}
	mixed := first
	mixed.AmountMinor = 1
	if _, e = p.VerifyRefund(ctx, mixed); !errors.Is(e, providers.ErrMismatch) {
		t.Fatal(e)
	}

	if _, e = p.VerifyCharge(ctx, "cf-"+ids.New().String()); !errors.Is(e, providers.ErrUnknown) {
		t.Fatalf("an unknown payment is not a failed one: %v", e)
	}
	if _, e = p.ReceiveWebhook([]byte(`{}`), ""); !errors.Is(e, providers.ErrSignature) {
		t.Fatal("a callback was accepted")
	}
	stranger, e := providers.NewCosmicForgePay(core.URL, security.NewSecret("cf_local_wrong"), core.Tenant, "test", nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = stranger.VerifyCharge(ctx, i.Reference); !errors.Is(e, providers.ErrUnknown) {
		t.Fatal(e)
	}
	for _, bad := range [][3]string{{"http://pay.example", core.Tenant, "test"}, {"https://pay.example", "1002", "test"}, {"https://pay.example", core.Tenant, "live"}} {
		if _, e = providers.NewCosmicForgePay(bad[0], security.NewSecret("t"), bad[1], bad[2], nil); e == nil {
			t.Fatal(bad)
		}
	}
}
