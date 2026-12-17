package integration

import (
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestVendorProductDraftHistoryAndSKUOwnership(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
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
	product := request("POST", products, body, 201)
	request("POST", imports+"/"+importPreview["id"].(string)+"/commit", nil, 409)
	path := products + "/" + product["id"].(string)
	request("POST", products, body, 409)
	if r := k.Actor(other, http.MethodGet, path, "", nil); r.Status != 404 {
		t.Fatalf("foreign read: %s", r.Raw)
	}
	body["expected_version"] = 1
	body["title"] = "Portland cement 50 kg"
	updated := request("PATCH", path, body, 200)
	request("PATCH", path, body, 409)
	first := product["variants"].([]any)[0].(map[string]any)
	latest := updated["variants"].([]any)[0].(map[string]any)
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
	prices["expected_version"], prices["mode"] = 1, "MARGINAL"
	revised := request("POST", path+"/prices", prices, 201)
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
	const transfers = "/vendor/transfers"
	dst := request("POST", "/vendor/warehouses", map[string]any{"workspace_id": workspace, "name": "Warehouse B", "region": "NG-LA", "address": "Second location"}, 201)
	move := map[string]any{"lot_id": customer["lot_id"], "destination_id": dst["id"], "unit": "BAG", "qty": "6"}
	request("POST", transfers, move, 422)
	move["lot_id"] = lot["lot_id"]
	transferID := request("POST", transfers, move, 201)["id"].(string)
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
	checkTotal(9)
	request("GET", transfers+"?workspace_id="+workspace, nil, 200)
}
