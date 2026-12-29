package integration

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// payCore is the CosmicForge Pay core the test talks to. By default it is a
// local double of the core's published API. With CF_COSMICFORGE_PAY_URL and
// CF_COSMICFORGE_PAY_TENANT_FILE (the output of the core's own seed command)
// the same test runs against the real sandbox core.
type payCore struct {
	URL     string
	Tenant  string `json:"tenant_id"`
	Maker   string `json:"maker_token"`
	Checker string `json:"checker_token"`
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
	core := payCore{Tenant: "0b0e4c9e-5f0c-4c54-9a51-0d7c1f1d2a3b", Maker: "maker", Checker: "checker"}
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
	type checkout struct {
		ID        string          `json:"id"`
		PaymentID string          `json:"payment_id"`
		State     string          `json:"state"`
		Amount    int64           `json:"amount_minor"`
		Currency  string          `json:"currency"`
		Reference string          `json:"reference"`
		URL       string          `json:"url,omitempty"`
		Metadata  json.RawMessage `json:"metadata"`
		ReturnURL string          `json:"return_url"`
	}
	var mu sync.Mutex
	var all []*intent
	sessions := map[string]*checkout{} // by reference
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
		find := func(id string) *intent {
			for _, i := range all {
				if i.ID == id {
					return i
				}
			}
			return nil
		}
		// The checkout page, opened by the payer with no other proof.
		if rest, page := strings.CutPrefix(r.URL.Path, "/v1/checkout/cs_"); page {
			id, step, _ := strings.Cut(rest, "/")
			for _, s := range sessions {
				if s.ID == id && step == "transfer" && s.State == "open" {
					s.State = "awaiting_transfer"
					answer(200, s)
					return
				} else if s.ID == id && step == "simulate-transfer" && s.State == "awaiting_transfer" {
					s.State, s.URL, find(s.PaymentID).State = "paid", "", "sandbox_confirmed"
					answer(200, s)
					return
				}
			}
			refuse(404, "not_found")
			return
		}
		path, ok := strings.CutPrefix(r.URL.Path, "/v1/merchants/"+core.Tenant)
		path, checkouts := strings.CutPrefix(path, "/checkout-sessions")
		path, _ = strings.CutPrefix(path, "/intents")
		role := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if role != "maker" && role != "checker" {
			refuse(401, "unauthenticated")
			return
		}
		if mode := r.Header.Get("X-Processing-Mode"); mode != "" && mode != "sandbox" {
			refuse(403, "live_disabled")
			return
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		switch {
		case !ok:
			refuse(404, "not_found")
		case checkouts && r.Method == "GET":
			items := []*checkout{}
			if s := sessions[r.URL.Query().Get("reference")]; s != nil {
				items = append(items, s)
			}
			answer(200, map[string]any{"items": items, "total": len(items)})
		case checkouts && len(parts) == 2 && parts[1] == "cancel":
			for _, s := range sessions {
				if s.ID == parts[0] {
					s.State, s.URL = "cancelled", ""
					answer(200, s)
					return
				}
			}
			refuse(404, "not_found")
		case checkouts:
			in := &checkout{}
			if json.NewDecoder(r.Body).Decode(in) != nil || in.Amount <= 0 || in.ReturnURL == "" || role != "maker" || len(r.Header.Get("Idempotency-Key")) < 12 {
				refuse(422, "invalid_request")
				return
			}
			if old := sessions[in.Reference]; old != nil {
				if old.Amount != in.Amount {
					refuse(409, "conflict")
					return
				}
				answer(200, old)
				return
			}
			payment := &intent{ID: ids.New().String(), Kind: "payment", Amount: in.Amount, Currency: in.Currency, Reference: in.Reference, State: "created", Mode: "sandbox"}
			all = append(all, payment)
			in.ID, in.PaymentID, in.State = ids.New().String(), payment.ID, "open"
			in.URL = "https://checkout.example.invalid/pay/cs_" + in.ID
			sessions[in.Reference] = in
			answer(201, in)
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
			state := map[string]string{"approve": "approved", "reject": "rejected"}[parts[1]]
			if state == "" || role != "checker" {
				refuse(403, "forbidden")
				return
			}
			find(parts[0]).State = state
			answer(200, find(parts[0]))
			if state == "approved" {
				find(parts[0]).State = "succeeded" // the simulated bank, at once
			}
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

// pay does what the payer does on the checkout page.
func (c payCore) pay(t *testing.T, checkout string) {
	t.Helper()
	token := checkout[strings.LastIndex(checkout, "/")+1:]
	for _, step := range []string{"transfer", "simulate-transfer"} {
		res, e := http.Post(c.URL+"/v1/checkout/"+token+"/"+step, "application/json", strings.NewReader("{}"))
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", step, res.StatusCode)
		}
	}
}

const paySecret = "whsec_vector"

// signed is a delivery as the core signs it.
func signed(body string, at time.Time, secret string) string {
	stamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "." + body))
	return "t=" + stamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestCosmicForgePayAdapter(t *testing.T) {
	core := newPayCore(t)
	f := setup(t)
	account := providers.CosmicForgePayAccount{Token: security.NewSecret(core.Maker), Webhook: security.NewSecret(paySecret), Merchant: core.Tenant, Mode: "test", ReturnURL: "https://app.example.invalid/payments"}
	p, e := providers.NewCosmicForgePay(core.URL, account, nil)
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
	// Transfers and custody cannot be switched on: neither is connected.
	for _, capability := range []string{"TRANSFER", "CUSTODY"} {
		bad := c
		bad.ID, bad.Capabilities, bad.PayoutApproved, bad.PayoutApprovalRef, bad.PayoutFeeApproved = ids.New(), []string{"COLLECTION", capability}, true, "x", true
		if e = f.s.Register(system(), bad, finance.Adapter{Collection: p, Refund: p}); e == nil {
			t.Fatal(capability)
		}
	}

	i, in := f.intent("cosmicforge-pay")
	if i.State != "INITIALIZED" || i.ProviderAccountID != c.ID || i.CheckoutURL == nil || !strings.Contains(*i.CheckoutURL, "/cs_") {
		t.Fatalf("%+v", i)
	}
	// Nobody has paid: asking again registers nothing and credits nothing.
	if again, e := f.s.CreateIntent(f.user, in, "cosmicforge-pay"); e != nil || again.ID != i.ID {
		t.Fatalf("%+v %v", again, e)
	}
	if i, e = f.s.VerifyIntent(f.user, i.ID); e != nil || i.State != "PENDING" {
		t.Fatalf("%+v %v", i, e)
	}
	core.pay(t, *i.CheckoutURL)
	// The callback only says when to look. A forged, stale or altered one is
	// refused, and a repeat is stored once.
	body := `{"id":"evt_1","type":"payment.succeeded","livemode":false,"data":{"object":"payment","reference":"` + i.Reference + `"}}`
	edge := serviceauth.WithPrincipal(context.Background(), serviceauth.Principal{Service: platform.APIGateway})
	for _, bad := range []string{"", signed(body, time.Now(), "whsec_other"), signed(body, time.Now().Add(-6*time.Minute), paySecret), signed(body+" ", time.Now(), paySecret)} {
		if e = f.s.IngestWebhook(edge, c.ID, []byte(body), bad); e == nil {
			t.Fatal("a callback was accepted: " + bad)
		}
	}
	for range 2 {
		if e = f.s.IngestWebhook(edge, c.ID, []byte(body), signed(body, time.Now(), paySecret)); e != nil {
			t.Fatal(e)
		}
	}
	if n, e := f.s.ProcessInbox(system()); e != nil || n != 1 {
		t.Fatalf("%d %v", n, e)
	}
	if i, e = f.s.GetIntent(f.user, i.ID); e != nil || i.State != "VERIFIED_SUCCESS" {
		t.Fatalf("%+v %v", i, e)
	}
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
	// Approval is not a refund. The core's older versions never carry one out.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		got, e := p.VerifyRefund(ctx, first)
		if e != nil || got.State != "PROCESSING" && got.State != "CONFIRMED_REFUNDED" {
			t.Fatalf("%+v %v", got, e)
		}
		if got.State == "CONFIRMED_REFUNDED" {
			break
		}
		if time.Now().After(deadline) {
			if os.Getenv("CF_COSMICFORGE_PAY_APPROVES_ONLY") == "" {
				t.Fatal("an approved refund was not carried out")
			}
			break
		}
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
	// A payment the payer never made ends when its checkout closes.
	closed, e := p.InitializeCharge(ctx, providers.ChargeRequest{Reference: "cf-" + ids.New().String(), Email: "payer@example.com", Currency: "NGN", IntentID: "closed", AmountMinor: 500, Channels: []string{"card"}})
	if e != nil {
		t.Fatal(e)
	}
	core.cancel(t, closed.Reference)
	if got, e := p.VerifyCharge(ctx, closed.Reference); e != nil || got.State != "VERIFIED_FAILURE" || got.IntentID != "closed" {
		t.Fatalf("%+v %v", got, e)
	}
	silent := account
	silent.Webhook = security.Secret{}
	quiet, e := providers.NewCosmicForgePay(core.URL, silent, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = quiet.ReceiveWebhook([]byte(body), signed(body, time.Now(), "")); !errors.Is(e, providers.ErrSignature) {
		t.Fatal("a callback was accepted without a signing secret")
	}
	unknown := account
	unknown.Token = security.NewSecret("cf_local_wrong")
	stranger, e := providers.NewCosmicForgePay(core.URL, unknown, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = stranger.VerifyCharge(ctx, i.Reference); !errors.Is(e, providers.ErrUnknown) {
		t.Fatal(e)
	}
	for _, bad := range [][4]string{{"http://pay.example", core.Tenant, "test", account.ReturnURL}, {"https://pay.example", "1002", "test", account.ReturnURL}, {"https://pay.example", core.Tenant, "live", account.ReturnURL}, {"https://pay.example", core.Tenant, "test", "http://app.example"}, {"https://pay.example", core.Tenant, "test", ""}} {
		wrong := account
		wrong.Merchant, wrong.Mode, wrong.ReturnURL = bad[1], bad[2], bad[3]
		if _, e = providers.NewCosmicForgePay(bad[0], wrong, nil); e == nil {
			t.Fatal(bad)
		}
	}
}

func (c payCore) cancel(t *testing.T, reference string) {
	t.Helper()
	call := func(method, path string, out any) {
		r, _ := http.NewRequest(method, c.URL+"/v1/merchants/"+c.Tenant+"/checkout-sessions"+path, strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+c.Maker)
		r.Header.Set("Content-Type", "application/json")
		res, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(out) != nil {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
	}
	var page struct{ Items []struct{ ID string } }
	call("GET", "?reference="+reference, &page)
	if len(page.Items) != 1 {
		t.Fatalf("%+v", page)
	}
	call("POST", "/"+page.Items[0].ID+"/cancel", &struct{}{})
}
