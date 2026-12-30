package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Payment owns the facts. Marketplace shows them unchanged, says what a
// payment was for and keeps what people only noted apart.
func TestCustomerReadsWhatTheyPaid(t *testing.T) {
	m := newMarket(t)
	ada, ben := m.Account("ada@pays.test"), m.Account("ben@pays.test")
	m.get(ada, "/payments/statement", 503)

	wallet, intent, last := ids.New(), ids.New(), ids.New()
	var asked []domaintest.Call
	m.pay = func(c domaintest.Call) (int, any) {
		asked = append(asked, c)
		switch {
		case c.Path == "/internal/v1/wallets/me" && c.Actor == ada:
			return 200, []any{map[string]any{"wallet_id": wallet, "currency": "NGN"}}
		case c.Path == "/internal/v1/wallets/me":
			return 200, []any{}
		case c.Path == "/internal/v1/wallets/"+wallet.String()+"/statement" && c.Actor == ada:
			return 200, map[string]any{"wallet_id": wallet, "currency": "NGN", "totals": map[string]any{"paid_minor": 900, "pending_minor": 40, "refunded_minor": 100, "net_minor": 800}, "next_before": last,
				"items": []any{map[string]any{"entry_id": last, "kind": "PAYMENT", "state": "PAID", "amount_minor": 900, "currency": "NGN", "category": "STAY", "source_ref": "x", "intent_id": intent, "created_at": time.Now(), "updated_at": time.Now()}}}
		}
		return 404, nil
	}
	out := m.get(ada, "/payments/statement?limit=1", 200).Data()
	w := obj(out["wallets"].([]any)[0])
	totals, item := obj(w["totals"]), obj(w["items"].([]any)[0])
	if totals["paid_minor"].(float64) != 900 || totals["pending_minor"].(float64) != 40 || totals["net_minor"].(float64) != 800 || item["state"] != "PAID" || item["about"] != nil || w["next_before"] != last.String() {
		t.Fatalf("statement %v", out)
	}
	if len(out["noted_elsewhere"].([]any)) != 0 {
		t.Fatalf("nothing was noted: %v", out)
	}
	m.get(ada, "/payments/statement?before="+last.String(), 400)
	m.get(ada, "/payments/statement?wallet_id="+wallet.String()+"&before="+last.String(), 200)
	if q := asked[len(asked)-1]; !strings.Contains(q.Query, "before="+last.String()) {
		t.Fatalf("the page was not passed on: %+v", q)
	}

	// Another person has no wallet here and learns nothing about this one.
	if n := len(m.get(ben, "/payments/statement", 200).Data()["wallets"].([]any)); n != 0 {
		t.Fatalf("%d wallets", n)
	}
	m.get(ben, "/payments/statement?wallet_id="+wallet.String(), 404)
}
