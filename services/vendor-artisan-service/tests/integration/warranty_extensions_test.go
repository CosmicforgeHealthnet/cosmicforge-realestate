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

func exerciseExtension(t *testing.T, k *domaintest.Kit, buy domainkit.CommerceHoldRequest, owner, session, wid, other, foreign, po, grn ids.ID) {
	t.Helper()
	ctx := t.Context()
	type body = map[string]any
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	check := func(days, version int) {
		t.Helper()
		var ok bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT issuer='Factory' AND terms='Factory defects' AND version=$2
 AND ends_at=starts_at+($3::int*interval '24 hours') FROM vendor_product_warranties WHERE id=$1`, wid, version, days).Scan(&ok); err != nil || !ok {
			t.Fatal("coverage changed", err, days, version)
		}
	}
	check(30, 1)
	path := "/vendor/warranties/" + wid.String() + "/extensions"
	input := body{"version": 1, "days": 45, "scope": "PRODUCT"}
	offer := func(status int) body {
		t.Helper()
		return expect(k.ActorSession(owner, session, "POST", path, ids.New().String(), input), status)
	}
	expect(k.Actor(owner, "POST", path, ids.New().String(), input), 403)
	decline := offer(201)
	offer(409)
	consent := domainkit.BuyerExtensionConsent{CommerceHoldRequest: buy, ExtensionChoice: domainkit.ExtensionChoice{Warranty: wid, ExtensionConsent: domainkit.ExtensionConsent{ID: ids.MustParse(decline["id"].(string)), Terms: decline["terms_digest"].(string), Decision: "DECLINE"}}}
	decide := func(who ids.ID, key string, code int) body {
		t.Helper()
		return expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, "POST", "/vendor-artisan/commerce/warranty-extensions", key, consent), code)
	}
	decide(buy.Buyer, ids.New().String(), 200)
	check(30, 1)
	input["scope"] = "EQUIPMENT"
	if grn != (ids.ID{}) {
		offer(409)
		input["scope"] = "SUPPLIER"
		offer(409)
		input["receipt_id"] = ids.New()
		offer(409)
		input["receipt_id"] = grn
	}
	next := offer(201)
	consent.ID = ids.MustParse(next["id"].(string))
	consent.Terms = next["terms_digest"].(string)
	consent.Decision = "ACCEPT"
	reader := func(visible bool) string {
		t.Helper()
		read := "/vendor-artisan/commerce/commitments/" + buy.Quote.String() + "/orders?buyer_ref=" + buy.Buyer.String() + "&checkout_ref=" + buy.Checkout.String() + "&quote_digest=" + buy.Digest
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buy.Buyer}, "GET", read, "", nil)
		expect(r, 200)
		if strings.Contains(string(r.Raw), consent.Terms) != visible || strings.Contains(string(r.Raw), owner.String()) || strings.Contains(string(r.Raw), other.String()) {
			t.Fatal("incorrect extension ownership", string(r.Raw))
		}
		return string(r.Raw)
	}
	if grn != (ids.ID{}) {
		reader(false)
		if next["state"] != "SUPPLIER_REVIEW" {
			t.Fatal(next)
		}
		decide(buy.Buyer, ids.New().String(), 404)
		list := "/vendor/procurement/purchase-orders/" + po.String() + "/warranty-extensions"
		expect(k.Actor(other, "GET", list, "", nil), 403)
		r := k.ActorSession(other, foreign, "GET", list, "", nil)
		expect(r, 200)
		if len(r.Items()) != 1 || strings.Contains(string(r.Raw), wid.String()) || strings.Contains(string(r.Raw), buy.Buyer.String()) || !strings.Contains(string(r.Raw), consent.Terms) || !strings.Contains(string(r.Raw), grn.String()) {
			t.Fatal("supplier extension disclosure", string(r.Raw))
		}
		response := "/vendor/warranty-extensions/" + consent.ID.String() + "/respond"
		approval := body{"terms_digest": consent.Terms, "decision": "ACCEPT"}
		expect(k.ActorSession(owner, session, "POST", response, ids.New().String(), approval), 404)
		expect(k.ActorSession(other, foreign, "POST", response, ids.New().String(), approval), 200)
		expect(k.ActorSession(other, foreign, "POST", response, ids.New().String(), approval), 404)
		check(30, 1)
	}
	reader(true)
	decide(other, ids.New().String(), 404)
	consent.Terms = strings.Repeat("c", 64)
	decide(buy.Buyer, ids.New().String(), 404)
	consent.Terms = next["terms_digest"].(string)
	check(30, 1)
	key := ids.New().String()
	for range 2 {
		res := decide(buy.Buyer, key, 200)
		if res["warranty_id"] != wid.String() || res["decision"] != "ACCEPT" || res["terms_digest"] != consent.Terms {
			t.Fatal(res)
		}
	}
	decide(buy.Buyer, ids.New().String(), 404)
	offer(409)
	check(75, 2)
	if response := reader(true); !strings.Contains(response, "original_ends_at") || !strings.Contains(response, `"state":"ACCEPTED"`) {
		t.Fatal("original warranty deadline missing", response)
	}
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_warranty_extensions SET new_end=$2 WHERE id=$1", consent.ID, time.Now().Add(180*24*time.Hour)); e == nil {
		t.Fatal("mutable extension")
	}
	if grn != (ids.ID{}) {
		var blocked bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_open_commitments c JOIN provider_workspaces w ON w.id=c.workspace_id
 WHERE w.created_by=$1 AND c.kind='SUPPLIER_WARRANTY' AND c.resource_id=$2)`, other, consent.ID).Scan(&blocked); e != nil || !blocked {
			t.Fatal("supplier exit would orphan coverage", e)
		}
	}
}
