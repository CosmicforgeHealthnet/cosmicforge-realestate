package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func projectFixture(t *testing.T, items ...domainkit.ProjectLine) (domainkit.ProjectSchedule, *atomic.Bool) {
	g := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainBusinessOperations, Property: ids.New(), Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Contractor: ids.New(), Inspector: ids.New(), Version: 1, Scope: "Site materials and masonry", Currency: "NGN", Budget: 500000, State: "APPROVED", Expires: time.Now().UTC().Truncate(time.Microsecond).Add(24 * time.Hour)}
	g.Digest = g.ComputeDigest()
	p := domainkit.ProjectSchedule{Grant: g, Version: 2, Lines: items}
	p.Digest = p.ComputeDigest()
	var changed atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/internal/v1/professionals/project-contracts/"+g.Contract.String()+"/schedule" || r.Header.Get("Authorization") == "" {
			http.NotFound(w, r)
			return
		}
		live := p
		if changed.Load() {
			live.Version++
			live.Digest = live.ComputeDigest()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": live})
	}))
	t.Cleanup(provider.Close)
	t.Setenv("PROFESSIONAL_SERVICES_SERVICE_URL", provider.URL)
	return p, &changed
}

func TestProjectSupply(t *testing.T)             { exerciseSupplyProject(t, false) }
func TestProjectMaterialCompletion(t *testing.T) { exerciseSupplyProject(t, true) }
func exerciseSupplyProject(t *testing.T, complete bool) {
	item := domainkit.ProjectLine{ID: ids.New(), Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Kind: "MATERIAL", Unit: "BAG", Specification: "Sealed cement", Quantity: "1000", Ceiling: 100000}
	p, changed := projectFixture(t, item)
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		ctx := t.Context()
		expect := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
			}
			return r.Data()
		}
		const base = "/vendor-artisan/project-supply/"
		call := func(who ids.ID, method, tail string, b any) domaintest.Response {
			return k.ServiceAs(platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: who}, method, base+tail, ids.New().String(), b)
		}
		post := func(tail string, b any) domaintest.Response { return call(p.Grant.Contractor, "POST", tail, b) }
		now := time.Now().UTC()
		request := domainkit.ProjectRequest{Contract: p.Grant.Contract, Line: item.ID, Digest: p.Digest, Listings: []ids.ID{line.Product}, Deadline: now.Add(35 * time.Minute)}
		var second, sku ids.ID
		e := k.RT.Pool.QueryRow(ctx, "SELECT product_id,variant_id FROM vendor_product_skus WHERE variant_id<>$1", line.Variant).Scan(&second, &sku)
		if e != nil {
			t.Fatal(e)
		}
		request.Listings = append(request.Listings, second)
		expect(call(p.Grant.Inspector, "POST", "requests", request), 404)
		expect(k.Service(platform.MarketplaceService, ids.Nil, "POST", base+"requests", ids.New().String(), request), 403)
		id := expect(post("requests", request), 201)["id"].(string)
		expect(post("requests", request), 409)
		const invites = "/vendor/project-supply"
		path := invites + "/" + id
		bid := func(vendor, listing, variant ids.ID, quantity string, price int) (string, ids.ID) {
			t.Helper()
			var lot ids.ID
			if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM vendor_stock_lots WHERE sku_id=$1 AND batch='a'", variant).Scan(&lot); e != nil {
				t.Fatal(e)
			}
			if _, e := k.RT.Pool.Exec(ctx, `WITH stocked AS (UPDATE vendor_stock_lots SET on_hand=on_hand+999,version=version+1 WHERE id=$1 RETURNING id)
 INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id) SELECT $2,id,'RECEIVE',999,$3 FROM stocked`, lot, ids.New(), vendor); e != nil {
				t.Fatal(e)
			}
			b := map[string]any{"listing_id": listing, "listing_version": 1, "variant_id": variant, "lot_id": lot, "quantity": quantity, "amount_minor": price, "expires_at": now.Add(25 * time.Minute), "terms": "Same day site delivery"}
			return expect(k.Actor(vendor, "POST", path+"/bids", ids.New().String(), b), 201)["id"].(string), lot
		}
		first, lot := bid(owner, line.Product, line.Variant, "600", 60000)
		last, _ := bid(other, second, sku, "400", 40000)
		r := k.Actor(other, "GET", invites, "", nil)
		if !strings.Contains(string(r.Raw), last) || strings.Contains(string(r.Raw), first) || strings.Contains(string(r.Raw), "ceiling_minor") {
			t.Fatal(string(r.Raw))
		}
		award := map[string]any{"version": 1, "offer_id": first, "amount_minor": 60000}
		changed.Store(true)
		expect(post(id+"/awards", award), 409)
		changed.Store(false)
		order := expect(post(id+"/awards", award), 201)["id"].(string)
		expect(post(id+"/awards", award), 409)
		award["version"] = 2
		award["offer_id"] = last
		award["amount_minor"] = 40000
		undelivered := expect(post(id+"/awards", award), 201)["id"].(string)
		entry := map[string]any{"order_id": order, "version": 1, "reference": ids.New(), "action": "RECEIVE", "quantity": "500", "reason": "Sealed bags counted"}
		expect(post(id+"/receipts", entry), 409)
		send := map[string]any{"order_id": order, "version": 1}
		expect(k.Actor(other, "POST", path+"/dispatch", ids.New().String(), send), 404)
		expect(k.Actor(owner, "POST", path+"/dispatch", ids.New().String(), send), 200)
		entry["version"] = 2
		expect(post(id+"/receipts", entry), 200)
		entry["version"] = 3
		entry["quantity"] = "50"
		expect(post(id+"/receipts", entry), 409)
		entry["reference"] = ids.New()
		entry["quantity"] = "501"
		entry["action"] = "CONSUME"
		expect(post(id+"/usage", entry), 409)
		entry["quantity"] = "495"
		expect(post(id+"/usage", entry), 200)
		entry["version"] = 4
		entry["reference"] = ids.New()
		entry["quantity"] = "5"
		entry["action"] = "WASTE"
		expect(post(id+"/usage", entry), 200)
		read := expect(call(p.Grant.Contractor, "GET", id, nil), 200)
		if read["committed_minor"] != float64(100000) {
			t.Fatal(read)
		}
		proof := "contracts/" + p.Grant.Contract.String() + "/completion?digest=" + p.Digest
		expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
		if complete {
			send["order_id"] = undelivered
			expect(k.Actor(other, "POST", path+"/dispatch", ids.New().String(), send), 200)
			for _, line := range []struct {
				id      string
				version int
				qty     string
			}{{order, 5, "100"}, {undelivered, 2, "400"}} {
				entry["order_id"], entry["version"], entry["quantity"], entry["reference"], entry["action"] = line.id, line.version, line.qty, ids.New(), "RECEIVE"
				expect(post(id+"/receipts", entry), 200)
				entry["version"], entry["reference"], entry["action"] = line.version+1, ids.New(), "CONSUME"
				expect(post(id+"/usage", entry), 200)
			}
			changed.Store(true)
			expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
			changed.Store(false)
			result := expect(call(p.Grant.Inspector, "GET", proof, nil), 200)
			lineOutcome := result["lines"].([]any)[0].(map[string]any)
			if result["supply_total_minor"] != float64(100000) || lineOutcome["consumed"] != "995" || lineOutcome["waste"] != "5" || lineOutcome["received_orders"] != float64(2) {
				t.Fatal(result)
			}
			return
		}
		if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_stock_reservations SET expires_at=now()-interval '1 second' WHERE id=(SELECT reservation_id FROM project_supply_orders WHERE id=$1)", undelivered); e != nil {
			t.Fatal(e)
		}
		for range 2 {
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			read = expect(call(p.Grant.Contractor, "GET", id, nil), 200)
			if read["committed_minor"] != float64(60000) || read["version"] != float64(4) {
				t.Fatal(read)
			}
		}
		send["order_id"] = undelivered
		expect(k.Actor(other, "POST", path+"/dispatch", ids.New().String(), send), 404)
		if expect(k.Actor(owner, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil), 200)["balanced"] != true {
			t.Fatal("unbalanced")
		}
	})
}
