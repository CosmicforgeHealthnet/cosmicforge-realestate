package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestVendorProductDraftHistoryAndSKUOwnership(t *testing.T) {
	var revoked atomic.Bool
	policy := ids.New()
	effective := time.Now().UTC().Add(-time.Hour)
	pay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method != "POST" || r.URL.Path != "/internal/v1/financial-policies/resolve" || r.Header.Get("Authorization") == "" || json.NewDecoder(r.Body).Decode(&body) != nil || body["policy_key"] != "VENDOR_GOODS" || body["product"] != "GOODS" || body["contract_type"] != "READY_STOCK" || body["currency"] != "NGN" || body["jurisdiction"] != "NG" {
			t.Error("unexpected Payment request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if revoked.Load() {
			w.WriteHeader(403)
			return
		}
		approvedPreviewTerms(body, policy, effective, map[string]int{"GOODS": 100})
		_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
	}))
	defer pay.Close()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.FromMap(map[string]string{"PAYMENT_SERVICE_URL": pay.URL})
		return usecases.New(rt)
	})
	account := k.Account("vendor-drafts@example.test")
	other := k.Account("other-drafts@example.test")
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE domain_accounts SET email_verified_at=now(),roles='{}' WHERE id=$1`, account); err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		result := k.Actor(account, method, path, ids.New().String(), body)
		if result.Status != status {
			t.Fatalf("%s %s got %d: %s", method, path, result.Status, result.Raw)
		}
		if status >= 400 {
			return nil
		}
		return result.Data()
	}
	draft := request("POST", "/onboarding", map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"VENDOR"}}, 201)
	flow := "/onboarding/" + draft["id"].(string)
	workspace := draft["workspace_id"].(string)
	const category = "vendor/building-materials-construction-supplies/cement-concrete-aggregates"
	const cement = "0b274e69-abc0-55ce-bb9f-bb9fee0863bf"
	const products = "/vendor/products"
	schema := request("GET", "/categories/"+cement+"/schema?version=1", nil, 200)
	if schema["level"] != "PRODUCT_TYPE" {
		t.Fatalf("schema: %v", schema)
	}
	request("GET", "/categories/"+cement+"/schema?role=ARTISAN", nil, 404)
	request("GET", "/categories/"+cement+"/schema?version=2", nil, 409)
	attributes := map[string]any{"brand": "Test Cement", "unit_of_sale": "BAG", "condition": "NEW", "grade": "42.5", "bag_weight_kg": 50}
	body := map[string]any{"workspace_id": workspace, "category_type_id": cement, "schema_version": 1,
		"title": "Portland cement", "currency": "NGN", "listing_modes": []string{"READY_STOCK"}, "attributes": attributes,
		"variants": []map[string]any{{"sku": "cement-50", "label": "50 kg bag", "price_minor": 850000}}}
	request("POST", products, body, 403)
	request("PUT", flow+"/role-details/VENDOR", map[string]any{"expected_version": 1, "details": map[string]any{
		"categories": []string{category}, "merchant_models": []string{"RETAIL"}}}, 200)
	request("POST", flow+"/submit", nil, 202)
	role := request("GET", "/capabilities?workspace_id="+workspace, nil, 200)["items"].([]any)[0].(map[string]any)
	expand := "/roles/" + role["role_id"].(string) + "/categories"
	input := map[string]any{"version": role["version"], "categories": []string{category}}
	request("POST", expand, input, 400)
	input["categories"] = []string{"artisan/building-construction-trades/masonry-bricklaying"}
	request("POST", expand, input, 400)
	input["categories"] = []string{"vendor/building-materials-construction-supplies/blocks-bricks-masonry"}
	if result := k.Actor(other, "POST", expand, ids.New().String(), input); result.Status != 404 {
		t.Fatalf("other workspace: %s", result.Raw)
	}
	request("POST", expand, input, 200)
	request("POST", expand, input, 409)
	if len(request("GET", "/capabilities?workspace_id="+workspace, nil, 200)["items"].([]any)) != 2 {
		t.Fatal("missing category")
	}
	attributes["unit_of_sale"] = "HOUR"
	request("POST", products, body, 422)
	attributes["unit_of_sale"] = "BAG"
	body["media_ids"] = []ids.ID{ids.New()}
	request("POST", products, body, 422)
	delete(body, "media_ids")
	options := map[string]any{"kind": "STANDARD", "gtin": "4006381333932", "size": "50 kg"}
	body["variants"].([]map[string]any)[0]["options"] = options
	request("POST", products, body, 422)
	options["gtin"] = "4006381333931"
	body["supply"] = domainkit.SupplyTerms{LeadDays: 3, Backorder: "REQUEST_QUOTE"}
	request("POST", products, body, 422)
	body["supply"] = domainkit.SupplyTerms{LeadDays: 3, Backorder: "DENY", Handling: "Keep dry"}
	request("GET", "/vendor/product-revisions?workspace_id="+workspace, nil, 200)
	const imports = "/vendor/product-imports"
	batch := map[string]any{"workspace_id": workspace, "rows": []any{body, body}}
	invalid := request("POST", imports, batch, 201)
	if len(invalid["issues"].([]any)) != 1 || invalid["issues"].([]any)[0].(map[string]any)["code"] != "SKU_CONFLICT" {
		t.Fatalf("expected duplicate SKU: %v", invalid)
	}
	request("POST", imports+"/"+invalid["id"].(string)+"/commit", nil, 409)
	batch["rows"] = []any{body}
	importPreview := request("POST", imports, batch, 201)
	if len(importPreview["issues"].([]any)) != 0 {
		t.Fatalf("importPreview retained SKUs: %v", importPreview)
	}
	currentSKU := body["variants"].([]map[string]any)[0]
	currentSKU["characteristics"] = map[string]any{"colour": "Slate"}
	product := request("POST", products, body, 201)
	request("POST", imports+"/"+importPreview["id"].(string)+"/commit", nil, 409)
	path := products + "/" + product["id"].(string)
	request("POST", products, body, 409)
	if r := k.Actor(other, http.MethodGet, path, "", nil); r.Status != 404 {
		t.Fatalf("foreign read: %s", r.Raw)
	}
	body["expected_version"] = 1
	body["title"] = "Portland cement 50 kg"
	currentSKU["characteristics"] = map[string]any{"seating_capacity": 2}
	request("PATCH", path, body, 422)
	currentSKU["characteristics"] = map[string]any{"colour": "Red"}
	request("PATCH", path, body, 409)
	delete(currentSKU, "characteristics")
	request("PATCH", path, body, 409)
	currentSKU["characteristics"] = map[string]any{"colour": "Slate"}
	updated := request("PATCH", path, body, 200)
	request("PATCH", path, body, 409)
	if updated["supply"].(map[string]any)["handling"] != "Keep dry" || updated["variants"].([]any)[0].(map[string]any)["options"].(map[string]any)["gtin"] != "4006381333931" {
		t.Fatal("missing variant options")
	}
	first := product["variants"].([]any)[0].(map[string]any)
	latest := updated["variants"].([]any)[0].(map[string]any)
	if first["characteristics"].(map[string]any)["colour"] != "Slate" || latest["characteristics"].(map[string]any)["colour"] != "Slate" {
		t.Fatal("SKU characteristic lost on repricing")
	}
	if first["id"] == nil || first["id"] != latest["id"] || updated["state"] != "DRAFT" {
		t.Fatalf("unexpected draft: %v", updated)
	}
	if len(request("GET", products+"?workspace_id="+workspace, nil, 200)["items"].([]any)) != 1 {
		t.Fatal("failed creation left a partial product")
	}
	importRow := map[string]any{}
	for key, value := range body {
		importRow[key] = value
	}
	delete(importRow, "expected_version")
	importRow["variants"] = []map[string]any{{"sku": "batch-50", "label": "50 kg bag", "price_minor": 850000}}
	batch["rows"] = []any{importRow}
	importPreview = request("POST", imports, batch, 201)
	commit := imports + "/" + importPreview["id"].(string) + "/commit"
	if r := k.Actor(other, "POST", commit, ids.New().String(), nil); r.Status != 404 {
		t.Fatalf("other account: %s", r.Raw)
	}
	saved := request("POST", commit, nil, 200)
	if request("POST", commit, nil, 200)["product_ids"].([]any)[0] != saved["product_ids"].([]any)[0] {
		t.Fatal("commit issued new IDs")
	}
	batchPath := products + "/" + saved["product_ids"].([]any)[0].(string)
	variantPath := batchPath + "/variants"
	schemaPath := batchPath + "/schema"
	if result := k.Actor(other, "GET", schemaPath, "", nil); result.Status != 404 {
		t.Fatal(result.Status)
	}
	variant := map[string]any{"sku": "BATCH-PLUS", "label": "White bag", "price_minor": 864000, "options": map[string]any{"kind": "STANDARD", "colour": "White", "size": "50 kg"}}
	appendBody := map[string]any{"expected_version": 1, "variants": []any{variant}}
	if result := k.Actor(other, "POST", variantPath, ids.New().String(), appendBody); result.Status != 404 {
		t.Fatal(result.Status)
	}
	before := request("GET", batchPath, nil, 200)["variants"].([]any)[0].(map[string]any)["id"]
	batchVariants := request("POST", variantPath, appendBody, 200)["variants"].([]any)
	if len(batchVariants) != 2 || batchVariants[0].(map[string]any)["id"] != before || batchVariants[1].(map[string]any)["id"] == before {
		t.Fatal(batchVariants)
	}
	request("POST", variantPath, appendBody, 409)
	appendBody["expected_version"] = 2
	request("POST", variantPath, appendBody, 400)
	// A different barcode, label and SKU cannot split one option combination.
	variant["sku"], variant["label"] = "WHITE-ALIAS", "Second white bag"
	variant["options"] = map[string]any{"kind": "STANDARD", "colour": "WHITE", "size": "50  KG", "gtin": "5012345678900"}
	request("POST", variantPath, appendBody, 422)
	snapshot := request("GET", schemaPath, nil, 200)
	if snapshot["schema_version"] != float64(1) || snapshot["category_type_id"] != cement || snapshot["attributes"] == nil || snapshot["product_version"] != float64(2) {
		t.Fatal(snapshot)
	}
	var original string
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT payload->>'title' FROM vendor_product_versions WHERE product_id=$1 AND version=1`, product["id"]).Scan(&original); err != nil || original != "Portland cement" {
		t.Fatalf("historical version: %q %v", original, err)
	}
	prices := map[string]any{"sku_id": first["id"], "product_version": 2, "mode": "ALL_UNITS", "expected_version": 0,
		"tiers": []map[string]any{{"through_qty": "49", "unit_price_minor": 10000}, {"unit_price_minor": 9700}}}
	book := request("POST", path+"/prices", prices, 201)
	request("POST", path+"/prices", prices, 409)
	previewBody := map[string]any{"price_book_id": book["id"], "qty": "50"}
	preview := request("POST", "/vendor/quotes/preview", previewBody, 201)
	if preview["subtotal_minor"] != float64(485000) {
		t.Fatalf("all units: %v", preview)
	}
	checkFee := "/finance/fee-preview?preview_id=" + preview["id"].(string)
	if got := request("GET", checkFee, nil, 200); got["fee_minor"] != float64(4850) || got["after_fee_minor"] != float64(480150) || got["policy_id"] != policy.String() {
		t.Fatal(got)
	}
	if result := k.Actor(other, "GET", checkFee, "", nil); result.Status != 404 {
		t.Fatal(result.Status)
	}
	observed := request("GET", checkFee, nil, 200)
	if observed["tax_minor"] != float64(2425) || observed["payer_total_minor"] != float64(487425) {
		t.Fatal(observed)
	}
	exercisePolicyUpdates(t, k, account, policy, checkFee, observed["fee_preview_id"])
	revoked.Store(true)
	request("GET", checkFee, nil, 503)
	prices["expected_version"], prices["mode"] = 1, "MARGINAL"
	revised := request("POST", path+"/prices", prices, 201)
	request("GET", checkFee, nil, 404)
	books := request("GET", "/vendor/price-books?product_id="+product["id"].(string), nil, 200)["items"].([]any)
	if len(books) != 1 || books[0].(map[string]any)["id"] != revised["id"] {
		t.Fatalf("current price books: %v", books)
	}
	request("POST", "/vendor/quotes/preview", previewBody, 404)
	previewBody["price_book_id"] = revised["id"]
	marginal := request("POST", "/vendor/quotes/preview", previewBody, 201)
	if marginal["subtotal_minor"] != float64(499700) {
		t.Fatalf("marginal: %v", marginal)
	}
	originalPreview := request("GET", "/vendor/quotes/"+preview["id"].(string), nil, 200)
	if originalPreview["subtotal_minor"] != preview["subtotal_minor"] {
		t.Fatalf("previous preview was rewritten: %v", originalPreview)
	}
	warehouse := request("POST", "/vendor/warehouses", map[string]any{"workspace_id": workspace, "name": "Warehouse A", "region": "NG-LA", "address": "Local test site"}, 201)
	receipt := map[string]any{"warehouse_id": warehouse["id"], "sku_id": first["id"], "qty": "10", "unit": "BAG", "batch": "LOT-1", "owner_ref": "VENDOR"}
	lot := request("POST", "/vendor/inventory/receive", receipt, 201)
	session := ids.New()
	if _, err := k.RT.Pool.Exec(t.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, account); err != nil {
		t.Fatal(err)
	}
	location := func(method, path string, body any, status int) map[string]any {
		t.Helper()
		res := k.ActorSession(account, session, method, path, ids.New().String(), body)
		if res.Status != status {
			t.Fatalf("%s %s: %d %s", method, path, res.Status, res.Raw)
		}
		if status >= 400 {
			return nil
		}
		return res.Data()
	}
	base := "/vendor/warehouses/" + warehouse["id"].(string)
	configBody := map[string]any{"kind": "DISTRIBUTION_CENTRE", "coverage": []string{"NG-LA"}, "opening_hours": "Mon-Fri 09:00-17:00 Africa/Lagos", "bin_capacity": 2, "version": 1}
	request("PATCH", base, configBody, 403)
	location("PATCH", base, configBody, 200)
	location("PATCH", base, configBody, 409)
	bins := base + "/bins"
	binA := request("POST", bins, map[string]string{"label": "A1"}, 201)["id"]
	request("POST", bins, map[string]string{"label": "a1"}, 409)
	binB := request("POST", bins, map[string]string{"label": "B1"}, 201)["id"]
	request("POST", bins, map[string]string{"label": "C1"}, 409)
	configBody["version"], configBody["bin_capacity"] = 2, 1
	location("PATCH", base, configBody, 409)
	place := map[string]any{"bin_id": binA, "version": 1, "lot_id": lot["lot_id"]}
	request("POST", base+"/putaway", place, 200)
	request("POST", bins+"/retire", map[string]any{"bin_id": binA}, 409)
	place["bin_id"] = binB
	request("POST", base+"/putaway", place, 409)
	place["version"] = 2
	request("POST", base+"/putaway", place, 200)
	request("POST", bins+"/retire", map[string]any{"bin_id": binA}, 200)
	if len(request("GET", bins, nil, 200)["items"].([]any)) != 2 {
		t.Fatal("bin history")
	}
	if res := k.Actor(other, "GET", bins, "", nil); res.Status != 200 || len(res.Data()["items"].([]any)) != 0 {
		t.Fatal("foreign location visible")
	}
	closeBody := map[string]any{"version": 2, "reason": "Consolidate depots"}
	location("POST", base+"/close", closeBody, 409)
	closed := request("POST", "/vendor/warehouses", map[string]any{"workspace_id": workspace, "name": "Old branch", "region": "NG-LA", "address": "Third location"}, 201)["id"].(string)
	closedBase := "/vendor/warehouses/" + closed
	configBody["version"], configBody["kind"] = 1, "FACTORY"
	request("PATCH", closedBase, configBody, 403)
	location("PATCH", closedBase, configBody, 200)
	location("PATCH", closedBase, configBody, 409)
	var kind string
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT kind FROM vendor_warehouses WHERE id=$1 AND workspace_id=$2", closed, workspace).Scan(&kind); e != nil || kind != "FACTORY" {
		t.Fatal(kind, e)
	}
	closeBody["version"] = 2
	location("POST", closedBase+"/close", closeBody, 200)
	request("POST", closedBase+"/bins", map[string]string{"label": "A1"}, 404)
	receipt["warehouse_id"] = closed
	request("POST", "/vendor/inventory/receive", receipt, 422)
	receipt["warehouse_id"] = warehouse["id"]
	receipt["owner_ref"] = "CUSTOMER"
	customer := request("POST", "/vendor/inventory/receive", receipt, 201)
	hold := map[string]any{"lot_id": customer["lot_id"], "unit": "BAG", "qty": "7", "expires_at": time.Now().UTC().Add(time.Hour)}
	const reserve = "/vendor/inventory/reserve"
	request("POST", reserve, hold, 422)
	hold["lot_id"] = lot["lot_id"]
	results := make(chan domaintest.Response, 2)
	for range 2 {
		go func() { results <- k.Actor(account, "POST", reserve, ids.New().String(), hold) }()
	}
	var held string
	for range 2 {
		r := <-results
		switch r.Status {
		case 201:
			if held != "" {
				t.Fatal("oversold batch")
			}
			held = r.Data()["id"].(string)
		case 409:
		default:
			t.Fatalf("hold: %d %s", r.Status, r.Raw)
		}
	}
	if held == "" {
		t.Fatal("neither reservation succeeded")
	}
	reconcile := "/vendor/inventory/" + lot["lot_id"].(string) + "/reconciliation"
	if r := k.Actor(other, "GET", reconcile, "", nil); r.Status != 404 {
		t.Fatalf("foreign reconciliation %s", r.Raw)
	}
	check := func(path, onHand, held string) {
		t.Helper()
		data := request("GET", path, nil, 200)
		if data["balanced"] != true || data["ledger_on_hand"] != onHand || data["ledger_reservations"] != held {
			t.Fatalf("reconciliation %+v", data)
		}
	}
	check(reconcile, "10.000000", "7.000000")
	const rules = "/vendor/inventory/replenishment"
	rule := map[string]any{"warehouse_id": warehouse["id"], "sku_id": first["id"], "unit": "BAG", "threshold": "3", "target": "10", "expected_version": 0}
	if r := k.Actor(other, "POST", rules, ids.New().String(), rule); r.Status != 404 {
		t.Fatalf("foreign replenishment %s", r.Raw)
	}
	request("POST", rules, rule, 200)
	request("POST", rules, rule, 409)
	readRule := func(available, suggested string) {
		t.Helper()
		list := request("GET", rules+"?workspace_id="+workspace, nil, 200)["items"].([]any)
		if len(list) != 1 || list[0].(map[string]any)["available"] != available || list[0].(map[string]any)["suggested"] != suggested {
			t.Fatalf("replenishment %+v", list)
		}
	}
	readRule("3", "7")
	if r := k.Actor(other, "GET", rules+"?workspace_id="+workspace, "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatalf("exposed rules %s", r.Raw)
	}
	const transfers = "/vendor/transfers"
	dst := request("POST", "/vendor/warehouses", map[string]any{"workspace_id": workspace, "name": "Warehouse B", "region": "NG-LA", "address": "Second location"}, 201)
	move := map[string]any{"lot_id": customer["lot_id"], "destination_id": dst["id"], "unit": "BAG", "qty": "6"}
	request("POST", transfers, move, 422)
	move["lot_id"] = lot["lot_id"]
	move["destination_id"] = closed
	request("POST", transfers, move, 422)
	move["destination_id"] = dst["id"]
	move["due_at"] = time.Now().UTC().Add(time.Hour)
	transferID := request("POST", transfers, move, 201)["id"].(string)
	location("POST", "/vendor/warehouses/"+dst["id"].(string)+"/close", closeBody, 409)
	dispatch := transfers + "/" + transferID + "/dispatch"
	dispatchBody := map[string]int{"version": 1}
	request("POST", dispatch, dispatchBody, 409)
	inventory := request("GET", "/vendor/inventory?workspace_id="+workspace, nil, 200)
	if len(inventory["items"].([]any)) != 2 {
		t.Fatalf("inventory: %v", inventory)
	}
	for range 2 {
		request("POST", "/vendor/reservations/"+held+"/release", nil, 200)
	}
	again := request("POST", reserve, hold, 201)
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE vendor_stock_reservations SET expires_at=now()-interval '1 second' WHERE id=$1`, again["id"]); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := k.App.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var released, expired int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FILTER(WHERE action='RELEASE'),count(*) FILTER(WHERE action='EXPIRE') FROM vendor_stock_movements`).Scan(&released, &expired); err != nil || released != 1 || expired != 1 {
		t.Fatalf("release=%d expiry=%d err=%v", released, expired, err)
	}
	if r := k.Actor(other, "POST", dispatch, ids.New().String(), dispatchBody); r.Status != 404 {
		t.Fatalf("foreign transfer %s", r.Raw)
	}
	request("POST", dispatch, dispatchBody, 200)
	request("POST", dispatch, dispatchBody, 409)
	request("POST", reserve, hold, 409)
	checkTotal := func(expected int) {
		t.Helper()
		var total int
		if err := k.RT.Pool.QueryRow(t.Context(), "SELECT sum(on_hand)::int FROM vendor_stock_lots WHERE owner_ref='VENDOR'").Scan(&total); err != nil || total != expected {
			t.Fatalf("available total %d %v", total, err)
		}
	}
	checkTotal(4)
	if _, err := k.RT.Pool.Exec(t.Context(), "UPDATE vendor_transfers SET due_at=now()-interval '1 minute' WHERE id=$1", transferID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := k.App.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	overdue := request("GET", transfers+"?workspace_id="+workspace, nil, 200)["items"].([]any)[0].(map[string]any)
	if overdue["overdue_at"] == nil || overdue["version"] != 2.0 {
		t.Fatal("missing or mutated transfer", overdue)
	}
	readRule("4", "0")
	rule["expected_version"], rule["threshold"] = 1, "4.5"
	request("POST", rules, rule, 400)
	rule["threshold"] = "10"
	request("POST", rules, rule, 400)
	rule["threshold"] = "4"
	request("POST", rules, rule, 200)
	readRule("4", "6")
	rule["expected_version"], rule["threshold"], rule["target"] = 2, "0", "0"
	request("POST", rules, rule, 200)
	readRule("4", "0")
	receive := transfers + "/" + transferID + "/receive"
	received := map[string]any{"destination_id": warehouse["id"], "qty": "5", "version": 2}
	request("POST", receive, received, 400)
	received["destination_id"] = dst["id"]
	request("POST", receive, received, 400)
	checkTotal(4)
	received["reason"] = "One damaged bag"
	if request("POST", receive, received, 200)["state"] != "DISCREPANCY" {
		t.Fatal("missing discrepancy")
	}
	request("POST", receive, received, 409)
	resolve := transfers + "/" + transferID + "/resolve"
	loss := map[string]any{"version": 3, "reason": "Damaged during transit"}
	request("POST", resolve, loss, 403)
	reviewed := location("POST", resolve, loss, 200)
	if reviewed["loss_review"] != loss["reason"] || reviewed["received"] != "5" {
		t.Fatal(reviewed)
	}
	location("POST", resolve, loss, 409)
	checkTotal(9)
	check(reconcile, "4.000000", "0.000000")
	var dstLot ids.ID
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT destination_lot FROM vendor_transfers WHERE id=$1", transferID).Scan(&dstLot); err != nil {
		t.Fatal(err)
	}
	check("/vendor/inventory/"+dstLot.String()+"/reconciliation", "5.000000", "0")
	// Existing stock and transfer history must never silently become
	// stock of a different variant, including via a database maintenance edit.
	if _, e := k.RT.Pool.Exec(t.Context(), `UPDATE vendor_product_skus SET characteristics='{"colour":"Orange"}' WHERE variant_id=$1`, first["id"]); e == nil {
		t.Fatal("changed characteristics of an issued SKU")
	}
	// A damaged balance must surface for review without silently repairing it.
	if _, err := k.RT.Pool.Exec(t.Context(), "UPDATE vendor_stock_lots SET on_hand=on_hand+1 WHERE id=$1", lot["lot_id"]); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if data := request("GET", reconcile, nil, 200); data["balanced"] != false || data["on_hand"] != "5.000000" || data["ledger_on_hand"] != "4.000000" {
			t.Fatalf("unexpected stock correction %+v", data)
		}
	}
	request("GET", transfers+"?workspace_id="+workspace, nil, 200)
}
