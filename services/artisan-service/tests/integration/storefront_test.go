package integration

import (
	"encoding/json"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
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
		logo, photo, evidence := ids.New(), ids.New(), ids.New()
		var productImage string
		if err := k.RT.Pool.QueryRow(t.Context(), `SELECT payload->'media_ids'->>0 FROM vendor_product_versions WHERE product_id=$1 AND version=1`, line.Product).Scan(&productImage); err != nil {
			t.Fatal(err)
		}
		media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned file access")
			}
			id := strings.Split(r.URL.Path, "/")[4]
			if id != logo.String() && id != photo.String() && id != productImage {
				t.Error("unapproved profile image")
			}
			w.Header().Set("Content-Type", "application/json")
			data := map[string]any{"media_id": id, "owner_domain": "artisan", "owner_type": "USER", "owner_id": owner, "status": "READY", "access_classification": "DOMAIN_RESTRICTED", "media_class": "IMAGE"}
			if r.Method == "POST" {
				data = map[string]any{"media_id": id, "url": "https://files.example.test/temporary", "method": "GET", "expires_at": time.Now().Add(time.Minute)}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		}))
		defer media.Close()
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: media.URL, Audience: string(platform.MediaDocumentService), Tokens: k.RT.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		k.RT.Media = client
		if _, e = k.RT.Pool.Exec(t.Context(), `INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose) VALUES ($1,$4,$5,'PROFILE_IMAGE'),($2,$4,$5,'PROFILE_IMAGE'),($3,$4,$5,'CERTIFICATION')`, logo, photo, evidence, workspace, owner); e != nil {
			t.Fatal(e)
		}
		extra := map[string]any{}
		raw, _ := json.Marshal(details)
		if e = json.Unmarshal(raw, &extra); e != nil {
			t.Fatal(e)
		}
		input["details"] = extra
		extra["showrooms"] = []string{"45 King Street"}
		expect(post("/storefronts", input), 400)
		extra["showrooms"] = []string{"Coastal showroom"}
		extra["capacity"] = 12
		extra["contact_preference"] = "IN_APP"
		extra["logo_media_id"] = evidence
		expect(post("/storefronts", input), 409)
		extra["logo_media_id"] = logo
		extra["gallery_media_ids"] = []ids.ID{logo}
		expect(post("/storefronts", input), 400)
		extra["gallery_media_ids"] = []ids.ID{photo}
		saved := expect(post("/storefronts", input), 200)
		path := "/storefronts/" + saved["id"].(string)
		expect(k.Actor(owner, "GET", path, "", nil), 200)
		expect(k.Actor(other, "GET", path, "", nil), 409)
		read := func(p string) domaintest.Response {
			return k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan"+p, "", nil)
		}
		expect(read(path), 404)
		logoPath := path + "/image?version=1&position=0"
		expect(read(logoPath), 404)
		version := map[string]int{"version": 1}
		expect(post(path+"/submit", version), 200)
		expect(post(path+"/publish", version), 409)
		approve.Store(true)
		expect(post(path+"/publish", version), 200)
		r := read(path)
		public := expect(r, 200)
		if public["gallery_count"] != float64(1) || public["has_logo"] != true || public["other_profile_id"] != nil {
			t.Fatal("wrong public profile image metadata")
		}
		expect(read(logoPath), 200)
		productPath := "/products/" + line.Product.String()
		productImagePath := productPath + "/image?version=1&position=1"
		productDetail := read(productPath)
		expect(productDetail, 200)
		if strings.Contains(string(productDetail.Raw), productImage) {
			t.Fatal("product media identifier disclosed")
		}
		if expect(read(productImagePath), 200)["url"] == nil {
			t.Fatal("missing product image link")
		}
		expect(read(productPath+"/image?version=1&position=0"), 400)
		expect(read(productPath+"/image?version=1&position=2"), 404)
		expect(read(productPath+"/image?version=2&position=1"), 404)
		expect(read(path+"/image?version=1&position=1"), 200)
		expect(read(path+"/image?version=1&position=2"), 404)
		expect(read(path+"/image?version=2&position=0"), 404)
		for _, v := range []string{logo.String(), photo.String(), workspace.String(), owner.String(), "admin_case", "category_case_id", "subject_id"} {
			if strings.Contains(string(r.Raw), v) {
				t.Fatal("private attributes exposed")
			}
		}
		if len(read("/storefronts?region=NG-LA&role=VENDOR&q=coastal").Items()) != 1 {
			t.Fatal("missing filtered result")
		}
		for filter, want := range map[string]int{"min_capacity=12": 1, "min_capacity=13": 0, "min_rating=1": 0} {
			data := expect(read("/storefronts?region=NG-LA&"+filter), 200)
			if len(data["items"].([]any)) != want || want == 0 && len(data["category_facets"].([]any)) != 0 {
				t.Fatal("incorrect storefront filter", filter, data)
			}
		}
		expect(read("/storefronts?min_capacity=0"), 400)
		expect(read("/storefronts?min_rating=6"), 400)
		for filter, want := range map[string]int{"min_price_minor=100&max_price_minor=100": 2, "min_price_minor=101": 0, "max_price_minor=99": 0, "min_rating=1": 0} {
			d := expect(read("/products?q=Grey+binder&"+filter), 200)
			if len(d["items"].([]any)) != want || want == 0 && len(d["category_facets"].([]any)) != 0 {
				t.Fatal(filter, d)
			}
		}
		for _, q := range []string{"min_price_minor=5&max_price_minor=4", "min_rating=6", "min_price_minor=1.5", "max_price_minor=-4", "min_rating=4&min_rating=1"} {
			expect(read("/products?"+q), 400)
		}
		// One alias locates both eligible merchants through the canonical
		// category. Counting happens before the cursor, including on later pages.
		// This fixture has two listings under one type. Adding a second
		// browse path must keep both the canonical IDs and distinct counts.
		const cross = "00000000-0000-5000-8000-000000000123"
		if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO provider_taxonomy_nodes(id,key,role,level,label,parent_id,canonical_id,seed_version)
 SELECT $1,parent.key||'/fixture-binder',parent.role,'CROSS_LINK','Fixture binder',parent.id,p.category_type_id,parent.seed_version
 FROM provider_taxonomy_nodes parent CROSS JOIN vendor_products p
 WHERE p.id=$2 AND parent.key='vendor/building-materials-construction-supplies/tiles-flooring-stone/accessories'`, cross, line.Product); e != nil {
			t.Fatal(e)
		}
		linked := expect(read("/products?category_type_id="+cross+"&category_key=vendor/building-materials-construction-supplies/tiles-flooring-stone"), 200)
		if len(linked["items"].([]any)) != 2 || linked["items"].([]any)[0].(map[string]any)["category_type_id"] == cross {
			t.Fatal(linked)
		}
		const search = "?q=GrEy+binder&collection=foundation&category_key=vendor/building-materials-construction-supplies"
		first := expect(read("/products"+search+"&mode=READY_STOCK&in_stock=true&limit=1"), 200)
		facets := first["category_facets"].([]any)
		if len(first["items"].([]any)) != 1 || len(facets) != 1 || facets[0].(map[string]any)["count"] != float64(2) || facets[0].(map[string]any)["role"] != "VENDOR" {
			t.Fatal(first)
		}
		second := expect(read("/products"+search+"&limit=1&cursor="+first["next_cursor"].(string)), 200)
		if len(second["items"].([]any)) != 1 || second["items"].([]any)[0].(map[string]any)["id"] == first["next_cursor"] || second["category_facets"].([]any)[0].(map[string]any)["count"] != float64(2) {
			t.Fatal(second)
		}
		for _, query := range []string{"/products?collection=Finishing", "/products?q=Grey%25", "/storefronts" + search + "&role=ARTISAN", "/storefronts?category_key=artisan"} {
			if empty := expect(read(query), 200); len(empty["items"].([]any)) != 0 || len(empty["category_facets"].([]any)) != 0 {
				t.Fatal(query, empty)
			}
		}
		profile := expect(read("/storefronts"+search), 200)
		listing := profile["items"].([]any)[0].(map[string]any)
		if listing["listing_id"] != line.Product.String() || listing["listing_version"] != float64(1) || listing["category_type_id"] == nil || len(profile["category_facets"].([]any)) != 1 {
			t.Fatal(profile)
		}
		expect(read("/storefronts?limit=0"), 400)
		expect(read("/products?cursor=stale"), 400)
		expect(post(path+"/pause", version), 200)
		expect(read(logoPath), 404)
		expect(read(path), 404)
		expect(post(path+"/publish", version), 200)
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE provider_role_grants SET state='PAUSED' WHERE workspace_id=$1", workspace); e != nil {
			t.Fatal(e)
		}
		expect(read(path), 404)
		if stale := expect(read("/storefronts"+search), 200); len(stale["items"].([]any)) != 0 || len(stale["category_facets"].([]any)) != 0 {
			t.Fatal(stale)
		}
		expect(read("/products/"+line.Product.String()), 404)
		expect(read(productImagePath), 404)
		buyer := ids.New()
		expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/commerce/quotes", ids.New().String(), domainkit.QuoteRequest{Buyer: buyer, Checkout: ids.New(), Lines: []domainkit.CommerceLine{line}, Currency: "NGN", Delivery: "UNSELECTED"}), 409)
		// Reactivation alone is insufficient after a policy replacement.
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE provider_role_grants SET state='ACTIVE' WHERE workspace_id=$1", workspace); e != nil {
			t.Fatal(e)
		}
		expect(read(path), 200)
		if _, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 SELECT $1,p.category_type_id,1,2,now(),'{"retired":false,"aliases":["New binder"]}',repeat('e',64),$2,$3 FROM vendor_products p WHERE p.id=$4`, ids.New(), ids.New(), ids.New(), line.Product); e != nil {
			t.Fatal(e)
		}
		expect(read(path), 404)
		queue := "/vendor/product-revisions?workspace_id=" + workspace.String()
		pending := func(actor ids.ID, tail string) []any {
			return expect(k.Actor(actor, "GET", queue+tail, "", nil), 200)["items"].([]any)
		}
		tasks := pending(owner, "")
		if len(tasks) != 1 || tasks[0].(map[string]any)["reason"] != "REVIEW" || len(pending(other, "")) != 0 || len(pending(owner, "&cursor="+line.Product.String())) != 0 {
			t.Fatal("incorrect revision scope", tasks)
		}
		expect(k.Actor(owner, "GET", queue+"&cursor=invalid", "", nil), 400)
		for _, q := range []string{"/products?q=Grey+binder", "/products?q=New+binder", "/storefronts" + search} {
			if len(expect(read(q), 200)["items"].([]any)) != 0 {
				t.Fatal("superseded policy exposed", q)
			}
		}
		expect(post(path+"/archive", version), 200)
		input["version"] = 1
		expect(post("/storefronts", input), 409)
	}, http.NotFoundHandler())
}
