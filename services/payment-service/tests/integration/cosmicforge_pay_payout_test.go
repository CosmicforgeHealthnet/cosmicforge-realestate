package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// do is what a person does at the core itself, outside the adapter.
func (c payCore) do(t *testing.T, token, method, path, body string) map[string]any {
	t.Helper()
	r, _ := http.NewRequest(method, c.URL+"/v1/merchants/"+c.Tenant+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	res, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	if json.Unmarshal(b, &out) != nil || res.StatusCode > 201 {
		t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	return out
}

// The core needs two payments of earlier days, of 30000 and 2500 kobo with the
// references FUND-30000 and FUND-2500: money of today cannot be paid out.
func TestCosmicForgePayPayoutsAndSettlements(t *testing.T) {
	core := newPayCore(t)
	approvesOnly := os.Getenv("CF_COSMICFORGE_PAY_APPROVES_ONLY") != ""
	p, e := providers.NewCosmicForgePay(core.URL, providers.CosmicForgePayAccount{Token: security.NewSecret(core.Key), Webhook: security.NewSecret(paySecret), Merchant: core.Tenant, Mode: "test", ReturnURL: "https://app.example.invalid/payments"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()

	account := providers.Bank{BankCode: "900001", AccountNumber: "0123454821"}
	named, e := p.VerifyBank(ctx, account)
	if e != nil || named.Name == "" || named.AccountNumber != account.AccountNumber {
		t.Fatalf("%+v %v", named, e)
	}
	to, e := p.CreateRecipient(ctx, named)
	if e != nil {
		t.Fatal(e)
	}
	if again, e := p.CreateRecipient(ctx, named); e != nil || again != to {
		t.Fatalf("a repeat made another recipient: %s %v", again, e)
	}
	wrong := named
	wrong.Name = "Somebody Else"
	if _, e = p.CreateRecipient(ctx, wrong); !errors.Is(e, providers.ErrMismatch) {
		t.Fatalf("another person's account: %v", e)
	}
	if r, e := p.FetchRecipient(ctx, to); e != nil || !r.Active || r.Reference != to || r.Currency != "NGN" || r.Mode != "test" || r.MerchantKey() != core.Tenant {
		t.Fatalf("%+v %v", r, e)
	}
	if _, e = p.FetchRecipient(ctx, "../intents"); !errors.Is(e, providers.ErrMismatch) {
		t.Fatal(e)
	}
	if _, e = p.FetchRecipient(ctx, ids.New().String()); !errors.Is(e, providers.ErrUnknown) {
		t.Fatal(e)
	}

	balance := func() int64 {
		t.Helper()
		b, e := p.FetchBalance(ctx)
		if e != nil || len(b) != 1 || b[0].Currency != "NGN" {
			t.Fatalf("%+v %v", b, e)
		}
		return b[0].AmountMinor
	}
	before := balance()
	ask := func(amount int64) providers.Transfer {
		return providers.Transfer{Reference: "cfp-" + ids.New().String(), RecipientRef: to, AmountMinor: amount, Currency: "NGN"}
	}
	// decide has the core's checker answer, and waits for what comes of it.
	decide := func(in providers.Transfer, action, want string) providers.Transfer {
		t.Helper()
		asked, e := p.InitiateTransfer(ctx, in)
		if e != nil || asked.State != "PROCESSING" || asked.MerchantKey() != core.Tenant {
			t.Fatalf("%+v %v", asked, e)
		}
		if again, e := p.InitiateTransfer(ctx, in); e != nil || again.Reference != in.Reference {
			t.Fatalf("%+v %v", again, e)
		}
		if balance() != before-in.AmountMinor {
			t.Fatal("one request holds its amount once")
		}
		found := core.do(t, core.Key, "GET", "/payouts?q="+in.Reference, "")["items"].([]any)
		if len(found) != 1 {
			t.Fatalf("a repeat made another payout: %d", len(found))
		}
		core.act(t, core.Checker, found[0].(map[string]any)["id"].(string), action)
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			got, e := p.VerifyTransfer(ctx, in.Reference)
			if e != nil || got.RecipientRef != to || got.AmountMinor != in.AmountMinor || got.Mode != "test" || !got.FeeKnown || got.FeeMinor != 0 || got.State != "PROCESSING" && got.State != want {
				t.Fatalf("%+v %v", got, e)
			}
			if got.State == want {
				return got
			}
			if time.Now().After(deadline) || approvesOnly {
				if !approvesOnly {
					t.Fatal("an approved payout was not carried out")
				}
				return got
			}
		}
	}
	decide(ask(4000), "approve", "CONFIRMED_PAID")
	before = balance()
	if no := decide(ask(1000), "reject", "CONFIRMED_FAILED"); !no.NoEffectConfirmed || balance() != before {
		t.Fatalf("a rejected payout keeps money: %+v", no)
	}
	if no := decide(ask(10101), "approve", "CONFIRMED_FAILED"); !approvesOnly && (!no.NoEffectConfirmed || balance() != before) {
		t.Fatalf("a payout the bank refused keeps money: %+v", no)
	}
	if _, e = p.InitiateTransfer(ctx, ask(before+1)); !errors.Is(e, providers.ErrUnknown) {
		t.Fatalf("more than there is: %v", e)
	}
	if _, e = p.VerifyTransfer(ctx, "cfp-"+ids.New().String()); !errors.Is(e, providers.ErrUnknown) {
		t.Fatalf("an unknown payout is not a failed one: %v", e)
	}
	if e = p.FinalizeOTP(ctx, "x", "1"); !errors.Is(e, providers.ErrUnsupported) {
		t.Fatal(e)
	}

	// The core settles to the merchant's own approved bank account.
	request := core.do(t, core.Maker, "POST", "/settlement-accounts", `{"bank":"Example Bank","account_number":"0123454821","account_name":"Example Homes Ltd"}`)
	core.do(t, core.Checker, "POST", "/settlement-accounts/requests/"+request["id"].(string)+"/approve", `{"reason":"contract test"}`)
	if _, e = p.FetchSettlement(ctx, "2026-01-01"); !errors.Is(e, providers.ErrMismatch) {
		t.Fatalf("an open batch is no settlement: %v", e)
	}
	var ready string
	for _, x := range core.do(t, core.Key, "GET", "/settlements", "")["items"].([]any) {
		if b := x.(map[string]any); b["state"] == "ready" {
			ready = b["amount_minor"].(string)
		}
	}
	ref := core.do(t, core.Owner, "POST", "/settlements/simulate-pay", `{"amount_minor":"`+ready+`"}`)["id"].(string)
	batch, e := p.FetchSettlement(ctx, ref)
	if e != nil || batch.State != "settled" || batch.Currency != "NGN" || batch.SettledAt == nil || batch.AmountMinor < 32500 {
		t.Fatalf("%+v %v", batch, e)
	}
	members, e := p.SettlementTransactions(ctx, ref)
	if e != nil {
		t.Fatal(e)
	}
	var gross, fees int64
	for _, c := range members {
		if c.State != "VERIFIED_SUCCESS" || c.MerchantKey() != core.Tenant || c.Mode != "test" {
			t.Fatalf("%+v", c)
		}
		gross += c.AmountMinor
		fees += c.FeeMinor
	}
	if gross != batch.AmountMinor || fees != batch.FeeMinor {
		t.Fatalf("the payments of the batch are not its amount: %d %d %+v", gross, fees, batch)
	}
	if listed, e := p.ListTransactions(ctx, ""); e != nil || len(listed) < 2 {
		t.Fatalf("%d %v", len(listed), e)
	}
	if none, e := p.ListTransactions(ctx, "90"); e != nil || len(none) != 0 {
		t.Fatalf("%d %v", len(none), e)
	}
}

// A payment through the adapter that the payer's bank takes back, and one that
// the payer never makes, both learned from callbacks.
func TestCosmicForgePayDisputeAndExpiry(t *testing.T) {
	core := newPayCore(t)
	f := setup(t)
	life := lifecycle.New(f.s)
	p, e := providers.NewCosmicForgePay(core.URL, providers.CosmicForgePayAccount{Token: security.NewSecret(core.Key), Webhook: security.NewSecret(paySecret), Merchant: core.Tenant, Mode: "test", ReturnURL: "https://app.example.invalid/payments"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	f.cfg.Operational = false
	if e = f.s.Register(system(), f.cfg, finance.Adapter{Collection: f.fake}); e != nil {
		t.Fatal(e)
	}
	c := f.cfg
	c.ID, c.PoolID, c.Name, c.MerchantRef, c.Operational, c.DVAApproved, c.Capabilities = ids.New(), ids.New(), "cosmicforge-pay", core.Tenant, true, false, []string{"COLLECTION", "TRANSFER"}
	c.PayoutApproved, c.PayoutApprovalRef, c.PayoutFeeApproved = true, "approval-1", true
	if e = f.s.Register(system(), c, finance.Adapter{Collection: p, Refund: p, Payout: p, Settlement: p, Reversal: p}); e != nil {
		t.Fatal(e)
	}
	edge := serviceauth.WithPrincipal(context.Background(), serviceauth.Principal{Service: platform.APIGateway})
	deliver := func(kind, data string, want string) {
		t.Helper()
		body := `{"id":"evt_` + ids.New().String() + `","type":"` + kind + `","livemode":false,"data":` + data + `}`
		if e := f.s.IngestWebhook(edge, c.ID, []byte(body), signed(body, time.Now(), paySecret)); e != nil {
			t.Fatal(e)
		}
		if _, e := f.s.ProcessInbox(system()); e != nil {
			t.Fatal(e)
		}
		var status string
		if e := f.s.DB.QueryRow(context.Background(), `SELECT status FROM provider_inbox WHERE provider_account_id=$1 ORDER BY inbox_id DESC LIMIT 1`, c.ID).Scan(&status); e != nil || status != want {
			t.Fatalf("%s: %s %v", kind, status, e)
		}
	}

	never, _ := f.intent("never-paid")
	if e = p.CancelCharge(context.Background(), never.Reference); e != nil {
		t.Fatal(e)
	}
	if e = p.CancelCharge(context.Background(), never.Reference); e != nil {
		t.Fatalf("closing twice: %v", e)
	}
	deliver("checkout.expired", `{"object":"checkout","reference":"`+never.Reference+`"}`, "PROCESSED")
	if never, e = f.s.GetIntent(f.user, never.ID); e != nil || never.State != "VERIFIED_FAILURE" {
		t.Fatalf("%+v %v", never, e)
	}

	paid, _ := f.intent("paid-then-disputed")
	core.pay(t, *paid.CheckoutURL)
	deliver("payment.succeeded", `{"object":"payment","reference":"`+paid.Reference+`"}`, "PROCESSED")
	if e = p.CancelCharge(context.Background(), paid.Reference); !errors.Is(e, providers.ErrUnknown) {
		t.Fatalf("a paid checkout was closed: %v", e)
	}
	session := core.do(t, core.Key, "GET", "/checkout-sessions?reference="+paid.Reference, "")["items"].([]any)[0].(map[string]any)
	dispute := core.do(t, core.Owner, "POST", "/disputes/simulate-open", `{"payment_id":"`+session["payment_id"].(string)+`","amount_minor":10000,"reason":"duplicate"}`)["id"].(string)
	notice := `{"object":"dispute","id":"` + dispute + `","status":"%s"}`
	// Open is not lost: nothing is taken back, and the case stays visible.
	deliver("dispute.updated", strings.Replace(notice, "%s", "evidence_required", 1), "PENDING")
	reversed := func() (n int) {
		if e := f.s.DB.QueryRow(context.Background(), `SELECT count(*) FROM financial_reversals WHERE intent_id=$1 AND amount_minor=10000`, paid.ID).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return
	}
	if reversed() != 0 {
		t.Fatal("an open dispute took the money back")
	}
	core.do(t, core.Owner, "POST", "/disputes/"+dispute+"/accept", `{}`)
	deliver("dispute.updated", strings.Replace(notice, "%s", "lost", 1), "PROCESSED")
	if reversed() != 1 {
		t.Fatal("a lost dispute was not booked")
	}
	if _, e = life.ReverseCollection(system(), lifecycle.ReversalRequest{IntentID: paid.ID, ProviderReference: "dispute:" + dispute, AuthorityRef: "x", Approvers: []string{"a", "b"}}); e != nil || reversed() != 1 {
		t.Fatalf("a repeat: %v", e)
	}
}
