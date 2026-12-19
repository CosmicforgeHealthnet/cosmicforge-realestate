package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseOrderPreferences(t *testing.T, k *domaintest.Kit, ws, foreign string, read func() domaintest.Response) {
	t.Helper()
	ctx := t.Context()
	buyer := ids.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed := func(workspace string, actor ids.ID) domainkit.BuyerPreferenceCommand {
		t.Helper()
		quote, hold, order, checkout := ids.New(), ids.New(), ids.New(), ids.New()
		exec("INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at) VALUES($1,$2,$3,repeat('a',64),'{}',now()+interval '1 day')", quote, actor, checkout)
		exec("INSERT INTO vendor_checkout_holds(id,quote_id,state) VALUES($1,$2,'PAID')", hold, quote)
		exec(`INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 VALUES($1,$2,$3,$4,repeat('a',64),$5,'1','{}',now()+interval '1 day','PAID')`, order, hold, workspace, ids.New(), ids.New())
		expiry := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
		return domainkit.BuyerPreferenceCommand{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: actor, Checkout: checkout, Quote: quote, Digest: strings.Repeat("a", 64)}, CustomerPreference: domainkit.CustomerPreference{Order: order, Decision: "GRANT", Channel: "IN_APP", Expires: &expiry}}
	}
	first, second, other, elsewhere := seed(ws, buyer), seed(ws, buyer), seed(ws, ids.New()), seed(foreign, buyer)
	const path = "/vendor-artisan/commerce/order-preferences/"
	call := func(who ids.ID, method string, x domainkit.BuyerPreferenceCommand, key string, want int) map[string]any {
		t.Helper()
		p := path + x.Order.String()
		var body any = x
		if method == "GET" {
			p += "?checkout_ref=" + x.Checkout.String() + "&quote_id=" + x.Quote.String() + "&quote_digest=" + x.Digest
			body = nil
		}
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorID: who, ActorDomain: platform.DomainMarketplace}, method, p, key, body)
		if r.Status != want {
			t.Fatalf("%s wanted %d got %d %s", method, want, r.Status, r.Raw)
		}
		if want >= 400 {
			return nil
		}
		if strings.Contains(string(r.Raw), buyer.String()) {
			t.Fatal("preference response exposed identity")
		}
		return r.Data()
	}
	checkAlias := func(id ids.ID, want bool) string {
		t.Helper()
		r := read()
		if r.Status != 200 || strings.Contains(string(r.Raw), buyer.String()) || strings.Contains(string(r.Raw), "example.test") {
			t.Fatal("private customer data exposed")
		}
		for _, item := range r.Items() {
			row := item.(map[string]any)
			if row["order_id"] != id.String() {
				continue
			}
			aftercare, show := row["aftercare"].(map[string]any)
			if show != want {
				t.Fatalf("aftercare shown=%v wanted %v", show, want)
			}
			if !show {
				return ""
			}
			if aftercare["channel"] != "IN_APP" || len(aftercare) != 3 {
				t.Fatal("unapproved preference disclosure")
			}
			return aftercare["relationship_ref"].(string)
		}
		t.Fatal("missing paid order")
		return ""
	}
	if call(buyer, "GET", first, "", 200)["state"] != "UNSET" {
		t.Fatal("preference created implicitly")
	}
	checkAlias(first.Order, false)
	call(other.Buyer, "GET", first, "", 404)
	call(other.Buyer, "POST", first, ids.New().String(), 404)
	wrong := first
	wrong.Digest = strings.Repeat("b", 64)
	call(buyer, "POST", wrong, ids.New().String(), 404)
	key := ids.New().String()
	for range 2 {
		if call(buyer, "POST", first, key, 200)["state"] != "ACTIVE" {
			t.Fatal("grant failed")
		}
	}
	call(buyer, "POST", first, ids.New().String(), 409)
	ref := checkAlias(first.Order, true)
	checkAlias(second.Order, false)
	if ref == "" || ref == buyer.String() {
		t.Fatal("invalid alias")
	}
	for _, trial := range []domainkit.BuyerPreferenceCommand{other, elsewhere} {
		trial.Previous = &first.Order
		call(trial.Buyer, "POST", trial, ids.New().String(), 404)
	}
	second.Previous = &first.Order
	call(buyer, "POST", second, ids.New().String(), 200)
	if checkAlias(second.Order, true) != ref {
		t.Fatal("consented orders not linked")
	}
	first.CustomerPreference = domainkit.CustomerPreference{Order: first.Order, Version: 1, Decision: "REVOKE"}
	call(buyer, "POST", first, ids.New().String(), 200)
	checkAlias(first.Order, false)
	if call(buyer, "GET", first, "", 200)["state"] != "REVOKED" {
		t.Fatal("revoke not recorded")
	}
	exec("UPDATE vendor_order_preferences SET expires_at=now()-interval '1 minute' WHERE order_id=$1", second.Order)
	checkAlias(second.Order, false)
	if call(buyer, "GET", second, "", 200)["state"] != "EXPIRED" {
		t.Fatal("expiry ignored")
	}
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	var ok bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM vendor_order_preference_history)=4
 AND NOT EXISTS(SELECT FROM vendor_order_preferences WHERE relationship_ref IS NOT NULL OR channel IS NOT NULL)
 AND (SELECT count(*) FROM outbox_events WHERE event_type='artisan.customer_preference.changed.v1')=4
 AND NOT EXISTS(SELECT FROM outbox_events WHERE event_type='artisan.customer_preference.changed.v1'
 AND (payload::text LIKE '%'||$1::text||'%' OR payload::text LIKE '%'||$2::text||'%'))`, ref, buyer.String()).Scan(&ok); err != nil || !ok {
		t.Fatal("expiry history or privacy", err)
	}
}
