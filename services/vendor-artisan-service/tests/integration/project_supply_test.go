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
	return sponsoredProjectFixture(t, platform.DomainBusinessOperations, items...)
}
func sponsoredProjectFixture(t *testing.T, source platform.Domain, items ...domainkit.ProjectLine) (domainkit.ProjectSchedule, *atomic.Bool) {
	g := domainkit.ProjectGrant{ID: ids.New(), Source: source, Property: ids.New(), Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Contractor: ids.New(), Inspector: ids.New(), Version: 1, Scope: "Site materials and masonry", Currency: "NGN", Budget: 500000, State: "APPROVED", Expires: time.Now().UTC().Truncate(time.Microsecond).Add(24 * time.Hour)}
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

func TestProjectVariation(t *testing.T) {
	item := domainkit.ProjectLine{ID: ids.New(), Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Kind: "MATERIAL", Unit: "BAG", Specification: "Sealed cement", Quantity: "1000", Ceiling: 100000}
	p, changed := projectFixture(t, item)
	exerciseSupplierCatalogue(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		post := func(actor ids.ID, tail string, body any, want int) {
			t.Helper()
			r := k.ServiceAs(platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: actor}, "POST", "/vendor-artisan/project-supply/"+tail, ids.New().String(), body)
			if r.Status != want {
				t.Fatalf("%s wanted %d got %d %s", tail, want, r.Status, r.Raw)
			}
		}
		seal := domainkit.ProjectSeal{Contract: p.Grant.Contract, Digest: p.Digest, Revision: p.Version}
		post(p.Grant.Inspector, "seal", seal, 404)
		seal.Revision++
		post(p.Grant.Contractor, "seal", seal, 409)
		seal.Revision--
		post(p.Grant.Contractor, "seal", seal, 200)
		post(p.Grant.Contractor, "seal", seal, 200)
		req := domainkit.ProjectRequest{Contract: p.Grant.Contract, Line: item.ID, Digest: p.Digest, Listings: []ids.ID{line.Product}, Deadline: time.Now().UTC().Add(35 * time.Minute)}
		post(p.Grant.Contractor, "requests", req, 409)
		changed.Store(true)
		p.Version++
		req.Digest = p.ComputeDigest()
		post(p.Grant.Contractor, "requests", req, 201)
		seal.Revision, seal.Digest = p.Version, req.Digest
		post(p.Grant.Contractor, "seal", seal, 409)
	}, nil)
}
func TestProjectSupply(t *testing.T)             { exerciseSupplyProject(t, false) }
func TestProjectMaterialCompletion(t *testing.T) { exerciseSupplyProject(t, true) }
func exerciseSupplyProject(t *testing.T, complete bool, conflicts ...bool) {
	exerciseSponsoredSupply(t, platform.DomainBusinessOperations, complete, conflicts...)
}
func exerciseSponsoredSupply(t *testing.T, source platform.Domain, complete bool, conflicts ...bool) {
	item := domainkit.ProjectLine{ID: ids.New(), Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Kind: "MATERIAL", Unit: "BAG", Specification: "Sealed cement", Quantity: "1000", Ceiling: 100000, InvoiceRequired: complete}
	var furniture *extraSupplier
	lines := []domainkit.ProjectLine{item}
	if complete {
		furniture = &extraSupplier{Type: ids.MustParse("c0570dc0-aa38-5a05-88de-ed21cf3d4873"), Category: "vendor/furniture-home-accessories-interior-living/furniture", Unit: "PIECE", Title: "Living room display cabinet"}
		lines = append(lines, domainkit.ProjectLine{ID: ids.New(), Type: furniture.Type, Kind: "MATERIAL", Unit: furniture.Unit, Specification: furniture.Title, Quantity: "1", Ceiling: 100, InvoiceRequired: true})
	}
	p, changed := sponsoredProjectFixture(t, source, lines...)
	projectPayments := &projectFinance{t: t}
	var finance []http.Handler
	if complete {
		// Configure the payment client so that a missing integration cannot mask
		// an incorrectly authorized collection from a project purchase order.
		finance = append(finance, projectPayments)
	}
	exerciseSupplierCatalogue(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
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
		e := k.RT.Pool.QueryRow(ctx, "SELECT s.product_id,s.variant_id FROM vendor_product_skus s JOIN vendor_products p ON p.id=s.product_id WHERE s.variant_id<>$1 AND p.category_type_id=$2", line.Variant, item.Type).Scan(&second, &sku)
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
			var depot ids.ID
			var unit string
			if e := k.RT.Pool.QueryRow(ctx, "SELECT warehouse_id,unit FROM vendor_stock_lots WHERE sku_id=$1 AND batch='a'", variant).Scan(&depot, &unit); e != nil {
				t.Fatal(e)
			}
			received := expect(k.Actor(vendor, "POST", "/vendor/inventory/receive", ids.New().String(), map[string]any{"warehouse_id": depot, "sku_id": variant, "batch": "SITE", "qty": quantity, "unit": unit, "owner_ref": "VENDOR"}), 201)
			lot := ids.MustParse(received["lot_id"].(string))
			b := map[string]any{"listing_id": listing, "listing_version": 1, "variant_id": variant, "lot_id": lot, "quantity": quantity, "amount_minor": price, "expires_at": now.Add(25 * time.Minute), "terms": "Same day site delivery"}
			return expect(k.Actor(vendor, "POST", path+"/bids", ids.New().String(), b), 201)["id"].(string), lot
		}
		first, lot := bid(owner, line.Product, line.Variant, "600", 60000)
		last, _ := bid(other, second, sku, "400", 40000)
		if len(conflicts) > 0 && conflicts[0] {
			exerciseProjectConflicts(t, k, p, owner, other, id, first, last)
			return
		}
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
		progress := strings.Replace(proof, "/completion", "/progress", 1)
		expect(k.Service(platform.MarketplaceService, ids.Nil, "GET", base+progress, "", nil), 403)
		readProgress := func(want int) domaintest.Response {
			t.Helper()
			r := k.Service(platform.ProfessionalServicesService, ids.Nil, "GET", base+progress, "", nil)
			expect(r, want)
			for _, field := range []string{"seller", "customer", "amount_minor", "total_minor", "terms", "bid", "offer", "order_id", "booking_id", "price", "workspace_id", "invoice_id"} {
				if strings.Contains(string(r.Raw), field) {
					t.Fatal("progress disclosed private data", field)
				}
			}
			return r
		}
		readProgress(200)
		expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
		if complete {
			send["order_id"] = undelivered
			expect(k.Actor(other, "POST", path+"/dispatch", ids.New().String(), send), 200)
			issue := func(seller ids.ID, order string, version int, qty string, amount int) map[string]any {
				t.Helper()
				invoice := map[string]any{"order_id": order, "version": version, "reference": ids.New(), "quantity": qty, "amount_minor": amount + 1}
				submit := func(key string) domaintest.Response { return k.Actor(seller, "POST", path+"/invoices", key, invoice) }
				expect(submit(ids.New().String()), 404)
				invoice["amount_minor"] = amount
				key := ids.New().String()
				result := expect(submit(key), 201)
				if expect(submit(key), 201)["invoice_id"] != result["invoice_id"] {
					t.Fatal("invoice replay changed")
				}
				invoice["version"] = version + 1
				expect(submit(ids.New().String()), 409)
				return map[string]any{"invoice_id": result["invoice_id"], "order_id": order, "version": version + 1, "digest": result["digest"]}
			}
			firstInvoice := issue(owner, order, 5, "600", 60000)
			pendingPayable := projectPendingItem(t, k, p, order, firstInvoice["digest"].(string))
			match := id + "/match-invoice"
			expect(post(match, firstInvoice), 409)
			expect(call(p.Grant.Inspector, "POST", match, firstInvoice), 404)
			if strings.Contains(string(k.Actor(other, "GET", invites, "", nil).Raw), firstInvoice["invoice_id"].(string)) {
				t.Fatal("competing supplier invoice leaked")
			}

			for _, line := range []struct {
				id      string
				version int
				qty     string
			}{{order, 6, "100"}, {undelivered, 2, "400"}} {
				entry["order_id"], entry["version"], entry["quantity"], entry["reference"], entry["action"] = line.id, line.version, line.qty, ids.New(), "RECEIVE"
				expect(post(id+"/receipts", entry), 200)
				entry["version"], entry["reference"], entry["action"] = line.version+1, ids.New(), "CONSUME"
				expect(post(id+"/usage", entry), 200)
			}
			expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
			firstInvoice["version"] = 8
			secondInvoice := issue(other, undelivered, 4, "400", 40000)
			changed.Store(true)
			expect(post(match, firstInvoice), 409)
			changed.Store(false)
			mixed := map[string]any{"order_id": undelivered, "invoice_id": firstInvoice["invoice_id"], "digest": firstInvoice["digest"], "version": 5}
			expect(post(match, mixed), 404)
			expect(post(match, firstInvoice), 200)
			firstInvoice["version"] = 9
			expect(post(match, firstInvoice), 409)
			expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
			expect(post(match, secondInvoice), 200)
			// Both material awards are matched, but a separate approved furniture
			// line must be delivered and reconciled before the project can close.
			expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
			cabinet := p.Lines[1]
			request.Line = cabinet.ID
			expect(post("requests", request), 409)
			request.Listings = []ids.ID{furniture.Line.Product}
			furnitureID := expect(post("requests", request), 201)["id"].(string)
			path = invites + "/" + furnitureID
			cabinetOffer, _ := bid(furniture.Owner, furniture.Line.Product, furniture.Line.Variant, "1", 100)
			cabinetOrder := expect(post(furnitureID+"/awards", map[string]any{"version": 1, "offer_id": cabinetOffer, "amount_minor": 100}), 201)["id"].(string)
			send["order_id"] = cabinetOrder
			expect(k.Actor(owner, "POST", path+"/dispatch", ids.New().String(), send), 404)
			expect(k.Actor(furniture.Owner, "POST", path+"/dispatch", ids.New().String(), send), 200)
			receipt := map[string]any{"order_id": cabinetOrder, "version": 2, "reference": ids.New(), "quantity": "1", "action": "RECEIVE", "reason": "Cabinet inspected on delivery"}
			expect(post(furnitureID+"/receipts", receipt), 200)
			receipt["version"], receipt["reference"], receipt["action"], receipt["reason"] = 3, ids.New(), "CONSUME", "Installed at the property"
			expect(post(furnitureID+"/usage", receipt), 200)
			matched := issue(furniture.Owner, cabinetOrder, 4, "1", 100)
			expect(post(furnitureID+"/match-invoice", matched), 200)
			changed.Store(true)
			expect(call(p.Grant.Contractor, "GET", proof, nil), 409)
			changed.Store(false)
			changed.Store(true)
			readProgress(409)
			changed.Store(false)
			if r := readProgress(200); strings.Count(string(r.Raw), "DOCUMENTED") != len(p.Lines) {
				t.Fatal("missing documented progress", string(r.Raw))
			}
			result := expect(call(p.Grant.Inspector, "GET", proof, nil), 200)
			if len(result["lines"].([]any)) != 2 {
				t.Fatal("missing approved line")
			}
			cabinetOutcome := result["lines"].([]any)[1].(map[string]any)
			if cabinetOutcome["line_id"] != cabinet.ID.String() || cabinetOutcome["consumed"] != "1" || len(cabinetOutcome["invoice_matches"].([]any)) != 1 {
				t.Fatal(cabinetOutcome)
			}
			lineOutcome := result["lines"].([]any)[0].(map[string]any)
			if len(lineOutcome["invoice_matches"].([]any)) != 2 || result["supply_total_minor"] != float64(100100) || lineOutcome["consumed"] != "995" || lineOutcome["waste"] != "5" || lineOutcome["received_orders"] != float64(2) {
				t.Fatal(result)
			}
			t.Run("matched_split_invoice_earnings", func(t *testing.T) {
				projectAcceptedPayee(t, k, projectPayments, p, result, owner, pendingPayable, 3)
			})
			t.Run("matched_batches_cannot_issue_managed_payment_invoices", func(t *testing.T) {
				for _, batch := range []struct {
					seller     ids.ID
					order      string
					invoice    map[string]any
					qty, gross int
				}{{owner, order, firstInvoice, 600, 60000}, {other, undelivered, secondInvoice, 400, 40000}} {
					var current int64
					err := k.RT.Pool.QueryRow(ctx, `SELECT o.version
 FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id
 JOIN project_supply_requests r ON r.id=b.request_id
 JOIN project_supplier_invoices i ON i.order_id=o.id AND i.seller=b.seller
 JOIN project_invoice_matches m ON m.invoice_id=i.id AND m.principal=r.contractor
 WHERE r.contract_id=$1 AND r.grant_id=$2 AND r.digest=$3 AND r.line_id=$4 AND r.id=$5
 AND o.id=$6 AND i.id=$7 AND i.digest=$8 AND b.seller=$9 AND i.quantity=$10 AND i.amount=$11
 AND o.received=i.quantity AND b.qty=i.quantity AND b.amount=i.amount AND length(m.receipt_digest)=64`,
						p.Grant.Contract, p.Grant.ID, p.Digest, item.ID, id, batch.order, batch.invoice["invoice_id"], batch.invoice["digest"], batch.seller, batch.qty, batch.gross).Scan(&current)
					if err != nil {
						t.Fatalf("unmatched project batch: %v", err)
					}
					session := ids.New()
					if _, err = k.RT.Pool.Exec(ctx, `INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at)
 VALUES($1,$2,now(),now(),now()+interval '1 hour',now())`, session, batch.seller); err != nil {
						t.Fatal(err)
					}
					for _, ref := range []string{batch.order, batch.invoice["invoice_id"].(string)} {
						path := "/vendor/managed-supply/" + ref + "/invoice"
						denied := k.ActorSession(batch.seller, session, "POST", path, ids.New().String(), map[string]int64{"version": current})
						if denied.Status != 409 || !strings.Contains(string(denied.Raw), "SUPPLY_CHANGED") {
							t.Fatalf("project batch treated as accepted managed order: HTTP %d %s", denied.Status, denied.Raw)
						}
					}
				}
				var count int
				if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM managed_supply_invoices").Scan(&count); err != nil || count != 0 {
					t.Fatalf("unexpected managed payment invoice count %d: %v", count, err)
				}
			})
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
	}, furniture, finance...)
}
