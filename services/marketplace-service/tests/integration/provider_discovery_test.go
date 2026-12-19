package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestMarketplaceProviderDiscovery(t *testing.T) {
	id, listing, cursor := ids.New(), ids.New(), ids.New()
	typ := ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf")
	var stale atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" || r.Header.Get("Authorization") == "" {
			t.Error("unsigned provider search")
		}
		if stale.Load() {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "PROFILE_NOT_FOUND", "message": "No published profile."}})
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/internal/v1/vendor-artisan/")
		q := r.URL.Query()
		if name == "storefronts/"+id.String()+"/image" || name == "products/"+id.String()+"/image" {
			if q.Get("version") != "3" || q.Get("position") != "1" || len(q) != 2 {
				t.Error(q)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"url": "https://files.example.test/temporary", "expires_at": time.Now().UTC().Add(time.Minute), "media_id": "private"}})
			return
		}
		if name == "rental-catalogue" {
			if q.Get("rate_unit") != "DAY" || q.Get("units") != "1" || q.Get("site_delivery") != "false" || q.Get("starts_at") == "" || len(q) != 4 {
				t.Error(q)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"items": []any{map[string]any{"id": id, "product_id": id, "category_type_id": typ, "serial": "private", "rate_minor": 4000, "collection_terms": "private", "workspace_id": "private"}}}})
			return
		}
		if name == "storefronts/"+id.String() || name == "storefronts/"+listing.String() {
			if len(q) != 0 {
				t.Error(q)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id, "role": "VENDOR", "workspace_id": "private", "details": map[string]any{"name": "Cement sellers", "phone": "private"}}})
			return
		}
		if name == "categories" {
			if q.Get("parent_id") != typ.String() || q.Get("role") != "VENDOR" || len(q) != 2 {
				t.Error(q)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": "1.1.0", "items": []any{map[string]any{"id": typ, "key": "vendor/test", "role": "VENDOR", "name": "Fixture", "level": "CATEGORY", "attributes": "private"}}}})
			return
		}
		role := "VENDOR"
		item := map[string]any{"id": id, "version": 3, "contact": "private@example.test", "workspace_id": "private value", "stock_cost": 9912345}
		switch name {
		case "products":
			if q.Get("min_price_minor") != "10" || q.Get("max_price_minor") != "20" || q.Get("min_rating") != "4" || q.Get("in_stock") != "true" || q.Get("mode") != "READY_STOCK" || q.Get("category_type_id") != typ.String() {
				t.Error(q)
			}
			item["category_type_id"] = typ
			item["title"] = "Cement"
			item["variants"] = []any{map[string]any{"id": ids.New(), "in_stock": true, "cost": "private cost"}}
		case "services":
			if q.Get("ranked") == "true" {
				if q.Get("exclude_service_id") != listing.String() || q.Get("lat_e1") != "65" || q.Get("lon_e1") != "34" || q.Get("region") != "NG-LA" || q.Has("workspace_id") {
					t.Error("wrong ranked query", q)
				}
				item["approximate_distance_km"] = 12
				item["centre"] = "private"
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"items": []any{item}}})
				return
			}
			if q.Get("min_capacity") != "2" || q.Get("skill") != "fitting" || q.Get("min_rating") != "3" || q.Get("available") != "true" || q.Get("service_type_id") == "" {
				t.Error(q)
			}
			role = "ARTISAN"
			item["scope"] = "Fit a wall"
			item["service_type_id"] = ids.MustParse("4dd8c099-e728-50cd-b421-e90043e61ae7")
		case "storefronts":
			if q.Get("min_rating") != "2" || q.Get("min_capacity") != "3" {
				t.Error("profile filters lost")
			}
			if q.Get("role") != "VENDOR" || q.Get("category_type_id") != typ.String() {
				t.Error(q)
			}
			item["listing_id"] = listing
			item["listing_version"] = 4
			item["category_type_id"] = typ
			item["details"] = map[string]any{"name": "Coastal Materials", "address": "private address", "email": "private@example.test"}
		default:
			t.Error(name)
		}
		if q.Get("q") != "wall fitting" || q.Get("limit") != "1" || q.Get("collection") != "Finishing" || q.Get("cursor") != cursor.String() || q.Has("workspace_id") {
			t.Error(q)
		}
		item["category_key"] = "category"
		data := map[string]any{"items": []any{item}, "next_cursor": id, "category_facets": []any{map[string]any{"category_key": "category", "label": "Masonry", "count": 8, "role": role, "owner_id": "private value"}}}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	ranked := "/catalogue/services?ranked=true&region=NG-LA&lat_e1=65&lon_e1=34&workspace_id=hidden&exclude_service_id=" + listing.String()
	if r := k.Actor(ids.Nil, "GET", ranked, "", nil); r.Status != 200 || r.Data()["sort_order"] != "PREFERENCE_SKILL_RATING_DISTANCE_CAPACITY" || len(r.Items()) != 1 || strings.Contains(string(r.Raw), "private") || !strings.Contains(string(r.Raw), "approximate_distance_km") {
		t.Fatal("ranked selection", r.Status)
	}
	if r := k.Actor(ids.Nil, "GET", ranked+"&ranked=false", "", nil); r.Status != 400 {
		t.Fatal("ambiguous rank filter")
	}
	rentals := k.Actor(ids.Nil, "GET", "/catalogue/rentals?rate_unit=DAY&units=1&site_delivery=false&starts_at=2030-01-01T12:00:00Z&workspace_id=hidden", "", nil)
	if rentals.Status != 200 || len(rentals.Items()) != 1 || strings.Contains(string(rentals.Raw), "private") || !strings.Contains(string(rentals.Raw), "4000") {
		t.Fatal("private rental or missing rate", rentals.Status)
	}
	for path, want := range map[string]int{"vendors/" + id.String(): 200, "artisans/" + id.String() + "?role=VENDOR": 404, "vendors/" + listing.String(): 404} {
		r := k.Actor(ids.Nil, "GET", "/catalogue/"+path, "", nil)
		if r.Status != want || strings.Contains(string(r.Raw), "private") {
			t.Fatal("role profile", path, r.Status)
		}
	}
	nav := k.Actor(ids.Nil, "GET", "/catalogue/categories?role=VENDOR&parent_id="+typ.String()+"&workspace_id=hidden", "", nil)
	if nav.Status != 200 || len(nav.Items()) != 1 || strings.Contains(string(nav.Raw), "private") || nav.Data()["version"] != "1.1.0" {
		t.Fatal("navigation", nav.Status)
	}
	for name, filter := range map[string]string{
		"products":    "min_rating=4&min_price_minor=10&max_price_minor=20&in_stock=true&mode=READY_STOCK&category_type_id=" + typ.String(),
		"services":    "min_capacity=2&skill=fitting&min_rating=3&available=true&service_type_id=4dd8c099-e728-50cd-b421-e90043e61ae7",
		"storefronts": "role=VENDOR&min_rating=2&min_capacity=3&category_type_id=" + typ.String()} {
		r := k.Actor(ids.Nil, "GET", "/catalogue/"+name+"?q=wall+fitting&limit=1&collection=Finishing&workspace_id=hidden&cursor="+cursor.String()+"&"+filter, "", nil)
		if r.Status != 200 || strings.Contains(string(r.Raw), "private") || strings.Contains(string(r.Raw), "stock_cost") || strings.Contains(string(r.Raw), "workspace_id") {
			t.Fatal(name, r.Status, string(r.Raw))
		}
		page := r.Data()
		if page["sort_order"] != "ID_ASC" || page["retrieved_at"] == nil || page["sponsored_placements"] != false || page["requires_recheck"] != true {
			t.Fatal("missing search disclosure", name)
		}
		if page["next_cursor"] != id.String() || page["category_facets"].([]any)[0].(map[string]any)["count"] != float64(8) {
			t.Fatal(page)
		}
		it := r.Items()[0].(map[string]any)
		if it["id"] != id.String() || name == "storefronts" && (it["listing_id"] != listing.String() || it["listing_version"] != float64(4)) {
			t.Fatal(it)
		}
	}
	image := "/catalogue/storefronts/" + id.String() + "/image?version=3&position=1&media_id=private"
	if r := k.Actor(ids.Nil, "GET", image, "", nil); r.Status != 200 || strings.Contains(string(r.Raw), "private") || r.Data()["url"] == nil {
		t.Fatal("unapproved image reference", r.Status)
	}
	productPhoto := strings.Replace(image, "/storefronts/", "/products/", 1)
	if r := k.Actor(ids.Nil, "GET", productPhoto, "", nil); r.Status != 200 || strings.Contains(string(r.Raw), "private") || r.Data()["url"] == nil {
		t.Fatal("unapproved product photo", r.Status)
	}
	stale.Store(true)
	if r := k.Actor(ids.Nil, "GET", productPhoto, "", nil); r.Status != 404 {
		t.Fatal("stale product image", r.Status)
	}
	if r := k.Actor(ids.Nil, "GET", image, "", nil); r.Status != 404 {
		t.Fatal("stale profile image", r.Status)
	}
	if r := k.Actor(ids.Nil, "GET", "/catalogue/storefronts/"+id.String(), "", nil); r.Status != 404 {
		t.Fatal(r.Status, string(r.Raw))
	}
}
