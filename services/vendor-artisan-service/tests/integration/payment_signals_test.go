package integration

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func exercisePaymentSignals(t *testing.T, k *domaintest.Kit, owner, session, wallet ids.ID, workspace string, q domainkit.BookingBacking, observed *atomic.Value) {
	t.Helper()
	ctx := t.Context()
	url := "/finance/payment-outcomes?workspace_id=" + workspace + "&authority_id=" + q.Quote.String()
	actor := func() map[string]any {
		t.Helper()
		r := k.ActorSession(owner, session, "GET", url, "", nil)
		if r.Status != 200 || strings.Contains(string(r.Raw), wallet.String()) {
			t.Fatalf("outcome %d %s", r.Status, r.Raw)
		}
		return r.Data()
	}
	if v := actor(); v["refresh_pending"] != true || v["outcome"] != nil {
		t.Fatal(v)
	}
	if r := k.Actor(owner, "GET", url, "", nil); r.Status == 200 {
		t.Fatal("outcome without step up")
	}
	if r := k.Actor(k.Account("other-outcomes@example.test"), "GET", url, "", nil); r.Status != 404 {
		t.Fatal(r.Status, string(r.Raw))
	}
	generation := func() int64 {
		t.Helper()
		var n int64
		if err := k.RT.Pool.QueryRow(ctx, "SELECT generation FROM provider_earning_outcomes WHERE authority_id=$1", q.Quote).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	deliver := func(typ, kind string, id ids.ID, body any, match bool) {
		t.Helper()
		before := generation()
		ev := domaintest.Envelope(t, platform.PaymentService, "finance."+typ+".v1", kind, id, body)
		for range 2 {
			if err := k.Deliver(usecases.PaymentConsumer(ev.EventType), usecases.PaymentHandler, ev); err != nil {
				t.Fatal(err)
			}
		}
		if match {
			before++
		}
		if got := generation(); got != before {
			t.Fatalf("%s signal generation %d want %d", typ, got, before)
		}
	}
	for _, source := range []platform.Service{platform.PaymentService, platform.AdminService} {
		id := ids.New()
		if source == platform.PaymentService {
			id = *q.Intent
		}
		bad := domaintest.Envelope(t, source, "finance.payment.collected.v1", "payment_intent", id, map[string]any{"intent_id": ids.New()})
		if err := k.Deliver(usecases.PaymentConsumer(bad.EventType), usecases.PaymentHandler, bad); err == nil {
			t.Fatal("invalid source or aggregate accepted")
		}
	}
	unrelated := ids.New()
	deliver("payment.collected", "payment_intent", unrelated, map[string]any{"intent_id": unrelated}, false)
	deliver("payment.collected", "payment_intent", *q.Intent, map[string]any{"intent_id": q.Intent, "amount_minor": 1000000000}, true)
	deliver("allocation_created", "allocation", *q.Allocation, map[string]any{"allocation_id": q.Allocation, "intent_id": q.Intent, "quote_id": q.Quote}, true)
	line := ids.New()
	value := domainkit.ProviderOutcome{Authority: q.Quote, Wallet: ids.New(), Quote: q.Quote, Intent: *q.Intent, Allocation: *q.Allocation, Role: "ARTISAN", Currency: q.Currency, Collection: "VERIFIED_SUCCESS", Funded: true, Lines: []domainkit.ProviderOutcomeLine{{ID: line, State: "PROTECTED", Allocated: 149000}}}
	observed.Store(value)
	if err := k.App.Sweep(ctx); err == nil {
		t.Fatal("wallet substitution accepted")
	}
	if v := actor(); v["outcome"] != nil {
		t.Fatal("unconfirmed value displayed", v)
	}
	value.Wallet = wallet
	observed.Store(value)
	deliver("wallet_spent", "allocation", *q.Allocation, map[string]any{"allocation_id": q.Allocation, "intent_id": q.Intent, "quote_id": q.Quote}, true)
	check := func(paid float64) {
		t.Helper()
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		v := actor()
		if v["refresh_pending"] != false || v["outcome"] == nil {
			t.Fatal(v)
		}
		l := v["outcome"].(map[string]any)["lines"].([]any)[0].(map[string]any)
		if l["paid_minor"] != paid || l["allocated_minor"] != 149000.0 || l["withheld_minor"] != float64(value.Lines[0].Withheld) || l["disputed_minor"] != float64(value.Lines[0].DisputedMinor) {
			t.Fatal(l)
		}
	}
	check(0)
	deliver("allocation_released", "allocation_line", unrelated, map[string]any{"line_id": unrelated}, false)
	deliver("allocation_released", "allocation_line", line, map[string]any{"line_id": line}, true)
	payout, refund, review := ids.New(), ids.New(), ids.New()
	deliver("payout_confirmed", "payout", payout, map[string]any{"line_id": line, "payout_id": payout, "wallet_id": unrelated}, false)
	deliver("payout_confirmed", "payout", payout, map[string]any{"line_id": line, "payout_id": payout, "wallet_id": wallet, "amount_minor": 999999}, true)
	if v := actor(); v["refresh_pending"] != true {
		t.Fatal(v)
	}
	check(0)
	deliver("refund_state_changed", "refund", refund, map[string]any{"line_id": line, "refund_id": refund, "intent_id": q.Intent}, true)
	deliver("case_opened", "financial_case", review, map[string]any{"case_id": review, "line_id": line, "intent_id": q.Intent}, true)
	value.Lines[0].Withheld = 31000
	value.Lines[0].DisputedMinor = 31000
	value.Lines[0].Disputed = true
	observed.Store(value)
	check(0)
	deliver("case_decided", "financial_case", review, map[string]any{"case_id": review}, true)
	for key, id := range map[string]ids.ID{"refund_id": refund, "payout_id": payout, "intent_id": *q.Intent} {
		reversal := ids.New()
		deliver("financial_reversed", "reversal", reversal, map[string]any{"reversal_id": reversal, key: id}, true)
	}
	// A late or forged event amount cannot override a current signed outcome.
	value.Lines = []domainkit.ProviderOutcomeLine{{ID: line, State: "PAID_OUT", Allocated: 149000, Released: 149000, Reserved: 149000, Paid: 149000}}
	observed.Store(value)
	check(149000)
}
