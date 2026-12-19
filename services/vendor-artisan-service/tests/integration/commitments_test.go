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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestMultiSellerCommitments(t *testing.T) { exerciseCommerce(t, nil) }
func TestPromotionReservations(t *testing.T)  { exerciseCommerce(t, exercisePromotion) }
func TestPointOfSale(t *testing.T)            { exerciseCommerce(t, exercisePOS) }

type commerceScenario func(*testing.T, *domaintest.Kit, ids.ID, ids.ID, ids.ID, domainkit.CommerceLine)
type extraSupplier struct {
	Type                  ids.ID
	Category, Unit, Title string
	Owner                 ids.ID
	Line                  domainkit.CommerceLine
}

func exerciseCommerce(t *testing.T, run commerceScenario, finance ...http.Handler) {
	exerciseSupplierCatalogue(t, run, nil, finance...)
}
func exerciseSupplierCatalogue(t *testing.T, run commerceScenario, extra *extraSupplier, finance ...http.Handler) {
	exerciseCatalogue(t, run, extra, false, finance...)
}
func exerciseCatalogue(t *testing.T, run commerceScenario, extra *extraSupplier, servicing bool, finance ...http.Handler) {
	exerciseCataloguePath(t, run, extra, servicing, false, finance...)
}
func TestFreightSettlement(t *testing.T) { exerciseCataloguePath(t, nil, nil, false, true) }
func exerciseCataloguePath(t *testing.T, run commerceScenario, extra *extraSupplier, servicing, freight bool, finance ...http.Handler) {
	var contract *usecases.CarrierContract
	if freight {
		contract = &usecases.CarrierContract{Service: ids.New(), Agreement: ids.New(), Revision: 1, Tax: 12}
	}
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var revoked, pauseRead atomic.Bool
	const inFlight = 8
	const pauseLoad = 100
	reading, resume := make(chan struct{}, pauseLoad), make(chan struct{})
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if freight && r.URL.Path == "/internal/v1/financial-attestations" {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			body["state"] = "ATTESTED"
			body["expires_at"] = time.Now().UTC().Add(8 * 24 * time.Hour)
			body["attestation_id"] = ids.New()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
			return
		}
		if len(finance) > 0 && r.URL.Path == "/internal/v1/financial-attestations" {
			finance[0].ServeHTTP(w, r)
			return
		}
		p := proofs[strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		data := map[string]any{"expires_at": time.Now().UTC().Add(time.Hour), "status": "VERIFIED"}
		for key, val := range p {
			data[key] = val
		}
		if pauseRead.Load() {
			reading <- struct{}{}
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
		}
		if revoked.Load() {
			data["status"] = "REVOKED"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer verify.Close()
	if len(finance) > 0 {
		pay := httptest.NewServer(finance[0])
		defer pay.Close()
		t.Setenv("PAYMENT_SERVICE_URL", pay.URL)
		t.Setenv("VERIFICATION_SERVICE_URL", verify.URL)
	}
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: verify.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer})
		if err != nil {
			t.Fatal(err)
		}
		rt.Cfg.Loader = config.New()
		if len(finance) > 0 {
			return usecases.New(rt)
		}
		if run == nil {
			key := []byte(ids.New().String())
			return usecases.NewWithCarrier(rt, client, &testCarrier{t: t, contract: contract, key: key, quote: ids.New(), job: ids.New()}, key)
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
 VALUES($1,$2,1,1,now(),'{"retired":false,"aliases":["Grey binder"],"collections":["Foundation"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
	owners := map[ids.ID]ids.ID{}
	depots := map[ids.ID]ids.ID{}
	seller := func(email, category, unit, title string, typ, policy ids.ID) domainkit.CommerceLine {
		owner := k.Account(email)
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
		draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"VENDOR"}})
		if draft.Status != 201 {
			t.Fatal(string(draft.Raw))
		}
		workspace, flow := draft.Data()["workspace_id"], draft.Data()["id"]
		legal, proof, role, c, v := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
		exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
		exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'VENDOR','ACTIVE')`, role, workspace)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'VENDOR',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '1 hour')`, c, legal, ids.New(), proof, v)
		exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, category, c)
		proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
		proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": category}}
		product, sku, depot := ids.New(), ids.New(), ids.New()
		image := ids.New()
		exec(`INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose) VALUES ($1,$2,$3,'IMAGE')`, image, workspace, owner)
		exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version) VALUES($1,$2,$3,'PUBLISHED',1) RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT id,1,1,'{}',$4,$5 FROM p`, product, workspace, typ, map[string]any{"title": title, "media_ids": []ids.ID{image}, "warranty_terms": "Factory defects", "warranty_days": 30, "allow_warranty_handover": servicing, "allow_warranty_transfer": !servicing, "warranty_issuer": "Factory", "return_window_days": 14, "currency": "NGN", "attributes": map[string]any{"unit_of_sale": unit}, "listing_modes": []string{"READY_STOCK"}, "variants": []any{map[string]any{"id": sku, "price_minor": 100, "label": "A"}}}, owner)
		exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, product, policy, c, ids.New())
		exec(`INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,$4,$3)`, workspace, product, sku, unit)
		exec(`INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Depot','NG-LA','Site')`, depot, workspace)
		exec(`INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand,expires_at)
 VALUES($1,$2,$3,$4,'a',$8,'VENDOR',1,NULL),($5,$2,$3,$4,'b',$8,'VENDOR',2,NULL),
 ($6,$2,$3,$4,'c',$8,'CUSTOMER',100,NULL),($7,$2,$3,$4,'d',$8,'VENDOR',100,now()+interval '2 minutes')`, ids.New(), workspace, depot, sku, ids.New(), ids.New(), ids.New(), unit)
		for _, batch := range []string{"a", "b", "c", "d"} {
			exec(`INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id)
                SELECT $1,id,'RECEIVE',on_hand,$2 FROM vendor_stock_lots WHERE sku_id=$3 AND batch=$4`, ids.New(), owner, sku, batch)
		}
		owners[sku] = owner
		depots[sku] = depot
		return domainkit.CommerceLine{Product: product, Revision: 1, Variant: sku, Unit: unit, Quantity: "3"}
	}
	a, b := seller("merchant-a@example.test", category, "BAG", "Bags", typ, policy), seller("merchant-b@example.test", category, "BAG", "Bags", typ, policy)
	if extra != nil {
		approved := ids.New()
		exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["READY_STOCK"]}',repeat('c',64),$3,$4)`, approved, extra.Type, ids.New(), ids.New())
		extra.Line = seller("merchant-c@example.test", extra.Category, extra.Unit, extra.Title, extra.Type, approved)
		extra.Owner = owners[extra.Line.Variant]
	}
	if run != nil {
		run(t, k, owners[a.Variant], owners[b.Variant], depots[a.Variant], a)
		return
	}
	for _, filter := range []struct {
		q         string
		status, n int
	}{
		{"%7B%22unit_of_sale%22%3A%22BAG%22%7D", 200, 2},
		{"%7B%22unit_of_sale%22%3A%22KG%22%7D", 200, 0},
		{"%7B%22batch_ref%22%3A%22other%22%7D", 400, 0},
	} {
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/products?category_type_id="+typ.String()+"&attribute_filter="+filter.q, "", nil)
		if r.Status != filter.status || r.Status == 200 && len(r.Items()) != filter.n {
			t.Fatal("product attribute match", r.Status, string(r.Raw))
		}
	}
	const base = "/vendor-artisan/commerce/"
	call := func(buyer ids.ID, path string, body any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", base+path, ids.New().String(), body)
	}
	expect := func(r domaintest.Response, status int) {
		t.Helper()
		if r.Status != status {
			t.Fatalf("expected %d, got %d: %s", status, r.Status, r.Raw)
		}
	}
	quote := func(lines ...domainkit.CommerceLine) domainkit.CommerceHoldRequest {
		buyer, id := ids.New(), ids.New()
		r := call(buyer, "quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: id, Lines: lines, Currency: "NGN", Delivery: "UNSELECTED"})
		expect(r, 200)
		return domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: id, Quote: ids.MustParse(r.Data()["id"].(string)), Digest: r.Data()["digest"].(string)}
	}
	hold := func(q domainkit.CommerceHoldRequest) domaintest.Response { return call(q.Buyer, "commitments/hold", q) }
	cancel := func(q domainkit.CommerceHoldRequest) domaintest.Response {
		return call(q.Buyer, "commitments/cancel", q)
	}
	counts := func(active, opened, released, expired int) {
		t.Helper()
		var x, y, z, w int
		err := k.RT.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM vendor_stock_reservations WHERE state='HELD'),
   count(*) FILTER(WHERE action='HOLD'),count(*) FILTER(WHERE action='RELEASE'),count(*) FILTER(WHERE action='EXPIRE') FROM vendor_stock_movements`).Scan(&x, &y, &z, &w)
		if err != nil || x != active || y != opened || z != released || w != expired {
			t.Fatalf("active=%d opened=%d released=%d expired=%d err=%v", x, y, z, w, err)
		}
	}
	q := quote(a, b)
	expect(call(ids.New(), "commitments/hold", q), 404)
	bad := q
	bad.Digest = strings.Repeat("0", 64)
	expect(hold(bad), 404)
	revoked.Store(true)
	expect(hold(q), 409)
	revoked.Store(false)
	// Pause while a proof read is in flight, after the initial eligibility snapshot.
	contenders := []domainkit.CommerceHoldRequest{q}
	for len(contenders) < pauseLoad {
		contenders = append(contenders, quote(a, b))
	}
	pauseRead.Store(true)
	// Wait for eight proof reads before pausing. The rest can be
	// queued behind the caller's connection pool while authority changes.
	paused := make(chan domaintest.Response, pauseLoad)
	for _, req := range contenders {
		go func() { paused <- hold(req) }()
	}
	for range inFlight {
		select {
		case <-reading:
		case <-time.After(5 * time.Second):
			pauseRead.Store(false)
			close(resume)
			t.Fatal("missing proof check")
		}
	}
	exec("UPDATE provider_role_grants SET state='PAUSED' WHERE role='VENDOR'")
	pauseRead.Store(false)
	close(resume)
	for range pauseLoad {
		expect(<-paused, 409)
	}
	counts(0, 0, 0, 0)
	t.Logf("role pause blocked %d attempts (%d confirmed in flight) with no reservation or stock movement", pauseLoad, inFlight)
	exec("UPDATE provider_role_grants SET state='ACTIVE' WHERE role='VENDOR'")
	withdrawal := ids.New()
	exec(`INSERT INTO provider_privacy_requests(id,owner_id,workspace_id,role_id,role,action,digest,policy)
 SELECT $1,w.created_by,w.id,g.id,g.role,'WITHDRAW',repeat('c',64),'TEST' FROM vendor_products p JOIN provider_workspaces w ON w.id=p.workspace_id
 JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='VENDOR' WHERE p.id=$2`, withdrawal, b.Product)
	expect(hold(q), 409)
	counts(0, 0, 0, 0)
	exec("UPDATE provider_privacy_requests SET state='REJECTED',resolved_at=now(),next_check=NULL WHERE id=$1", withdrawal)
	exec("UPDATE vendor_products SET state='PAUSED' WHERE id=$1", b.Product)
	expect(hold(q), 409)
	exec("UPDATE vendor_products SET state='PUBLISHED' WHERE id=$1", b.Product)
	expect(k.Service(platform.AdminService, ids.Nil, "POST", base+"commitments/hold", ids.New().String(), q), 403)
	expect(cancel(q), 200)
	expect(hold(q), 409)
	expiredQuote := quote(a)
	exec("UPDATE vendor_commerce_quotes SET expires_at=now()-interval '1 second' WHERE id=$1", expiredQuote.Quote)
	expect(hold(expiredQuote), 409)
	foreign := ids.New()
	expect(call(foreign, "quotes", domainkit.QuoteRequest{Buyer: foreign, Checkout: ids.New(), Lines: []domainkit.CommerceLine{a}, Currency: "USD", Delivery: "UNSELECTED"}), 400)
	short := b
	short.Quantity = "4"
	expect(hold(quote(a, short)), 409)
	counts(0, 0, 0, 0)
	first, second := quote(a, b), quote(b, a)
	ch := make(chan domaintest.Response, 1)
	go func() { ch <- hold(first) }()
	r2, r1 := hold(second), <-ch
	if r1.Status != 200 {
		first = second
		r1, r2 = r2, r1
	}
	expect(r1, 200)
	expect(r2, 409)
	expect(hold(first), 200)
	counts(4, 4, 0, 0)
	var sellerID, reservationID, lotID ids.ID
	if err := k.RT.Pool.QueryRow(ctx, `SELECT w.created_by,r.id,l.id FROM vendor_stock_reservations r
        JOIN vendor_stock_lots l ON l.id=r.lot_id JOIN provider_workspaces w ON w.id=l.workspace_id
        WHERE r.state='HELD' AND l.sku_id=$1 LIMIT 1`, a.Variant).Scan(&sellerID, &reservationID, &lotID); err != nil {
		t.Fatal(err)
	}
	checkLedger := func() {
		t.Helper()
		report := k.Actor(sellerID, "GET", "/vendor/inventory/"+lotID.String()+"/reconciliation", "", nil)
		if report.Status != 200 || report.Data()["balanced"] != true {
			t.Fatalf("ledger: %s", report.Raw)
		}
	}
	checkLedger()
	var slots []ids.ID
	for _, sku := range []ids.ID{a.Variant, b.Variant} {
		data := map[string]any{"warehouse_id": depots[sku], "public_point": "Customer gate", "starts_at": time.Now().Add(time.Hour), "ends_at": time.Now().Add(2 * time.Hour), "capacity": 1}
		create := func(actor ids.ID) domaintest.Response {
			return k.Actor(actor, "POST", "/vendor/pickup-windows", ids.New().String(), data)
		}
		result := create(owners[sku])
		expect(result, 201)
		slots = append(slots, ids.MustParse(result.Data()["id"].(string)))
		expect(create(owners[sku]), 409)
		if sku == b.Variant {
			expect(create(sellerID), 404)
		}
	}
	pickup := func(actor ids.ID, windows ...ids.ID) domaintest.Response {
		return call(actor, "commitments/pickup", domainkit.PickupRequest{CommerceHoldRequest: first, Windows: windows})
	}
	expect(pickup(foreign, slots...), 404)
	expect(pickup(first.Buyer, slots[0]), 409)
	expect(pickup(first.Buyer, slots[0], slots[0]), 409)
	pickupResult := pickup(first.Buyer, slots...)
	expect(pickupResult, 200)
	if len(pickupResult.Data()["groups"].([]any)) != 2 || strings.Contains(string(pickupResult.Raw), "Site") || strings.Contains(string(pickupResult.Raw), "warehouse_id") {
		t.Fatal(string(pickupResult.Raw))
	}
	expect(pickup(first.Buyer, slots...), 200)
	closeWindow := func() domaintest.Response {
		return k.Actor(sellerID, "POST", "/vendor/pickup-windows/"+slots[0].String()+"/close", ids.New().String(), map[string]any{})
	}
	expect(closeWindow(), 409)
	requestOrders := domainkit.SellerOrderRequest{CommerceHoldRequest: first, Acceptance: ids.New(), Terms: strings.Repeat("c", 64), Expires: time.Now().Add(5 * time.Minute), Policy: ids.New(), Version: "fixture"}
	var snap domainkit.CommerceQuote
	if err := k.RT.Pool.QueryRow(ctx, "SELECT snapshot FROM vendor_commerce_quotes WHERE id=$1", first.Quote).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	for _, line := range snap.Lines {
		requestOrders.Lines = append(requestOrders.Lines, domainkit.CommerceAmount{Variant: line.Variant, Goods: line.Amount})
	}
	expect(call(foreign, "commitments/orders", requestOrders), 404)
	response := call(first.Buyer, "commitments/orders", requestOrders)
	expect(response, 200)
	orders := response.Data()["orders"].([]any)
	if len(orders) != 2 {
		t.Fatal("expected one order per seller")
	}
	expect(call(first.Buyer, "commitments/orders", requestOrders), 200)
	var sellerPath string
	for _, item := range orders {
		o := item.(map[string]any)
		if len(o["lines"].([]any)) != 1 || len(o["pickup"].([]any)) != 1 {
			t.Fatal("seller scope", o)
		}
		path := "/vendor/orders/" + o["id"].(string)
		view := k.Actor(sellerID, "GET", path, "", nil)
		if view.Status == 404 {
			continue
		}
		expect(view, 200)
		if sellerPath != "" || strings.Contains(string(view.Raw), first.Buyer.String()) {
			t.Fatal("other seller or customer identity disclosed")
		}
		sellerPath = path
	}
	if sellerPath == "" {
		t.Fatal("missing seller order")
	}
	decide := func(actor ids.ID) domaintest.Response {
		return k.Actor(actor, "POST", sellerPath+"/confirm", ids.New().String(), map[string]any{"version": 1})
	}
	expect(decide(owners[b.Variant]), 404)
	expect(decide(sellerID), 200)
	expect(decide(sellerID), 409)
	expect(k.Actor(sellerID, "POST", "/vendor/reservations/"+reservationID.String()+"/release", ids.New().String(), nil), 404)
	counts(4, 4, 0, 0)
	expect(cancel(first), 200)
	expect(cancel(first), 200)
	counts(0, 4, 4, 0)
	expect(closeWindow(), 200)
	if got := k.Actor(sellerID, "GET", sellerPath, "", nil); got.Status != 200 || got.Data()["state"] != "CANCELLED" {
		t.Fatal(string(got.Raw))
	}
	expect(pickup(first.Buyer, slots...), 404)
	q = quote(a)
	expect(hold(q), 200)
	unheld := quote(b)
	exec("UPDATE vendor_commerce_quotes SET expires_at=now()-interval '1 second' WHERE id IN ($1,$2)", q.Quote, unheld.Quote)
	exec("UPDATE vendor_stock_reservations SET expires_at=now()-interval '1 second' WHERE state='HELD'")
	for range 2 {
		if err = k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expect(cancel(q), 200)
	for id, wantLocked := range map[ids.ID]int{unheld.Quote: 0, q.Quote: 1} {
		var locked, expired int
		if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE payload->>'state'='LOCKED'),count(*) FILTER(WHERE payload->>'state'='EXPIRED')
         FROM outbox_events WHERE event_type='artisan.commerce_quote.updated.v1' AND aggregate_id=$1`, id).Scan(&locked, &expired); err != nil || locked != wantLocked || expired != 1 {
			t.Fatalf("quote events got %d locks and %d expiries: %v", locked, expired, err)
		}
	}
	expect(hold(unheld), 409)
	counts(0, 6, 4, 2)
	q = quote(a)
	exec(`INSERT INTO vendor_price_books(id,product_id,product_version,sku_id,version,currency,mode,tiers)
 VALUES($1,$2,1,$3,1,'NGN','ALL_UNITS','[{"unit_price_minor":101}]')`, ids.New(), a.Product, a.Variant)
	expect(hold(q), 409)
	counts(0, 6, 4, 2)

	// Each buyer reviews the price before any of the competing requests land.
	requests := make([]domainkit.CommerceHoldRequest, 100)
	for i := range requests {
		requests[i] = quote(a)
	}
	results := concurrentRequests(t, "stock", len(requests), func(i int) domaintest.Response { return hold(requests[i]) })
	winner := -1
	for i, r := range results {
		if r.Status == 200 && winner < 0 {
			winner = i
			continue
		}
		if r.Status != 409 || !strings.Contains(string(r.Raw), "INSUFFICIENT_STOCK") {
			t.Errorf("buyer %d: %s", i, r.Raw)
		}
	}
	if winner < 0 {
		t.Fatal("no buyer secured the available stock")
	}
	counts(2, 8, 4, 2)
	expect(cancel(requests[winner]), 200)
	// Two independent holds at the same origin compete for one place.
	single := b
	single.Quantity = "1"
	left, right := quote(single), quote(single)
	expect(hold(left), 200)
	expect(hold(right), 200)
	choose := func(q domainkit.CommerceHoldRequest) domaintest.Response {
		return call(q.Buyer, "commitments/pickup", domainkit.PickupRequest{CommerceHoldRequest: q, Windows: []ids.ID{slots[1]}})
	}
	go func() { ch <- choose(left) }()
	secondChoice, firstChoice := choose(right), <-ch
	if firstChoice.Status != 200 {
		left, right = right, left
		firstChoice, secondChoice = secondChoice, firstChoice
	}
	expect(firstChoice, 200)
	expect(secondChoice, 409)
	expect(cancel(left), 200)
	expect(choose(right), 200)
	expect(cancel(right), 200)
	counts(0, 10, 8, 2)
	checkLedger()
	var inconsistent bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(
        SELECT 1 FROM vendor_stock_reservations r JOIN vendor_stock_movements m ON m.reservation_id=r.id
        GROUP BY r.id HAVING sum(CASE WHEN m.action='HOLD' THEN m.qty ELSE -m.qty END)<>0
        OR bool_or(m.commerce_hold IS DISTINCT FROM r.commerce_hold OR m.lot_id<>r.lot_id))`).Scan(&inconsistent); err != nil || inconsistent {
		t.Fatalf("unbalanced reservations: %v", err)
	}
	var emitted, expired int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE payload->>'state'='EXPIRED') FROM outbox_events WHERE event_type='artisan.commerce_hold.updated.v1'`).Scan(&emitted, &expired); err != nil || emitted != 11 || expired != 1 {
		t.Fatalf("events %d, expired %d: %v", emitted, expired, err)
	}

	var remainingCoverage func()
	var previousPhoto *ids.ID
	// Use verified-payment state fixtures to isolate manifest and inspection checks.
	for i, outcome := range []string{"DAMAGED", "SHORTAGE", "ACCEPTED", "EXPIRY"} {
		if (servicing || freight) && outcome != "ACCEPTED" {
			continue
		}
		seller := owners[b.Variant]
		if outcome == "ACCEPTED" {
			// A sooner-expiring single-unit lot must be traceable from its
			// original receipt through a different, serialized replacement.
			expect(k.Actor(seller, "POST", "/vendor/inventory/receive", ids.New().String(), map[string]any{"warehouse_id": depots[b.Variant], "sku_id": b.Variant, "batch": "original", "serial": "KIT-100", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR", "unit_cost_minor": 70, "cost_currency": "NGN", "expires_at": time.Now().UTC().Add(24 * time.Hour)}), 201)
		}
		buy := quote(single)
		expect(hold(buy), 200)
		start := time.Now().Add(time.Duration(3+i*2) * time.Hour)
		slot := k.Actor(seller, "POST", "/vendor/pickup-windows", ids.New().String(), map[string]any{"warehouse_id": depots[b.Variant], "public_point": "Paid counter", "starts_at": start, "ends_at": start.Add(time.Hour), "capacity": 1})
		expect(slot, 201)
		window := ids.MustParse(slot.Data()["id"].(string))
		expect(call(buy.Buyer, "commitments/pickup", domainkit.PickupRequest{CommerceHoldRequest: buy, Windows: []ids.ID{window}}), 200)
		requestOrders.CommerceHoldRequest = buy
		requestOrders.Acceptance = ids.New()
		requestOrders.Lines = []domainkit.CommerceAmount{{Variant: b.Variant, Goods: 100}}
		resp := call(buy.Buyer, "commitments/orders", requestOrders)
		expect(resp, 200)
		o := resp.Data()["orders"].([]any)[0].(map[string]any)
		path := "/vendor/orders/" + o["id"].(string)
		exec("UPDATE vendor_checkout_holds SET state='PAID' WHERE quote_id=$1", buy.Quote)
		exec("UPDATE vendor_seller_orders SET state='PAID' WHERE id=$1", o["id"])
		var settle func()
		if freight {
			settle = freightProvider(t, k, proofs, contract, ids.MustParse(o["id"].(string)), seller, sellerID, verify.URL)
		}
		pick := map[string]any{"line_id": o["lines"].([]any)[0].(map[string]any)["id"], "window_id": window, "quantity": "1", "version": 1}
		post := func(path string, data any) domaintest.Response {
			return k.Actor(seller, "POST", path, ids.New().String(), data)
		}
		expect(k.Actor(sellerID, "POST", path+"/shipments", ids.New().String(), pick), 404)
		var picked domaintest.Response
		var picker, grant ids.ID
		if outcome == "DAMAGED" {
			picker = k.Account("warehouse.picker@example.test")
			grant = ids.New()
			exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", picker)
			exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,account_id,permissions,warehouse_id,state,notification_recipient,accepted_at)
            SELECT $1,w.workspace_id,$2,'warehouse.picker@example.test',$3,ARRAY['VENDOR_WAREHOUSE'],w.id,'ACTIVE',$4,now() FROM vendor_warehouses w WHERE w.id=$5`, grant, seller, picker, ids.New(), depots[b.Variant])
			payload := map[string]any{"order_id": o["id"], "line_id": pick["line_id"], "window_id": window, "quantity": "1", "version": 1}
			expect(k.Actor(sellerID, "POST", "/vendor/pick-lists", ids.New().String(), payload), 404)
			expect(k.Actor(picker, "POST", path+"/shipments", ids.New().String(), pick), 404)
			key := ids.New().String()
			picked = k.Actor(picker, "POST", "/vendor/pick-lists", key, payload)
			expect(picked, 200)
			replay := k.Actor(picker, "POST", "/vendor/pick-lists", key, payload)
			expect(replay, 200)
			if replay.Data()["shipment_id"] != picked.Data()["shipment_id"] {
				t.Fatal("pick replay created a second shipment")
			}
		} else {
			picked = post(path+"/shipments", pick)
		}
		expect(picked, 200)
		expect(post(path+"/shipments", pick), 409)
		shipment := picked.Data()["shipment_id"].(string)
		url := "/vendor/shipments/" + shipment
		expect(k.Actor(sellerID, "GET", url, "", nil), 404)
		slip := k.Actor(seller, "GET", url, "", nil)
		expect(slip, 200)
		if len(slip.Data()["lots"].([]any)) != 1 || strings.Contains(string(slip.Raw), buy.Buyer.String()) {
			t.Fatal(string(slip.Raw))
		}
		if outcome == "DAMAGED" {
			data := map[string]any{"shipment_id": shipment, "version": 2, "packages": 0}
			expect(k.Actor(picker, "POST", "/vendor/packings", ids.New().String(), data), 409)
			data["packages"] = 2
			exec("UPDATE provider_staff SET state='REVOKED',ended_at=now(),version=version+1 WHERE id=$1", grant)
			expect(k.Actor(picker, "POST", "/vendor/packings", ids.New().String(), data), 404)
			expect(post("/vendor/packings", data), 200)
			expect(post("/vendor/packings", data), 409)
		} else {
			expect(post(url+"/pack", map[string]int{"version": 2}), 200)
		}
		packed := k.Actor(seller, "GET", url, "", nil)
		expect(packed, 200)
		receipts := packed.Data()["handling"].([]any)
		if len(receipts) != 2 {
			t.Fatalf("handling records %d", len(receipts))
		}
		first, last := receipts[0].(map[string]any), receipts[1].(map[string]any)
		if first["operation"] != "PICKED" || last["operation"] != "PACKED" || len(first["lots"].([]any)) != 1 || last["handled_by"] != seller.String() {
			t.Fatal("incomplete shipment record")
		}
		if outcome == "DAMAGED" && (first["handled_by"] != picker.String() || last["packages"] != float64(2)) {
			t.Fatal("picker or package count missing")
		}
		if _, err := k.RT.Pool.Exec(ctx, "UPDATE vendor_shipment_handling SET packages=3 WHERE shipment_id=$1 AND operation='PACKED'", shipment); err == nil {
			t.Fatal("rewrote handling record")
		}
		code := strings.Repeat([]string{"f", "b", "c", "d"}[i], 16)
		proof := map[string]any{"version": 3, "code": code}
		expect(post(url+"/record-proof", proof), 409)
		if outcome == "EXPIRY" {
			checkExpiredDelivery(t, k, seller, buy, shipment, url, func(in domainkit.BuyerDelivery) domaintest.Response {
				return call(buy.Buyer, "commitments/delivery", in)
			})
			continue
		}
		exec("UPDATE vendor_pickup_windows SET starts_at=now()-interval '1 minute' WHERE id=$1", window)
		if i > 0 {
			mode := "KARRYAM"
			if i == 1 {
				mode = "VENDOR"
			}
			input := domainkit.BuyerDelivery{CommerceHoldRequest: buy, DeliverySelection: domainkit.DeliverySelection{Mode: mode, Destination: ids.New(), Shipment: ids.MustParse(shipment), Region: "NG-LA"}}
			if mode == "VENDOR" {
				// The default build explicitly rejects unsupported carrier
				// selection and leaves the paid shipment open for a fallback.
				without := *k
				without.Server = httptest.NewServer(k.RT.Handler(usecases.NewWithCarrier(k.RT, nil, nil, nil)))
				t.Cleanup(without.Server.Close)
				probe := input
				probe.Mode = "KARRYAM"
				expect(without.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buy.Buyer}, "POST", base+"commitments/delivery", ids.New().String(), probe), 503)
			}
			sellerSession, foreignSession := ids.New(), ids.New()
			instructions := func(who, session ids.ID) domaintest.Response {
				return k.ActorSession(who, session, "GET", url+"/delivery-instructions", "", nil)
			}
			if i == 1 {
				exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now()),($3,$4,now(),now(),now()+interval '1 hour',now())", sellerSession, seller, foreignSession, sellerID)
				// PostgreSQL stores microseconds. Use the same precision on both
				// sides so timestamp input rounding cannot differ from pgx encoding.
				now := time.Now().UTC().Truncate(time.Microsecond)
				input.Site = &domainkit.SiteDelivery{DeliveryAppointment: domainkit.DeliveryAppointment{Start: now.Add(-time.Second), End: now.Add(45 * time.Minute), Loading: "VENDOR", Unloading: "RECIPIENT", Payer: "VENDOR"}, Instructions: "Meet site foreman at loading ramp 6"}
				expect(call(buy.Buyer, "commitments/delivery", input), 400)
				input.Site.Consent = true
				input.Site.Payer = "RECIPIENT"
				expect(call(buy.Buyer, "commitments/delivery", input), 400)
				input.Site.Payer = "VENDOR"
				input.Site.End = now.Add(18 * time.Hour)
				expect(call(buy.Buyer, "commitments/delivery", input), 400)
				input.Site.End = now.Add(45 * time.Minute)
			}
			expect(call(foreign, "commitments/delivery", input), 404)
			delivery := call(buy.Buyer, "commitments/delivery", input)
			expect(delivery, 201)
			if i == 1 {
				if strings.Contains(string(delivery.Raw), input.Site.Instructions) || delivery.Data()["appointment"].(map[string]any)["unloading_by"] != "RECIPIENT" {
					t.Fatal("invalid confirmation", string(delivery.Raw))
				}
				expect(instructions(seller, sellerSession), 404)
			}
			expect(call(buy.Buyer, "commitments/delivery", input), 409)
			expect(post(url+"/record-proof", proof), 409)
			freight := map[string]any{"weight_grams": 50000, "length_mm": 400, "width_mm": 300, "height_mm": 100, "vehicle": "VAN", "handling": "Carry under cover", "restricted": true}
			if i == 1 {
				freight["fee_minor"] = 2500
			}
			expect(post(url+"/quote", freight), 409)
			freight["restricted"] = false
			expect(post(url+"/quote", freight), 200)
			advance := func(state string, version int) {
				exec("UPDATE vendor_transport_jobs SET next_attempt=now()")
				if err := k.App.Sweep(ctx); err != nil {
					t.Fatal(err)
				}
				slip := k.Actor(seller, "GET", url, "", nil)
				expect(slip, 200)
				data := slip.Data()["delivery"].(map[string]any)
				if data["state"] != state || data["version"] != float64(version) || slip.Data()["state"] != "PACKED" {
					t.Fatal(string(slip.Raw))
				}
			}
			version := 1
			if i == 2 {
				advance("QUOTING", 1)
				advance("QUOTING", 1)
				advance("QUOTED", 2)
				version = 2
			}
			book := map[string]int{"version": version, "fee_minor": 2100}
			expect(post(url+"/book", book), 409)
			book["fee_minor"] = 2500
			expect(post(url+"/book", book), 200)
			expect(post(url+"/record-proof", proof), 409)
			expect(post(url+"/cancel", map[string]int{"version": 3}), 409)
			if i == 2 {
				advance("BOOKED", 4)
				advance("DISPATCHED", 5)
				advance("DISPATCHED", 5)
				advance("DELIVERED", 6)
				if !servicing {
					checkDeliveryPayable(t, k, seller, sellerID, shipment, false)
				}
			} else {
				checkDeliveryAdvice(t, k, seller, depots[b.Variant], input.Destination)
				expect(k.Actor(seller, "GET", url+"/delivery-instructions", "", nil), 403)
				expect(instructions(sellerID, foreignSession), 404)
				note := instructions(seller, sellerSession)
				expect(note, 200)
				if note.Data()["instructions"] != input.Site.Instructions {
					t.Fatal("missing authorized instruction")
				}
				slip := k.Actor(seller, "GET", url, "", nil)
				if strings.Contains(string(slip.Raw), input.Site.Instructions) || !strings.Contains(string(slip.Raw), "unloading_by") {
					t.Fatal("incorrect manifest", string(slip.Raw))
				}
				var bound bool
				if err := k.RT.Pool.QueryRow(ctx, `SELECT NOT (terms::text LIKE '%loading ramp%') AND terms#>>'{appointment,fee_payer}'='VENDOR'
 AND terms#>>'{appointment,loading_by}'='VENDOR' AND (terms->>'end')::timestamptz=$2 FROM vendor_transport_jobs WHERE shipment_id=$1`, shipment, input.Site.End).Scan(&bound); err != nil || !bound {
					t.Fatal("unbound site terms", err)
				}
				expect(post(url+"/dispatch", map[string]int{"version": 2}), 200)
				expect(post(url+"/delivered", map[string]any{"version": 3, "proof_ref": ids.New()}), 200)
				expect(instructions(seller, sellerSession), 404)
				var purged bool
				if e := k.RT.Pool.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM vendor_delivery_instructions WHERE shipment_id=$1)", shipment).Scan(&purged); e != nil || !purged {
					t.Fatal("private instruction retained", e)
				}
			}
			status := k.Actor(seller, "GET", path, "", nil)
			expect(status, 200)
			if !strings.Contains(string(status.Raw), `"state":"DELIVERED"`) || strings.Contains(string(status.Raw), input.Destination.String()) || strings.Contains(string(status.Raw), `"proof_ref"`) {
				t.Fatal("missing shipment progress or private logistics reference exposed")
			}
			if _, err := k.RT.Pool.Exec(ctx, "UPDATE vendor_transport_jobs SET state='BOOKED',version=version+1 WHERE shipment_id=$1", shipment); err == nil {
				t.Fatal("terminal transport was reopened")
			}
		}
		if outcome == "DAMAGED" {
			proofPath := "/vendor/pickups/" + shipment + "/handover"
			expect(k.Actor(sellerID, "POST", proofPath, ids.New().String(), proof), 404)
			expect(post(proofPath, proof), 200)
			expect(post(proofPath, proof), 409)
			operations := k.Actor(seller, "GET", "/vendor/warehouses/"+depots[b.Variant].String()+"/operations", "", nil)
			expect(operations, 200)
			handling := operations.Data()["handling_last_720_hours"].(map[string]any)
			if operations.Data()["awaiting_collection"] != float64(1) || handling["picked"] != float64(1) || handling["packed"] != float64(1) || handling["packages"] != float64(2) || handling["mean_pack_seconds"] == nil {
				t.Fatal("missing handling measures")
			}
		} else {
			expect(post(url+"/record-proof", proof), 200)
		}
		report := domainkit.BuyerInspection{CommerceHoldRequest: buy, PickupInspection: domainkit.PickupInspection{Shipment: ids.MustParse(shipment), Code: code, Outcome: outcome}}
		photo, signature := ids.New(), ids.New()
		report.Photo = &photo
		expect(call(buy.Buyer, "commitments/inspection", report), 409)
		report.Signature, report.ConfirmSignature = &photo, true
		expect(call(buy.Buyer, "commitments/inspection", report), 409)
		report.Signature = &signature
		expect(call(foreign, "commitments/inspection", report), 404)
		if i == 0 {
			exec("UPDATE vendor_shipments SET proof_until=now()-interval '1 minute' WHERE id=$1", shipment)
			expect(call(buy.Buyer, "commitments/inspection", report), 409)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			proof["version"] = 5
			expect(post(url+"/record-proof", proof), 409)
			code = strings.Repeat("a", 16)
			proof["code"] = code
			report.Code = code
			expect(post(url+"/record-proof", proof), 200)
			permit := domainkit.PickupAuthorization{CommerceHoldRequest: buy, PickupAuthority: domainkit.PickupAuthority{Shipment: report.Shipment, Delegate: foreign}}
			expect(call(foreign, "commitments/delegate", permit), 404)
			grant := func() ids.ID {
				out := call(buy.Buyer, "commitments/delegate", permit)
				expect(out, 200)
				return ids.MustParse(out.Data()["id"].(string))
			}
			delegated := domainkit.DelegatedInspection{PickupInspection: report.PickupInspection, Permit: grant(), Delegate: foreign}
			expect(call(buy.Buyer, "commitments/delegate", permit), 409)
			permit.Revoke = &delegated.Permit
			expect(call(buy.Buyer, "commitments/delegate", permit), 200)
			expect(call(foreign, "commitments/delegate-inspection", delegated), 404)
			permit.Revoke = nil
			delegated.Permit = grant()
			expect(call(buy.Buyer, "commitments/delegate-inspection", delegated), 404)
			delegated.Code = strings.Repeat("3", 16)
			expect(call(foreign, "commitments/delegate-inspection", delegated), 409)
			delegated.Code = code
			result := call(foreign, "commitments/delegate-inspection", delegated)
			expect(result, 200)
			digest, _ := delegated.EvidenceDigest(foreign, delegated.Permit)
			if len(result.Data()) != 3 || result.Data()["state"] != outcome || result.Data()["evidence_digest"] != digest {
				t.Fatal("delegate response exposed order details")
			}
			expect(call(foreign, "commitments/delegate-inspection", delegated), 404)
		} else {
			if previousPhoto != nil {
				report.Signature = previousPhoto
				expect(call(buy.Buyer, "commitments/inspection", report), 409)
				report.Signature = &signature
			}
			direct := call(buy.Buyer, "commitments/inspection", report)
			expect(direct, 200)
			digest, _ := report.EvidenceDigest(buy.Buyer, buy.Checkout)
			if direct.Data()["evidence_digest"] != digest {
				t.Fatal("unbound proof")
			}
		}
		expect(call(buy.Buyer, "commitments/inspection", report), 404)
		previousPhoto = &photo
		order := k.Actor(seller, "GET", path, "", nil)
		if strings.Contains(string(order.Raw), photo.String()) || strings.Contains(string(order.Raw), signature.String()) || !strings.Contains(string(order.Raw), `"handover_evidence_recorded":true`) {
			t.Fatal("evidence disclosure or missing confirmation", string(order.Raw))
		}
		var bound bool
		recipient := buy.Buyer
		if i == 0 {
			recipient = foreign
		}
		if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT digest)=1 AND bool_and(recipient_ref=$2 AND (permit_id IS NOT NULL)=$3 AND outcome=$4)
 FROM vendor_inspection_media WHERE shipment_id=$1`, shipment, recipient, i == 0, outcome).Scan(&bound); e != nil || !bound {
			t.Fatal("invalid inspection evidence", e)
		}
		if outcome == "ACCEPTED" {
			if !servicing {
				checkDeliveryPayable(t, k, seller, sellerID, shipment, true)
				if freight {
					settle()
					return
				}
			}
			if order.Data()["state"] != "COLLECTED" {
				t.Fatal(string(order.Raw))
			}
			var lot ids.ID
			if e := k.RT.Pool.QueryRow(ctx, "SELECT lot_id FROM vendor_stock_movements WHERE shipment_id=$1 AND action='HANDOVER'", shipment).Scan(&lot); e != nil {
				t.Fatal(e)
			}
			ledger := k.Actor(seller, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil)
			if ledger.Data()["balanced"] != true {
				t.Fatal(string(ledger.Raw))
			}
			batch := slip.Data()["lots"].([]any)[0].(map[string]any)["batch"].(string)
			cert := order.Data()["shipments"].([]any)[0].(map[string]any)["warranty"].(map[string]any)
			wid := ids.MustParse(cert["id"].(string))
			if !servicing {
				step := ids.New()
				exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", step, seller)
				exerciseExtension(t, k, buy, seller, step, wid, sellerID, ids.New(), ids.New(), ids.ID{})
			}
			wc := domainkit.BuyerClaim{CommerceHoldRequest: buy, ClaimInput: domainkit.ClaimInput{Warranty: wid, Action: "submit", Batch: "unknown", Detail: "Bag tore along seam"}}
			submit := func() domaintest.Response { return call(buy.Buyer, "claims", wc) }
			expect(submit(), 409)
			wc.Batch = batch
			expect(submit(), 409)
			wc.Serial = "KIT-999"
			expect(submit(), 409)
			wc.Serial = "KIT-100"
			expect(call(foreign, "claims", wc), 404)
			opened := submit()
			expect(opened, 200)
			expect(submit(), 409)
			cid := ids.MustParse(opened.Data()["id"].(string))
			route := "/vendor/claims/" + cid.String() + "/"
			decision := map[string]any{"version": 1, "detail": "Looks like mishandling"}
			expect(k.Actor(sellerID, "POST", route+"inspect", ids.New().String(), decision), 404)
			checkProductReminder(t, k, cid, 1)
			expect(post(route+"inspect", decision), 200)
			expect(post(route+"inspect", decision), 409)
			decision["version"] = 2
			expect(post(route+"reject", decision), 200)
			wc.Claim = &cid
			wc.Version = 3
			wc.Action = "accept"
			expect(submit(), 409)
			wc.Action = "appeal"
			wc.Detail = "Unopened on arrival"
			expect(submit(), 200)
			checkProductReminder(t, k, cid, 4)
			decision["version"] = 4
			decision["detail"] = "Seam defect confirmed"
			expect(post(route+"inspect", decision), 200)
			decision["version"] = 5
			decision["remedy"] = "REPAIR"
			decision["detail"] = "Reseal at factory"
			expect(post(route+"resolve", decision), 200)
			wc.Version = 6
			wc.Action = "accept"
			wc.Detail = "Repair agreed"
			expect(submit(), 200)
			wc.Claim = nil
			wc.Action = "submit"
			wc.Version = 0
			wc.Detail = "Seam reopened after repair"
			repeat := submit()
			expect(repeat, 200)
			reopened := ids.MustParse(repeat.Data()["id"].(string))
			repeatedPath := "/vendor/claims/" + reopened.String() + "/"
			expect(post(repeatedPath+"inspect", map[string]any{"version": 1, "detail": "Recurring seam fault confirmed"}), 200)
			expect(post(repeatedPath+"resolve", map[string]any{"version": 2, "remedy": "REPAIR", "detail": "Replace seam stitching"}), 200)
			wc.Claim, wc.Version, wc.Action = &reopened, 3, "accept"
			expect(submit(), 200)
			wc.Claim, wc.Version, wc.Action = nil, 0, "submit"
			var workspace ids.ID
			if e := k.RT.Pool.QueryRow(ctx, "SELECT workspace_id FROM vendor_warehouses WHERE id=$1", depots[b.Variant]).Scan(&workspace); e != nil {
				t.Fatal(e)
			}
			stats := k.Actor(seller, "GET", "/vendor/analytics?workspace_id="+workspace.String()+"&warehouse_id="+depots[b.Variant].String(), "", nil)
			expect(stats, 200)
			q := stats.Data()["metrics"].(map[string]any)["quality"].(map[string]any)
			if q["recurrent_warranties"] != 1.0 || q["recurrent_product_reservations"] != 1.0 || q["accepted_claims"] != 2.0 || q["escalated_claims"] != 1.0 || q["awaiting_response"] != 0.0 || q["mean_seconds_to_first_inspection"] == nil {
				t.Fatal(q)
			}
			wc.Serial = "KIT-101"
			expect(submit(), 409)
			record := k.Actor(seller, "GET", path, "", nil)
			if !strings.Contains(string(record.Raw), "Unopened on arrival") || strings.Count(string(record.Raw), "escalated_at") < 2 {
				t.Fatal(string(record.Raw))
			}
			claim := domainkit.BuyerReturn{CommerceHoldRequest: buy, ReturnRequest: domainkit.ReturnRequest{Shipment: report.Shipment, Batch: "wrong", Quantity: "2", Reason: "DEFECTIVE"}}
			expect(call(buy.Buyer, "returns", claim), 404)
			if batch != "original" || slip.Data()["lots"].([]any)[0].(map[string]any)["serial"] != "KIT-100" || !strings.Contains(string(order.Raw), "KIT-100") || strings.Contains(string(order.Raw), "unit_cost_minor") {
				t.Fatal("missing serial or leaked unit cost")
			}
			claim.Batch = batch
			claim.Quantity = "1"
			expect(call(buy.Buyer, "returns", claim), 404)
			claim.Serial = "KIT-999"
			expect(call(buy.Buyer, "returns", claim), 404)
			claim.Serial = "KIT-100"
			claim.Quantity = "2"
			expect(call(buy.Buyer, "returns", claim), 409)
			claim.Quantity = "1"
			expect(call(foreign, "returns", claim), 404)
			go func() { ch <- call(buy.Buyer, "returns", claim) }()
			r1, r2 := call(buy.Buyer, "returns", claim), <-ch
			if r1.Status != 200 {
				r1, r2 = r2, r1
			}
			expect(r1, 200)
			expect(r2, 409)
			rma := "/vendor/returns/" + r1.Data()["id"].(string)
			expect(k.Actor(sellerID, "GET", rma, "", nil), 404)
			escalateReturn(t, k, seller, rma, r1.Data()["id"].(string))
			expect(post(rma+"/authorize", map[string]int{"version": 1}), 200)
			expect(post(rma+"/receive", map[string]any{"version": 2, "batch": "wrong", "quantity": "1"}), 409)
			expect(post(rma+"/receive", map[string]any{"version": 2, "batch": batch, "serial": "KIT-100", "quantity": "2"}), 409)
			expect(post(rma+"/receive", map[string]any{"version": 2, "batch": batch, "serial": "KIT-999", "quantity": "1"}), 409)
			expect(post(rma+"/receive", map[string]any{"version": 2, "batch": batch, "serial": "KIT-100", "quantity": "1"}), 200)
			inspection := map[string]any{"version": 3, "findings": "Packaging intact, unused", "disposition": "RESTOCK"}
			expect(post(rma+"/inspect", inspection), 200)
			expect(post(rma+"/inspect", inspection), 409)
			final := k.Actor(seller, "GET", rma, "", nil)
			expect(final, 200)
			if final.Data()["state"] != "INSPECTED" || len(final.Data()["history"].([]any)) != 4 || !strings.Contains(string(final.Raw), `"amount_minor":100`) {
				t.Fatal(string(final.Raw))
			}
			ledger = k.Actor(seller, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil)
			if ledger.Data()["balanced"] != true {
				t.Fatal(string(ledger.Raw))
			}
			var movements int
			if e := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM vendor_stock_movements WHERE return_id=$1", r1.Data()["id"]).Scan(&movements); e != nil || movements != 1 {
				t.Fatal("restock", movements, e)
			}
			replacementLot := k.Actor(seller, "POST", "/vendor/inventory/receive", ids.New().String(), map[string]any{"warehouse_id": depots[b.Variant], "sku_id": b.Variant, "batch": "fresh", "serial": "KIT-101", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR", "unit_cost_minor": 76, "cost_currency": "NGN"})
			expect(replacementLot, 201)
			newLot := ids.MustParse(replacementLot.Data()["lot_id"].(string))
			offer := map[string]any{"version": 4, "batch": batch, "code": "9876987698769876"}
			expect(post(rma+"/replace", offer), 409)
			offer["batch"] = "fresh"
			offer["serial"] = "KIT-100"
			expect(post(rma+"/replace", offer), 409)
			offer["serial"] = "KIT-101"
			offer["warranty_id"] = ids.New()
			expect(post(rma+"/replace", offer), 409)
			offer["warranty_id"] = wid
			expect(post(rma+"/replace", offer), 200)
			wc.Batch = "fresh"
			expect(submit(), 409)
			offer["version"] = 5
			expect(post(rma+"/replace", offer), 409)
			exchange := domainkit.BuyerReplacement{CommerceHoldRequest: buy, ReplacementInput: domainkit.ReplacementInput{Return: ids.MustParse(r1.Data()["id"].(string)), Version: 5, Batch: "fresh", Serial: "KIT-101", Code: "0000000000000000"}}
			expect(call(buy.Buyer, "replacements", exchange), 409)
			exchange.Code = offer["code"].(string)
			exchange.Serial = "KIT-100"
			expect(call(buy.Buyer, "replacements", exchange), 409)
			exchange.Serial = "KIT-101"
			expect(call(foreign, "replacements", exchange), 404)
			go func() { ch <- call(buy.Buyer, "replacements", exchange) }()
			x1, x2 := call(buy.Buyer, "replacements", exchange), <-ch
			if x1.Status != 200 {
				x1, x2 = x2, x1
			}
			expect(x1, 200)
			expect(x2, 409)
			after := k.Actor(seller, "GET", rma, "", nil).Data()
			fulfilled := after["replacement"].(map[string]any)
			if after["followup_due_at"] != nil || after["escalated_at"] != nil || after["history"].([]any)[0].(map[string]any)["escalated_at"] == nil || after["serial"] != "KIT-100" || after["unit_cost_minor"] != 70.0 || after["cost_currency"] != "NGN" || fulfilled["serial"] != "KIT-101" || fulfilled["unit_cost_minor"] != 76.0 || fulfilled["cost_currency"] != "NGN" || fulfilled["collected_at"] == nil {
				t.Fatal("incorrect return ledger", after)
			}
			if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_stock_lots SET serial='irrelevant' WHERE id=$1", lot); e == nil {
				t.Fatal("serial rewritten")
			}
			if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_stock_lots SET unit_cost_minor=0 WHERE id=$1", newLot); e == nil {
				t.Fatal("cost rewritten")
			}
			view := k.Actor(seller, "GET", path, "", nil)
			checkFulfilmentQueues(t, k, seller, sellerID, workspace, depots[b.Variant], o["id"].(string), shipment, r1.Data()["id"].(string))
			if !strings.Contains(string(view.Raw), "KIT-100") || !strings.Contains(string(view.Raw), "KIT-101") || strings.Contains(string(view.Raw), "unit_cost_minor") {
				t.Fatal("missing replacement or leaked cost", string(view.Raw))
			}
			expect(post(rma+"/request-refund", map[string]int{"version": 6, "amount_minor": 100}), 404)
			if servicing {
				exerciseServicing(t, k, verify.URL, &revoked, seller, sellerID, workspace, wid, buy, path)
				return
			}
			remainingCoverage = func() {
				t.Helper()
				// A withdrawn seller still has obligations from the original sale.
				exec("UPDATE provider_role_grants SET state='WITHDRAWN' WHERE role='VENDOR' AND workspace_id=(SELECT workspace_id FROM vendor_warehouses WHERE id=$1)", depots[b.Variant])
				var open bool
				if e := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_open_commitments WHERE kind='WARRANTY' AND resource_id=$1)
             AND NOT EXISTS(SELECT FROM provider_open_commitments WHERE kind='RETURN' AND resource_id=$2)`, wid, r1.Data()["id"]).Scan(&open); e != nil || !open {
					t.Fatal("exchange and warranty obligations conflated", e)
				}
				wc.Batch, wc.Serial = batch, "KIT-100"
				expect(submit(), 409)
				wc.Batch = "fresh"
				expect(submit(), 409)
				wc.Serial = "KIT-101"
				submitted := submit()
				expect(submitted, 200)
				expect(submit(), 409)
				replacementClaim := ids.MustParse(submitted.Data()["id"].(string))
				exec("UPDATE vendor_product_warranties SET starts_at=now()-interval '2 days',ends_at=now()-interval '1 day' WHERE id=$1", wid)
				if e := k.App.Sweep(ctx); e != nil {
					t.Fatal(e)
				}
				replacementPath := "/vendor/claims/" + replacementClaim.String() + "/"
				expect(post(replacementPath+"inspect", map[string]any{"version": 1, "detail": "Confirmed fault on replacement"}), 200)
				expect(post(replacementPath+"resolve", map[string]any{"version": 2, "remedy": "REPAIR", "detail": "Repair approved"}), 200)
				wc.Claim, wc.Version, wc.Action = &replacementClaim, 3, "accept"
				expect(submit(), 200)
				wc.Claim, wc.Version, wc.Action = nil, 0, "submit"
				expect(submit(), 409)
				metrics := k.Actor(seller, "GET", "/quality/metrics", "", nil)
				expect(metrics, 200)
				found := false
				for _, item := range metrics.Data()["items"].([]any) {
					row := item.(map[string]any)
					if row["workspace_id"] == workspace.String() && row["role"] == "VENDOR" {
						found = row["warranty_escalations"] == 2.0 && row["warranty"].(map[string]any)["recurrent"] == 1.0
					}
				}
				if !found {
					t.Fatal("missing seller escalation history", metrics.Data())
				}
				rec := k.Actor(seller, "GET", path, "", nil)
				expect(rec, 200)
				if !strings.Contains(string(rec.Raw), "EXPIRED") || !strings.Contains(string(rec.Raw), "Confirmed fault on replacement") {
					t.Fatal(string(rec.Raw))
				}
			}
			ledger = k.Actor(seller, "GET", "/vendor/inventory/"+newLot.String()+"/reconciliation", "", nil)
			if ledger.Data()["balanced"] != true || ledger.Data()["on_hand"] != "0.000000" {
				t.Fatal(string(ledger.Raw))
			}

			continue
		}
		if order.Data()["state"] != "EXCEPTION" || strings.Contains(string(order.Raw), code) {
			t.Fatal(string(order.Raw))
		}
		var untouched bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM vendor_stock_movements WHERE shipment_id=$1) AND EXISTS(SELECT FROM vendor_manifest_lots m JOIN vendor_stock_reservations r ON r.id=m.reservation_id WHERE shipment_id=$1 AND r.state='HELD')`, shipment).Scan(&untouched); e != nil || !untouched {
			t.Fatal("exception moved stock", e)
		}
		exec("UPDATE vendor_pickup_windows SET starts_at=$1 WHERE id=$2", start, window)
	}
	retired := quote(a)
	var snapshot string
	readSnapshot := func() string {
		var v string
		if err := k.RT.Pool.QueryRow(ctx, `SELECT jsonb_agg(snapshot ORDER BY id)::text FROM vendor_order_lines`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	snapshot = readSnapshot()
	rule := domainkit.ProviderPolicy{TypeID: typ, Role: "VENDOR", SchemaVersion: 1, Version: 2, Retired: true, EffectiveAt: time.Now().UTC()}
	digest, e := rule.Digest()
	if e != nil {
		t.Fatal(e)
	}
	cmd := domainkit.ProviderPolicyCommand{ID: ids.New(), Policy: rule, Digest: digest, Maker: ids.New(), Checker: ids.New()}
	expect(k.Service(platform.AdminService, ids.Nil, "POST", "/vendor-artisan/taxonomy/commands", ids.New().String(), cmd), 200)
	expect(hold(retired), 409)
	if readSnapshot() != snapshot {
		t.Fatal("retirement rewrote order history")
	}
	remainingCoverage()
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	var unresolved bool
	if e := k.RT.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_products WHERE category_type_id=$1 AND state IN ('PUBLISHED','UNDER_REVIEW'))", typ).Scan(&unresolved); e != nil || unresolved || readSnapshot() != snapshot {
		t.Fatal("obsolete product review or order history drift", e)
	}
}

func exercisePromotion(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
	ctx := t.Context()
	session := ids.New()
	if _, err := k.RT.Pool.Exec(ctx, "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner); err != nil {
		t.Fatal(err)
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	const path = "/vendor/promotions"
	call := func(buyer ids.ID, action string, b any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/commerce/"+action, ids.New().String(), b)
	}
	line.Quantity = "1"
	promo := map[string]any{"variant_id": line.Variant, "product_version": 1, "code": "OFF20", "minimum_minor": 100, "discount_minor": 20, "budget_minor": 20, "max_uses": 4, "per_buyer": 1, "starts_at": time.Now().UTC().Add(-time.Hour), "ends_at": time.Now().UTC().Add(time.Hour)}
	expect(k.Actor(owner, "POST", path, ids.New().String(), promo), 403)
	campaign := expect(k.ActorSession(owner, session, "POST", path, ids.New().String(), promo), 201)["id"].(string)
	quote := func(buyer ids.ID, l domainkit.CommerceLine) domaintest.Response {
		return call(buyer, "quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: ids.New(), Currency: "NGN", Delivery: "UNSELECTED", Lines: []domainkit.CommerceLine{l}, Coupons: map[string]string{l.Variant.String(): "off20"}})
	}
	issue := map[string]any{"promotion_id": campaign, "code": "TEAM20"}
	expect(k.Actor(owner, "POST", "/vendor/coupons", ids.New().String(), issue), 403)
	issueCode := func() domaintest.Response {
		return k.ActorSession(owner, session, "POST", "/vendor/coupons", ids.New().String(), issue)
	}
	codeID := expect(issueCode(), 201)["id"].(string)
	issue["code"] = "team20"
	expect(issueCode(), 409)
	private := k.Actor(owner, "GET", "/vendor/coupons", "", nil)
	if len(private.Items()) != 2 || strings.Contains(strings.ToUpper(string(private.Raw)), "TEAM20") || strings.Contains(string(private.Raw), "digest") || len(k.Actor(other, "GET", "/vendor/coupons", "", nil).Items()) != 0 {
		t.Fatal("coupon scope")
	}
	aliasBuyer := ids.New()
	aliasQuote := func() domaintest.Response {
		return call(aliasBuyer, "quotes", domainkit.QuoteRequest{Buyer: aliasBuyer, Checkout: ids.New(), Currency: "NGN", Delivery: "UNSELECTED", Lines: []domainkit.CommerceLine{line}, Coupons: map[string]string{line.Variant.String(): "team20"}})
	}
	details := expect(aliasQuote(), 200)
	staleCoupon := domainkit.CommerceHoldRequest{Buyer: aliasBuyer, Quote: ids.MustParse(details["id"].(string)), Checkout: ids.MustParse(details["checkout_ref"].(string)), Digest: details["digest"].(string)}
	expect(k.ActorSession(owner, session, "POST", "/vendor/coupons/"+codeID+"/retire", ids.New().String(), nil), 200)
	expect(aliasQuote(), 409)
	expect(call(aliasBuyer, "commitments/hold", staleCoupon), 409)
	issue["code"] = "BRANCH20"
	expect(issueCode(), 201)
	forged := line
	forged.RequestedUnit = "M3"
	forged.RequestedQuantity = "1"
	expect(quote(ids.New(), forged), 409)
	var offers []domainkit.CommerceHoldRequest
	for index := range 8 {
		buyer := ids.New()
		var r domaintest.Response
		if index%2 == 0 {
			r = call(buyer, "quotes", domainkit.QuoteRequest{Buyer: buyer, Checkout: ids.New(), Currency: "NGN", Delivery: "UNSELECTED", Lines: []domainkit.CommerceLine{line}, Coupons: map[string]string{line.Variant.String(): "BRANCH20"}})
		} else {
			r = quote(buyer, line)
		}
		data := expect(r, 200)
		if data["subtotal_minor"] != float64(80) || strings.Contains(string(r.Raw), "off20") {
			t.Fatal(string(r.Raw))
		}
		offers = append(offers, domainkit.CommerceHoldRequest{Buyer: buyer, Quote: ids.MustParse(data["id"].(string)), Checkout: ids.MustParse(data["checkout_ref"].(string)), Digest: data["digest"].(string)})
	}
	type result struct {
		idx int
		r   domaintest.Response
	}
	answers := make(chan result, len(offers))
	for i, q := range offers {
		go func() { answers <- result{i, call(q.Buyer, "commitments/hold", q)} }()
	}
	winner, loser := -1, -1
	for range offers {
		x := <-answers
		if x.r.Status == 200 {
			if winner != -1 {
				t.Fatal("exceeded budget")
			}
			winner = x.idx
		} else {
			expect(x.r, 409)
			loser = x.idx
		}
	}
	if winner < 0 || loser < 0 {
		t.Fatal("expected exactly one discount")
	}
	use := func() any { return k.Actor(owner, "GET", path, "", nil).Items()[0].(map[string]any)["committed_minor"] }
	if use() != float64(20) || len(k.Actor(other, "GET", path, "", nil).Items()) != 0 {
		t.Fatal("budget scope")
	}
	expect(call(offers[winner].Buyer, "commitments/cancel", offers[winner]), 200)
	if use() != float64(0) {
		t.Fatal("budget not released")
	}
	expect(call(offers[loser].Buyer, "commitments/hold", offers[loser]), 200)
	expect(k.ActorSession(owner, session, "POST", path+"/"+campaign+"/withdraw", ids.New().String(), nil), 200)
	expect(quote(ids.New(), line), 409)
	if use() != float64(20) {
		t.Fatal("withdrawing code altered held commitment")
	}
}
