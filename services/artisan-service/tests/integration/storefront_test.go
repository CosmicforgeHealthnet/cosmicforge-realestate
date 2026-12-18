package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestReviewedStorefront(t *testing.T) {
	var review atomic.Pointer[map[string]any]
	var approve atomic.Bool
	maker, checker := ids.New(), ids.New()
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned review")
		}
		if r.Method == "POST" {
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["source_reference"] != r.Header.Get("Idempotency-Key") {
				t.Error("wrong source binding")
			}
			body["id"] = ids.New()
			body["source_service"] = "artisan-service"
			review.Store(&body)
			w.WriteHeader(201)
			return
		}
		received := review.Load()
		if received == nil {
			t.Error("unknown case")
			http.NotFound(w, r)
			return
		}
		result := map[string]any{}
		for k, v := range *received {
			result[k] = v
		}
		if result["source_reference"] != r.URL.Query().Get("reference") {
			t.Error("case mismatch")
		}
		result["state"] = "DECIDED"
		result["outcome"] = "KEEP"
		result["proposed_by"] = maker
		result["decided_by"] = maker
		if approve.Load() {
			result["decided_by"] = checker
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
	}))
	defer admin.Close()
	t.Setenv("ADMIN_SERVICE_URL", admin.URL)
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		var workspace ids.ID
		if err := k.RT.Pool.QueryRow(t.Context(), "SELECT workspace_id FROM vendor_products WHERE id=$1", line.Product).Scan(&workspace); err != nil {
			t.Fatal(err)
		}
		expect := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d got %d %s", want, r.Status, r.Raw)
			}
			return r.Data()
		}
		post := func(path string, data any) domaintest.Response {
			return k.Actor(owner, "POST", path, ids.New().String(), data)
		}
		details := domainkit.StorefrontDetails{Name: "Coastal Materials", Description: "Independent cement and block suppliers", Terms: "Collect at an approved counter", Hours: "Weekdays", Languages: []string{"English"}, Region: "NG-LA", Accessibility: "Level entrance", TeamSize: 5}
		input := map[string]any{"workspace_id": workspace, "listing_id": line.Product, "role": "VENDOR", "version": 0, "details": details}
		expect(k.Actor(other, "POST", "/storefronts", ids.New().String(), input), 409)
		details.Description = "Call +234 000 111 222"
		input["details"] = details
		expect(post("/storefronts", input), 400)
		details.Description = "Independent cement and block suppliers"
		input["details"] = details
		saved := expect(post("/storefronts", input), 200)
		path := "/storefronts/" + saved["id"].(string)
		expect(k.Actor(owner, "GET", path, "", nil), 200)
		expect(k.Actor(other, "GET", path, "", nil), 409)
		read := func(p string) domaintest.Response {
			return k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan"+p, "", nil)
		}
		expect(read(path), 404)
		version := map[string]int{"version": 1}
		expect(post(path+"/submit", version), 200)
		expect(post(path+"/publish", version), 409)
		approve.Store(true)
		expect(post(path+"/publish", version), 200)
		r := read(path)
		expect(r, 200)
		for _, v := range []string{workspace.String(), owner.String(), "admin_case", "category_case_id", "subject_id"} {
			if strings.Contains(string(r.Raw), v) {
				t.Fatal("private attributes exposed")
			}
		}
		if len(read("/storefronts?region=NG-LA&role=VENDOR&q=coastal").Items()) != 1 {
			t.Fatal("missing filtered result")
		}
		expect(post(path+"/pause", version), 200)
		expect(read(path), 404)
		expect(post(path+"/publish", version), 200)
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE provider_role_grants SET state='PAUSED' WHERE workspace_id=$1", workspace); e != nil {
			t.Fatal(e)
		}
		expect(read(path), 404)
		expect(post(path+"/archive", version), 200)
		input["version"] = 1
		expect(post("/storefronts", input), 409)
	}, http.NotFoundHandler())
}
