package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestProcurement(t *testing.T)         { exerciseProcurement(t, "scheduled") }
func TestProcurementStock(t *testing.T)    { exerciseProcurement(t, "stock") }
func TestPrivateCustomerRFQ(t *testing.T)  { exerciseProcurement(t, "customer") }
func TestOwnerProcurement(t *testing.T)    { exerciseProcurement(t, "owner") }
func TestBusinessProcurement(t *testing.T) { exerciseProcurement(t, "business") }
func exerciseProcurement(t *testing.T, mode string) {
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var revoked atomic.Bool

	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := proofs[strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		data := map[string]any{"expires_at": time.Now().UTC().Add(time.Hour), "status": "VERIFIED"}
		for key, val := range p {
			data[key] = val
		}
		if revoked.Load() {
			data["status"] = "REVOKED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer verify.Close()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: verify.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer})
		if err != nil {
			t.Fatal(err)
		}
		return usecases.NewWithVerification(rt, client)
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	const category = "vendor/building-materials-construction-supplies/cement-concrete-aggregates"
	typ := ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf")
	policy := ids.New()
	exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["RFQ"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
	owners := map[ids.ID]ids.ID{}
	workspaces := map[ids.ID]string{}
	sessions := map[ids.ID]ids.ID{}
	depots := map[ids.ID]ids.ID{}
	seller := func(email string) domainkit.CommerceLine {
		owner := k.Account(email)
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
		session := ids.New()
		sessions[owner] = session
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
		legalType := "INDIVIDUAL"
		if email == "proc-a@example.test" {
			legalType = "BUSINESS"
		}
		draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": legalType, "roles": []string{"VENDOR"}})
		if draft.Status != 201 {
			t.Fatal(string(draft.Raw))
		}
		workspace, flow := draft.Data()["workspace_id"], draft.Data()["id"]
		legal, proof, role, c, v := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
		if legalType == "BUSINESS" {
			exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		} else {
			exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		}
		exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'VENDOR','ACTIVE')`, role, workspace)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'VENDOR',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '1 hour')`, c, legal, ids.New(), proof, v)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, category, c)
		proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
		proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": category}}
		product, sku, depot := ids.New(), ids.New(), ids.New()
		exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version) VALUES($1,$2,$3,'PUBLISHED',1) RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT id,1,1,'{}',$4,$5 FROM p`, product, workspace, typ, map[string]any{"title": "Bags", "warranty_terms": "Factory defects", "warranty_days": 30, "warranty_issuer": "Factory", "return_window_days": 14, "currency": "NGN", "attributes": map[string]any{"unit_of_sale": "BAG"}, "listing_modes": []string{"RFQ"}, "variants": []any{map[string]any{"id": sku, "price_minor": 100, "label": "A"}}}, owner)
		exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, product, policy, c, ids.New())
		exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'BAG',$3)`, workspace, product, sku)
		exec(`INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Depot','NG-LA','Site')`, depot, workspace)
		workspaces[sku] = workspace.(string)
		owners[sku] = owner
		depots[sku] = depot
		return domainkit.CommerceLine{Product: product, Revision: 1, Variant: sku, Unit: "BAG", Quantity: "3"}
	}
	a, b, c, outsider := seller("proc-a@example.test"), seller("proc-b@example.test"), seller("proc-c@example.test"), seller("outsider@example.test")
	const base = "/vendor/procurement/"
	post := func(sku ids.ID, path string, body any) domaintest.Response {
		return k.ActorSession(owners[sku], sessions[owners[sku]], "POST", base+path, ids.New().String(), body)
	}
	expect := func(r domaintest.Response, status int) map[string]any {
		t.Helper()
		if r.Status != status {
			t.Fatalf("expected %d, got %d: %s", status, r.Status, r.Raw)
		}
		return r.Data()
	}
	list := func(sku ids.ID, path string) domaintest.Response {
		t.Helper()
		r := k.Actor(owners[sku], "GET", base+path, "", nil)
		expect(r, 200)
		return r
	}
	type body = map[string]any
	now := time.Now().UTC()
	line := body{"type_id": typ, "specification": "Portland cement", "allowed_grades": []string{"42.5"}, "quantity": "7", "unit": "BAG", "due_at": now.AddDate(0, 0, 10)}
	tender := body{"workspace_id": workspaces[a.Variant], "warehouse_id": depots[a.Variant], "access": "LIMITED", "invite": []string{workspaces[b.Variant], workspaces[c.Variant]}, "budget_minor": 700, "currency": "NGN", "deadline": now.AddDate(0, 0, 1), "lines": []body{line}}
	expect(k.Actor(owners[a.Variant], "POST", base+"rfqs", ids.New().String(), tender), 403)
	request := expect(post(a.Variant, "rfqs", tender), 201)
	lineID := request["line_ids"].([]any)[0]
	path := "rfqs/" + request["id"].(string)
	if len(list(outsider.Variant, "rfqs").Items()) != 0 || len(list(b.Variant, "rfqs").Items()) != 1 || strings.Contains(string(list(b.Variant, "rfqs").Raw), "budget_minor") {
		t.Fatal("tender visibility")
	}
	offer := func(s domainkit.CommerceLine, price int, version int) body {
		terms := body{"quantity": "5", "unit_minor": price, "tax_per_unit_minor": 5, "shipping_per_unit_minor": 10, "brand": "Example", "grade": "42.5", "lead_days": 2, "warranty": "Manufacturer warranty", "terms": "Delivery to buyer warehouse", "expires_at": now.AddDate(0, 0, 2), "basis": "SCHEDULED_SUPPLY", "product_id": s.Product, "product_version": 1, "sku_id": s.Variant}
		return body{"seller_id": workspaces[s.Variant], "expected_version": version, "line_id": lineID, "offer": terms}
	}
	bid := func(s domainkit.CommerceLine, price int, v int) domaintest.Response {
		return post(s.Variant, path+"/bids", offer(s, price, v))
	}
	if mode == "customer" {
		const route = "/vendor-artisan/customer-rfqs"
		customer, other := ids.New(), ids.New()
		do := func(who ids.ID, method, endpoint, key string, in any) domaintest.Response {
			return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, method, route+endpoint, key, in)
		}
		input := domainkit.CustomerRFQ{Products: []domainkit.RFQProduct{{ID: c.Product, Version: 1}, {ID: b.Product, Version: 1}}, Budget: 700, Quantity: "7", Unit: "BAG", Region: "NG-LA", Deadline: now.Add(time.Hour), Due: now.Add(4 * 24 * time.Hour)}
		expect(k.Service(platform.BusinessOperationsService, ids.Nil, "POST", route, ids.New().String(), input), 403)
		input.Products[0].Version = 2
		expect(do(customer, "POST", "", ids.New().String(), input), 404)
		input.Products[0].Version = 1
		key := ids.New().String()
		received := expect(do(customer, "POST", "", key, input), 201)
		id := received["id"].(string)
		if received["digest"] != input.Digest(customer) || expect(do(customer, "POST", "", key, input), 201)["id"] != id {
			t.Fatal("request binding or replay")
		}
		if len(do(customer, "GET", "", "", nil).Items()) != 1 || len(do(other, "GET", "", "", nil).Items()) != 0 || len(do(customer, "GET", "?before="+id, "", nil).Items()) != 0 {
			t.Fatal("customer request history not isolated")
		}
		path = "rfqs/" + id
		sellerView := list(b.Variant, "rfqs")
		if strings.Contains(string(list(outsider.Variant, "rfqs").Raw), id) || strings.Contains(string(sellerView.Raw), c.Product.String()) || strings.Contains(string(sellerView.Raw), customer.String()) || !strings.Contains(string(sellerView.Raw), b.Product.String()) || strings.Contains(string(sellerView.Raw), "budget_minor") {
			t.Fatal("private invitation exposure")
		}
		for _, row := range sellerView.Items() {
			if row := row.(map[string]any); row["id"] == id {
				lineID = row["lines"].([]any)[0].(map[string]any)["id"]
			}
		}
		expect(do(other, "GET", "/"+id, "", nil), 404)
		for _, item := range []domainkit.CommerceLine{b, c} {
			stock := body{"warehouse_id": depots[item.Variant], "sku_id": item.Variant, "batch": "Buyer", "qty": "5", "unit": "BAG", "owner_ref": "VENDOR"}
			expect(k.ActorSession(owners[item.Variant], sessions[owners[item.Variant]], "POST", "/vendor/inventory/receive", ids.New().String(), stock), 201)
			entry := offer(item, 85, 0)
			entry["offer"].(body)["basis"] = "STOCK"
			expect(post(item.Variant, path+"/bids", entry), 201)
		}
		read := func(n int, state string) {
			t.Helper()
			r := do(customer, "GET", "/"+id, "", nil)
			v := expect(r, 200)
			if v["digest"] != input.Digest(customer) || v["state"] != state || len(v["offers"].([]any)) != n || strings.Contains(string(r.Raw), workspaces[b.Variant]) || strings.Contains(string(r.Raw), "seller_id") {
				t.Fatalf("offer readback: %s", r.Raw)
			}
		}
		read(2, "OPEN")
		// One remaining unit is not enough to quote a five-unit lot.
		exec("UPDATE vendor_stock_lots SET on_hand=1 WHERE sku_id=$1", b.Variant)
		read(1, "OPEN")
		cancel := body{"version": 1, "digest": input.Digest(customer)}
		expect(do(other, "POST", "/"+id+"/cancel", ids.New().String(), cancel), 409)
		cancel["version"] = 2
		expect(do(customer, "POST", "/"+id+"/cancel", ids.New().String(), cancel), 409)
		cancel["version"] = 1
		expect(do(customer, "POST", "/"+id+"/cancel", ids.New().String(), cancel), 200)
		read(0, "CANCELLED")
		return
	}
	if mode == "business" || mode == "owner" {
		source, prefix, authority := platform.BusinessOperationsService, domainkit.BusinessPrefix, k.Business
		if mode == "owner" {
			source, prefix, authority = platform.IndividualOwnerService, domainkit.OwnerPrefix, k.Owner
		}
		asSource := func(method, path string, data any, want int) map[string]any {
			t.Helper()
			return expect(k.Service(source, ids.ID{}, method, "/vendor-artisan/procurement"+path, ids.New().String(), data), want)
		}
		sellerB, err := ids.ParseV7(workspaces[b.Variant])
		if err != nil {
			t.Fatal(err)
		}
		sellerC, err := ids.ParseV7(workspaces[c.Variant])
		if err != nil {
			t.Fatal(err)
		}
		grant := domainkit.SupplyRFQ{ID: ids.New(), Organisation: ids.New(), Property: ids.New(), SourceVersion: 1, Budget: ids.New(), Line: 1, Approval: ids.New(), Region: "NG-LA", Ceiling: 700, Deadline: now.Add(15 * time.Minute), Sellers: []ids.ID{sellerB, sellerC}, Lines: []domainkit.SupplyRFQLine{{ID: ids.New(), Type: typ, Specification: "Approved Portland cement", Quantity: "7", Unit: "BAG", Grades: []string{"42.5"}, Due: now.Add(35 * time.Minute).Truncate(time.Microsecond)}}}
		principal := grant.Organisation
		selector := "organisation_id"
		if mode == "owner" {
			grant.Owner = &principal
			grant.Organisation = ids.Nil
			grant.Budget = ids.Nil
			grant.Line = 0
			selector = "owner_account_id"
		}
		grant.Digest = grant.ComputeDigest()
		var approval domainkit.ManagedGrant
		authority.Reply = func(call domaintest.Call) (int, any) {
			if call.Org != grant.Organisation {
				t.Error("wrong corporate delegation")
			}
			switch call.Path {
			case prefix + "/procurement/requests/" + grant.ID.String():
				return 200, grant
			case prefix + "/managed-supply/" + approval.Command.String():
				return 200, approval
			default:
				t.Error(call.Path)
				return 404, nil
			}
		}
		dispatch := domainkit.SupplyRFQDispatch{Request: grant.ID, Organisation: grant.Organisation, Owner: grant.Owner}
		canonical := grant.Digest
		grant.Digest = strings.Repeat("0", 64)
		asSource("POST", "/requests", dispatch, 409)
		grant.Digest = canonical
		asSource("POST", "/requests", dispatch, 201)
		asSource("POST", "/requests", dispatch, 409)
		lineID = grant.Lines[0].ID
		path = "rfqs/" + grant.ID.String()
		if strings.Contains(string(list(outsider.Variant, "rfqs").Raw), grant.ID.String()) || !strings.Contains(string(list(b.Variant, "rfqs").Raw), grant.ID.String()) {
			t.Fatal("corporate tender exposure")
		}
		for idx, s := range []domainkit.CommerceLine{b, c} {
			stock := map[string]any{"warehouse_id": depots[s.Variant], "sku_id": s.Variant, "batch": "Corporate", "qty": "5", "unit": "BAG", "owner_ref": "VENDOR"}
			expect(k.ActorSession(owners[s.Variant], sessions[owners[s.Variant]], "POST", "/vendor/inventory/receive", ids.New().String(), stock), 201)
			entry := offer(s, 85, 0)
			quoted := entry["offer"].(body)
			quoted["basis"] = "STOCK"
			quoted["lead_days"] = 0
			quoted["expires_at"] = now.Add(12 * time.Minute)
			if idx == 1 {
				quoted["quantity"] = "2"
			}
			expect(post(s.Variant, path+"/bids", entry), 201)
		}
		if len(list(b.Variant, path+"/bids").Items()) != 1 {
			t.Fatal("competitor terms exposed")
		}
		readPath := "/requests/" + grant.ID.String() + "?" + selector + "="
		if mode == "owner" {
			expect(k.Service(platform.BusinessOperationsService, ids.ID{}, "GET", "/vendor-artisan/procurement/requests/"+grant.ID.String()+"?organisation_id="+principal.String(), ids.New().String(), nil), 404)
		}
		asSource("GET", readPath+ids.New().String(), nil, 404)
		supplier := func() domainkit.SupplyRFQStatus {
			data := asSource("GET", readPath+principal.String(), nil, 200)
			raw, _ := json.Marshal(data)
			var result domainkit.SupplyRFQStatus
			if e := json.Unmarshal(raw, &result); e != nil {
				t.Fatal(e)
			}
			return result
		}
		for n := 0; n < 2; n++ {
			view := supplier()
			if len(view.Offers) != 2-n || view.Version != int64(1+n) {
				t.Fatalf("offers %+v", view)
			}
			v := view.Offers[0]
			gross, tax := int64(500), int64(25)
			if v.Quantity == "2" {
				gross, tax = 200, 10
			}
			approval = domainkit.ManagedGrant{Command: ids.New(), Property: grant.Property, Actor: ids.New(), Approval: ids.New(), Action: domainkit.ManagedPurchase, Digest: strings.Repeat("c", 64), Terms: domainkit.ManagedTerms{Listing: v.Product, Revision: v.Revision, SourceVersion: 1, Variant: &v.Variant, Quantity: v.Quantity, Unit: v.Unit, Amount: gross, Tax: tax, Currency: "NGN", Deadline: v.Due, RFQ: &v.Award}}
			approval.Assignment, approval.Manager = approval.Command, approval.Actor
			cmd := domainkit.ManagedDispatch{Organisation: &grant.Organisation, Command: approval.Command, Source: "BUSINESS"}
			if mode == "owner" {
				cmd.Organisation = nil
				cmd.Source = "OWNER"
				asSource("POST", "/awards", cmd, 409)
				approval.Actor, approval.Manager = principal, principal
			}
			approval.Terms.Amount++
			asSource("POST", "/awards", cmd, 409)
			approval.Terms.Amount--
			approval.Terms.RFQ.Version++
			asSource("POST", "/awards", cmd, 409)
			approval.Terms.RFQ.Version--
			accepted := asSource("POST", "/awards", cmd, 201)
			if accepted["state"] != "RESERVED" {
				t.Fatal("missing PO hold")
			}
			asSource("POST", "/awards", cmd, 409)
		}
		if v := supplier(); v.Committed != 700 || v.State != "AWARDED" || len(v.Offers) != 0 {
			t.Fatal(v)
		}
		var matched bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND sum(qty)=7 AND sum(amount_minor)=700 FROM vendor_business_awards`).Scan(&matched); err != nil || !matched {
			t.Fatal("split award mismatch", err)
		}
		return
	}
	if mode == "stock" {
		stockBid := func() body {
			v := offer(b, 85, 0)
			v["offer"].(body)["basis"] = "STOCK"
			return v
		}
		sell := func(url string, data any) domaintest.Response {
			return k.ActorSession(owners[b.Variant], sessions[owners[b.Variant]], "POST", url, ids.New().String(), data)
		}
		expect(post(b.Variant, path+"/bids", stockBid()), 409)
		stockIn := func(batch, qty string) {
			expect(sell("/vendor/inventory/receive", body{"warehouse_id": depots[b.Variant], "sku_id": b.Variant, "batch": batch, "qty": qty, "unit": "BAG", "owner_ref": "VENDOR"}), 201)
		}
		stockIn("warehouse-a", "5")
		type race struct {
			url    string
			bid    any
			result domaintest.Response
		}
		purchase := func(x race) domaintest.Response {
			return post(a.Variant, x.url+"/awards", body{"version": 1, "bid_id": x.bid, "bid_version": 1, "quantity": "5", "amount_minor": 500, "reason": "Approved exact stock supply"})
		}
		sellers := []race{}
		for range 2 {
			sellers = append(sellers, race{url: path, bid: expect(post(b.Variant, path+"/bids", stockBid()), 201)["id"]})
			request = expect(post(a.Variant, "rfqs", tender), 201)
			path = "rfqs/" + request["id"].(string)
			lineID = request["line_ids"].([]any)[0]
		}
		results := make(chan race, 2)
		for _, x := range sellers {
			go func() { x.result = purchase(x); results <- x }()
		}
		x, y := <-results, <-results
		if x.result.Status != 201 {
			x, y = y, x
		}
		winner := expect(x.result, 201)["id"].(string)
		expect(y.result, 409)
		var hold string
		if err := k.RT.Pool.QueryRow(ctx, "SELECT id FROM vendor_purchase_dispatches WHERE order_id=$1", winner).Scan(&hold); err != nil {
			t.Fatal(err)
		}
		expect(sell("/vendor/reservations/"+hold+"/release", nil), 404)
		cancel := body{"version": 1, "note": "Procurement needs changed"}
		expect(post(a.Variant, "purchase-orders/"+winner+"/cancel", cancel), 200)
		id := expect(purchase(y), 201)["id"].(string)
		po := "purchase-orders/" + id
		receive := func(v int, ref, qty, rej string) domaintest.Response {
			return post(a.Variant, po+"/receive", body{"version": v, "reference": ref, "quantity": qty, "rejected": rej, "note": "Warehouse inspection complete"})
		}
		expect(receive(1, "GR1", "5", "0"), 409)
		shipment := body{"version": 1, "reference": "SUPPLIER-DELIVERY-1"}
		expect(post(c.Variant, po+"/dispatch", shipment), 404)
		revoked.Store(true)
		expect(post(b.Variant, po+"/dispatch", shipment), 409)
		revoked.Store(false)
		expect(post(b.Variant, po+"/dispatch", shipment), 200)
		expect(post(b.Variant, po+"/dispatch", shipment), 409)
		cancel["version"] = 2
		expect(post(a.Variant, po+"/cancel", cancel), 409)
		expect(receive(2, "GR1", "3", "1"), 200)
		expect(receive(3, "GR2", "2", "0"), 409)
		expect(receive(3, "GR2", "1", "0"), 200)
		expect(post(a.Variant, po+"/return", body{"version": 4, "reference": "RETURN-1", "quantity": "1", "note": "Damaged packaging"}), 200)
		stockIn("warehouse-b", "2")
		shipment["version"] = 5
		expect(post(b.Variant, po+"/dispatch", shipment), 409)
		shipment["reference"] = "REPLACEMENTS"
		if replacement := expect(post(b.Variant, po+"/dispatch", shipment), 200); replacement["quantity"] != "2" {
			t.Fatalf("incorrect replacement %v", replacement)
		}
		expect(receive(6, "GR3", "2", "0"), 200)
		expect(post(a.Variant, po+"/match-invoice", body{"version": 7, "reference": "INV-STOCK", "quantity": "5", "amount_minor": 500}), 200)
		if n := len(list(a.Variant, "purchase-orders").Items()); n != 2 {
			t.Fatalf("purchase orders: %d", n)
		}
		var ok bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT (SELECT sum(on_hand) FROM vendor_stock_lots WHERE sku_id=$1)=0
 AND (SELECT sum(qty) FROM vendor_stock_movements WHERE purchase_dispatch_id IS NOT NULL AND action='HANDOVER')=7
 AND (SELECT count(*) FROM vendor_invoice_matches WHERE order_id=$2 AND qty=5 AND amount_minor=500)=1`, b.Variant, id).Scan(&ok); err != nil || !ok {
			t.Fatalf("stock and payable reconciliation %v %v", ok, err)
		}
		return
	}
	expect(bid(outsider, 85, 0), 404)
	first := expect(bid(b, 85, 0), 201)
	second := expect(bid(c, 90, 0), 201)
	expect(bid(c, 85, 0), 409)
	note := body{"bid_id": second["id"], "version": 1, "detail": "Please confirm freight."}
	expect(post(b.Variant, path+"/clarifications", note), 404)
	expect(post(a.Variant, path+"/clarifications", note), 200)
	expect(post(c.Variant, path+"/withdraw", note), 200)
	expect(bid(c, 85, 1), 201)
	if len(list(a.Variant, path+"/bids").Items()) != 2 || len(list(outsider.Variant, path+"/bids").Items()) != 0 || len(list(b.Variant, path+"/bids").Items()) != 1 || strings.Contains(string(list(b.Variant, path+"/bids").Raw), second["id"].(string)) {
		t.Fatal("competing bids visible")
	}
	award := func(bid any, rv, bv int, qty string, amount int) domaintest.Response {
		return post(a.Variant, path+"/awards", body{"version": rv, "bid_id": bid, "bid_version": bv, "quantity": qty, "amount_minor": amount, "reason": "Approved scheduled supply"})
	}
	if mode == "conflicts" {
		exerciseConflictProcurement(t, k, owners[a.Variant], owners[b.Variant], owners[c.Variant], first["id"].(string), second["id"].(string), award)
		return
	}
	expect(award(second["id"], 1, 1, "3", 315), 409)
	revoked.Store(true)
	expect(award(first["id"], 1, 1, "3", 300), 409)
	revoked.Store(false)
	results := make(chan domaintest.Response, 8)
	for range 8 {
		go func() { results <- award(first["id"], 1, 1, "3", 300) }()
	}
	var po string
	for range 8 {
		r := <-results
		if r.Status == 201 && po == "" {
			po = "purchase-orders/" + r.Data()["id"].(string)
		} else {
			expect(r, 409)
		}
	}
	if po == "" {
		t.Fatal("no winning order")
	}
	expect(award(second["id"], 2, 2, "5", 500), 409)
	expect(award(second["id"], 2, 2, "4", 410), 409)
	next := expect(award(second["id"], 2, 2, "4", 400), 201)
	if next["rfq_state"] != "AWARDED" {
		t.Fatal(next)
	}
	if len(list(a.Variant, "purchase-orders").Items()) != 2 || len(list(b.Variant, "purchase-orders").Items()) != 1 || len(list(outsider.Variant, "purchase-orders").Items()) != 0 {
		t.Fatal("order privacy")
	}
	receive := body{"version": 1, "reference": "GR01", "quantity": "2", "rejected": "1", "note": "Damaged bag"}
	expect(post(b.Variant, po+"/receive", receive), 404)
	key := ids.New().String()
	for range 2 {
		expect(k.ActorSession(owners[a.Variant], sessions[owners[a.Variant]], "POST", base+po+"/receive", key, receive), 200)
	}
	receive["version"] = 2
	receive["quantity"] = "1"
	receive["rejected"] = "0"
	expect(post(a.Variant, po+"/receive", receive), 409)
	expect(post(a.Variant, po+"/cancel", body{"version": 2, "note": "Changed requirements"}), 409)
	expect(post(a.Variant, po+"/return", body{"version": 2, "reference": "RT01", "quantity": "1", "note": "Wrong colour"}), 200)
	receive["version"] = 3
	receive["quantity"] = "2"
	receive["reference"] = "GR02"
	expect(post(a.Variant, po+"/receive", receive), 200)
	invoice := body{"version": 4, "reference": "INV-001", "quantity": "3", "amount_minor": 301}
	expect(post(a.Variant, po+"/match-invoice", invoice), 409)
	invoice["amount_minor"] = 300
	expect(post(a.Variant, po+"/match-invoice", invoice), 200)
	expect(post(a.Variant, po+"/match-invoice", invoice), 409)

	agreement := body{"order_id": next["id"], "order_version": 1, "terms": "Deliver across two phases", "schedule": []body{{"quantity": "2", "due_at": now.AddDate(0, 0, 4)}, {"quantity": "2", "due_at": now.AddDate(0, 0, 8)}}}
	propose := func() string {
		return "supply-agreements/" + expect(post(a.Variant, "supply-agreements", agreement), 201)["id"].(string) + "/decide"
	}
	decision := body{"decision": "AGREED", "reason": "Schedule confirmed"}
	firstProposal := propose()
	expect(post(b.Variant, firstProposal, decision), 404)
	expect(post(c.Variant, firstProposal, decision), 200)
	expect(post(c.Variant, firstProposal, decision), 404)
	expect(post(a.Variant, "supply-agreements", agreement), 409)
	agreement["order_version"] = 2
	secondProposal := propose()
	expect(post(c.Variant, secondProposal, decision), 200)
	if len(list(c.Variant, "supply-agreements").Items()) != 2 || len(list(b.Variant, "supply-agreements").Items()) != 0 || !strings.Contains(string(list(a.Variant, "supply-agreements").Raw), "SUPERSEDED") {
		t.Fatal("supply decision history")
	}
	clock := k.RT.Now
	k.RT.Now = func() time.Time { return now.AddDate(0, 0, 5) }
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	k.RT.Now = clock
	var overdue int
	if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM vendor_schedule_alerts x JOIN vendor_supply_agreements a ON a.id=x.agreement_id WHERE a.order_id=$1 AND a.state='AGREED' AND x.expected_qty=2 AND x.observed_qty=0`, next["id"]).Scan(&overdue); e != nil || overdue != 1 {
		t.Fatal("expected one due phase", overdue, e)
	}
	expect(post(a.Variant, "purchase-orders/"+next["id"].(string)+"/cancel", body{"version": 3, "note": "Changed requirements"}), 200)
	if len(list(a.Variant, "supplier-performance").Items()) != 2 || len(list(c.Variant, "supplier-performance").Items()) != 0 {
		t.Fatal("private supplier performance")
	}

	expect(post(a.Variant, path+"/cancel", body{"version": 4}), 200)

	workspace := workspaces[a.Variant]
	staff := k.Account("purchasing@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", staff)
	invite := expect(k.ActorSession(owners[a.Variant], sessions[owners[a.Variant]], "POST", "/workspaces/"+workspace+"/invitations", ids.New().String(), body{"email": "purchasing@example.test", "permissions": []string{"VENDOR_WAREHOUSE"}, "warehouse_id": depots[a.Variant]}), 201)
	expect(k.Actor(staff, "POST", "/invitations/"+invite["id"].(string)+"/accept", ids.New().String(), body{"version": 1}), 200)
	profile := body{"workspace_id": workspace, "label": "Direct Supplier", "reference": "SUPPLIER-A"}
	supplier := expect(post(a.Variant, "suppliers", profile), 201)
	expect(post(a.Variant, "suppliers", profile), 409)
	if len(list(c.Variant, "suppliers").Items()) != 0 || len(list(a.Variant, "suppliers").Items()) != 1 {
		t.Fatal("supplier privacy")
	}
	tender["access"] = "DIRECT"
	delete(tender, "invite")
	rule := ids.New()
	exec("INSERT INTO vendor_replenishment_rules(id,workspace_id,warehouse_id,sku_id,unit,threshold,target,version,changed_by) VALUES($1,$2,$3,$4,'BAG',1,10,1,$5)", rule, workspace, depots[a.Variant], a.Variant, owners[a.Variant])
	line["replenishment_id"] = rule
	line["replenishment_version"] = 1
	sp := "suppliers/" + supplier["id"].(string)
	priceInput := body{"type_id": typ, "unit": "BAG", "currency": "NGN", "unit_minor": 85, "terms": "Seasonal direct pricing", "brand": "Example", "grade": "42.5", "valid_until": now.AddDate(0, 0, 10), "expected_version": 0}
	crmPost := func(path string, data body) domaintest.Response {
		return k.ActorSession(owners[a.Variant], sessions[owners[a.Variant]], "POST", "/vendor/"+path, ids.New().String(), data)
	}
	approvedPrice := expect(crmPost(sp+"/prices", priceInput), 201)["id"]
	expect(crmPost(sp+"/prices", priceInput), 409)
	direct := func() any {
		t.Helper()
		request = expect(post(a.Variant, "rfqs", tender), 201)
		path = "rfqs/" + request["id"].(string)
		lineID = request["line_ids"].([]any)[0]
		if len(list(c.Variant, "rfqs").Items()) != 0 {
			t.Fatal("direct request visible")
		}
		proposal := offer(b, 85, 0)
		delete(proposal, "seller_id")
		terms := proposal["offer"].(body)
		delete(terms, "product_id")
		delete(terms, "sku_id")
		delete(terms, "product_version")
		terms["supplier_price_id"] = approvedPrice
		proposal["supplier_id"] = supplier["id"]
		proposal["rfq_id"] = request["id"]
		expect(post(a.Variant, "purchase-orders", proposal), 404)
		return expect(k.Actor(staff, "POST", base+"purchase-orders", ids.New().String(), proposal), 201)["id"]
	}
	bidID := direct()
	exec("UPDATE vendor_replenishment_rules SET version=2 WHERE id=$1", rule)
	expect(award(bidID, 1, 1, "5", 500), 409)
	expired := request["id"]
	exec("UPDATE vendor_rfqs SET created_at=now()-interval '2 days',deadline=now()-interval '1 day' WHERE id=$1", expired)
	line["replenishment_version"] = 2
	tender["budget_minor"] = 400
	bidID = direct()
	expect(award(bidID, 1, 1, "5", 500), 409)
	priceInput["expected_version"] = 1
	approvedPrice = expect(crmPost(sp+"/prices", priceInput), 201)["id"]
	expect(award(bidID, 1, 1, "4", 400), 409)
	bidID = direct()
	purchase := expect(award(bidID, 1, 1, "4", 400), 201)
	report := body{"order_id": purchase["id"], "order_version": 1, "detail": "Wrong delivery note"}
	dispute := expect(crmPost(sp+"/disputes", report), 200)
	expect(post(a.Variant, "purchase-orders/"+purchase["id"].(string)+"/cancel", body{"version": 2, "note": "Open dispute"}), 409)
	report["order_version"] = 2
	report["resolve_id"] = dispute["id"]
	report["detail"] = "Corrected note received"
	expect(crmPost(sp+"/disputes", report), 200)
	for _, view := range []string{"prices", "disputes", "performance"} {
		read := func(sku ids.ID) domaintest.Response {
			return k.Actor(owners[sku], "GET", "/vendor/"+sp+"/"+view, "", nil)
		}
		registered := read(a.Variant)
		expect(registered, 200)
		count := 1
		if view == "prices" {
			count = 2
			if len(registered.Items()) == 2 && (registered.Items()[0].(body)["current"] != true || registered.Items()[1].(body)["current"] != false) {
				t.Fatal("superseded supplier rate visible as current")
			}
		}
		if len(registered.Items()) != count || len(read(b.Variant).Items()) != 0 {
			t.Errorf("supplier scope: %s", view)
		}
	}
	exec("UPDATE vendor_purchase_orders SET due_at=now()-interval '1 hour' WHERE id=$1", purchase["id"])
	for range 2 {
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_rfqs WHERE id=$1 AND state='EXPIRED' AND version=2)
 AND EXISTS(SELECT FROM vendor_purchase_orders WHERE id=$2 AND version=4 AND overdue_at IS NOT NULL)
 AND (SELECT count(*) FROM vendor_invoice_matches)=1`, expired, purchase["id"]).Scan(&ok); err != nil || !ok {
		t.Fatalf("expiry and match: %v %v", ok, err)
	}
	// No supplier profile erasure while the original order is outstanding.
	expect(crmPost(sp+"/erase", body{"version": 1}), 409)
	replacement := direct()
	changed := expect(award(replacement, 1, 1, "4", 400), 201)
	orderPath := "purchase-orders/" + changed["id"].(string)
	change := body{"version": 1, "quantity": "3", "amount_minor": 300, "reason": "Reduce remaining demand"}
	expect(post(a.Variant, orderPath+"/changes", change), 404)
	staffPost := func(suffix string, payload body) domaintest.Response {
		return k.Actor(staff, "POST", base+orderPath+suffix, ids.New().String(), payload)
	}
	pending := expect(staffPost("/changes", change), 201)
	expect(staffPost("/changes", change), 409)
	changeDecision := body{"version": 1, "change_id": pending["change_id"], "quantity": "2", "amount_minor": 200, "approve": true, "reason": "Confirm exact reduction"}
	expect(staffPost("/changes/decide", changeDecision), 404)
	expect(post(a.Variant, orderPath+"/changes/decide", changeDecision), 409)
	changeDecision["quantity"] = "3"
	changeDecision["amount_minor"] = 300
	expect(post(a.Variant, orderPath+"/changes/decide", changeDecision), 200)
	expect(post(a.Variant, orderPath+"/changes/decide", changeDecision), 409)
	if e := k.RT.Pool.QueryRow(ctx, `SELECT r.committed=300 AND l.awarded=3 AND o.qty=3 AND o.amount_minor=300 AND o.version=2
 FROM vendor_rfqs r JOIN vendor_rfq_lines l ON l.rfq_id=r.id JOIN vendor_supplier_bids b ON b.line_id=l.id
 JOIN vendor_purchase_orders o ON o.bid_id=b.id WHERE o.id=$1`, changed["id"]).Scan(&ok); e != nil || !ok {
		t.Fatal("change did not reconcile", e)
	}
	reorder := body{"version": 2, "quantity": "3", "budget_minor": 350, "deadline": now.Add(time.Hour), "due_at": now.AddDate(0, 0, 4)}
	expect(post(a.Variant, orderPath+"/reorder", reorder), 409)
	invoicePath := orderPath + "/invoice-requests"
	instruction := body{"version": 2, "reference": "INV-REDUCED", "quantity": "3", "amount_minor": 301, "valid_until": time.Now().UTC().Add(time.Hour)}
	expect(post(a.Variant, invoicePath, instruction), 409)
	instruction["amount_minor"] = 300
	expect(staffPost("/invoice-requests", instruction), 404)
	queued := expect(post(a.Variant, invoicePath, instruction), 201)
	expect(post(a.Variant, invoicePath+"/cancel", body{"version": 3, "request_id": queued["request_id"]}), 200)
	instruction["version"] = 4
	expect(post(a.Variant, invoicePath, instruction), 201)
	expect(post(a.Variant, orderPath+"/receive", body{"version": 5, "reference": "GR-REDUCED", "quantity": "2", "rejected": "1", "note": "One torn bag"}), 200)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if e := k.RT.Pool.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM vendor_invoice_matches WHERE order_id=$1)", changed["id"]).Scan(&ok); e != nil || !ok {
		t.Fatal("partial receipt created a payable", e)
	}
	change["version"] = 6
	expect(staffPost("/changes", change), 409)
	expect(post(a.Variant, orderPath+"/receive", body{"version": 6, "reference": "GR-REPLACED", "quantity": "1", "rejected": "0", "note": "Accepted replacement"}), 200)
	expect(post(a.Variant, orderPath+"/match-invoice", body{"version": 7, "quantity": "3", "reference": "INV-REDUCED", "amount_minor": 300}), 409)
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if e := k.RT.Pool.QueryRow(ctx, `SELECT i.qty=3 AND i.amount_minor=300 AND o.state='MATCHED' AND o.version=8 AND
 (SELECT count(*) FROM vendor_invoice_requests WHERE order_id=i.order_id AND state='MATCHED')=1
 FROM vendor_invoice_matches i JOIN vendor_purchase_orders o ON o.id=i.order_id WHERE o.id=$1`, changed["id"]).Scan(&ok); e != nil || !ok {
		t.Fatal("invoice worker did not converge", e)
	}
	reorder["version"] = 8
	repeatRFQ := expect(post(a.Variant, orderPath+"/reorder", reorder), 201)
	expect(post(a.Variant, orderPath+"/reorder", reorder), 409)
	if e := k.RT.Pool.QueryRow(ctx, `SELECT r.committed=0 AND l.awarded=0 AND l.qty=3 AND o.supplier_id=$2 AND l.replenishment_version=2
 FROM vendor_rfqs r JOIN vendor_rfq_lines l ON l.rfq_id=r.id JOIN vendor_purchase_reorders o ON o.rfq_id=r.id WHERE r.id=$1`, repeatRFQ["id"], supplier["id"]).Scan(&ok); e != nil || !ok {
		t.Fatal("reorder issued unauthorized spend", e)
	}
	expect(list(a.Variant, "purchase-orders"), 200)
}
