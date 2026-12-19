package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"sync/atomic"
	"testing"
)

func exerciseOperatorPackage(t *testing.T, k *domaintest.Kit, seller, company, product, sku, buyer, booking ids.ID, quote map[string]any, call func(ids.ID, string, any) domaintest.Response, lost *atomic.Bool) {
	ctx := t.Context()
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	var service, installer, other ids.ID
	if e := k.RT.Pool.QueryRow(ctx, `SELECT s.id,s.workspace_id,t.worker_id FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE b.id=$1`, booking).Scan(&service, &installer, &other); e != nil {
		t.Fatal(e)
	}
	session := func(actor ids.ID) ids.ID {
		id := ids.New()
		if _, e := k.RT.Pool.Exec(ctx, "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", id, actor); e != nil {
			t.Fatal(e)
		}
		return id
	}
	vendorStep, operatorStep := session(seller), session(other)
	post := func(actor, step ids.ID, path string, body any) domaintest.Response {
		return k.ActorSession(actor, step, "POST", "/combined/packages"+path, ids.New().String(), body)
	}
	goods := map[string]any{"product_id": product, "product_version": 1, "variant_id": sku, "unit": "PIECE", "quantity": "1"}
	create := map[string]any{"name": "Mower and licensed operator", "cancellation_terms": "Return and inspection apply to hire only", "installation_terms": "Operator attendance is independently accepted and billed", "equipment_id": quote["equipment_id"], "workspace_id": company, "installer_workspace_id": installer, "service_id": service, "service_version": 1, "goods": goods}
	goods["quantity"] = "2"
	expect(post(seller, vendorStep, "", create), 409)
	goods["quantity"] = "1"
	p := expect(post(seller, vendorStep, "", create), 201)
	id := p["id"].(string)
	base := "/" + id
	terms := p["partnership"].(map[string]any)["terms_digest"]
	publish := map[string]int{"version": 1}
	expect(post(seller, vendorStep, base+"/publish", publish), 409)
	decision := map[string]any{"terms_digest": terms, "action": "ACCEPT"}
	expect(post(seller, vendorStep, base+"/partnership", decision), 409)
	expect(post(other, operatorStep, base+"/partnership", decision), 200)
	expect(post(seller, vendorStep, base+"/publish", publish), 200)
	directory := func() string {
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "GET", "/vendor-artisan/combined/packages", "", nil)
		expect(r, 200)
		return string(r.Raw)
	}
	if view := directory(); !strings.Contains(view, id) || strings.Contains(view, "M-20") || strings.Contains(view, company.String()) || strings.Contains(view, installer.String()) {
		t.Fatal("unsafe or missing offer", view)
	}
	quote["package_id"] = id
	quote["package_version"] = 2
	expect(call(buyer, "quote", quote), 409)
	quote["package_version"] = 1
	expect(call(ids.New(), "quote", quote), 409)
	first := expect(call(buyer, "quote", quote), 200)
	h := first["terms"].(map[string]any)
	pair := h["operator_package"].(map[string]any)
	if h["rent_minor"] != 4000.0 || h["deposit_minor"] != 5000.0 || pair["separate_payments"] != true || pair["labour_minor"] != 17000.0 || pair["package_id"] != id || pair["operator_booking_digest"] != strings.Repeat("c", 64) {
		t.Fatal(first)
	}
	second := expect(call(buyer, "quote", quote), 200)
	act := func(hire map[string]any, op string, v int) domaintest.Response {
		return call(buyer, hire["id"].(string)+"/"+op, map[string]any{"version": v, "digest": hire["digest"]})
	}
	lost.Store(true)
	expect(act(first, "reserve", 1), 409)
	lost.Store(false)
	expect(act(first, "reserve", 1), 200)
	expect(act(second, "reserve", 1), 409)
	decision["action"] = "WITHDRAW"
	expect(post(other, operatorStep, base+"/partnership", decision), 200)
	if strings.Contains(directory(), id) {
		t.Fatal("withdrawn package still public")
	}
	expect(act(first, "cancel", 2), 200)
	expect(act(second, "reserve", 1), 409)
	expect(call(buyer, "quote", quote), 409)
	var n int
	if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM provider_operator_hires h JOIN artisan_service_bookings b ON b.id=h.booking_id AND b.digest=h.booking_digest WHERE h.package_id=$1 AND h.booking_id=$2 AND b.state='CONFIRMED'`, id, booking).Scan(&n); e != nil || n != 2 {
		t.Fatal("lost independent operator agreement", n, e)
	}
	delete(quote, "package_id")
	delete(quote, "package_version")
	expect(call(buyer, "quote", quote), 200)
}
