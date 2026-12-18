package e2e

import (
	"bytes"
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// J11 runs once per workspace role. Both alias and collection are issued
// through the reviewed policy for the real listing used by the journey.
func exerciseProviderDirectory(t *testing.T, p *crossEnv, provider, reviewer, workspace, role, listing, leaf, alias, collection string, decide func(string, string)) func() {
	t.Helper()
	t.Log("J11 moderated listing and storefront", role)
	base := platform.VendorArtisanAPIPrefix + "/storefronts"
	const public = "/api/v1/marketplace/catalogue/"
	search := url.Values{"q": {alias}, "collection": {collection}, "region": {"NG-LA"}, "limit": {"1"}}
	kind, other, typeKey := "products", "ARTISAN", "category_type_id"
	if role == "ARTISAN" {
		kind, other, typeKey = "services", "VENDOR", "service_type_id"
	}
	search.Set(typeKey, leaf)
	page := func(path string, filter url.Values, n int) map[string]any {
		t.Helper()
		r := p.asUser("", "GET", public+path+"?"+filter.Encode(), nil, "")
		data := p.checked(r, 200)
		for _, secret := range []string{workspace, "private@example.test", "category_case_id", "subject_id", "workspace_id", "stock_cost"} {
			if bytes.Contains(r.body, []byte(secret)) {
				t.Fatalf("private %s field in %s", role, path)
			}
		}
		items, itemsOK := data["items"].([]any)
		facets, facetsOK := data["category_facets"].([]any)
		if !itemsOK || !facetsOK {
			t.Fatalf("%s search must return items and category_facets arrays: %s", path, r.body)
		}
		if len(items) != n || len(facets) != n {
			t.Fatalf("%s search count mismatch: %s", path, r.body)
		}
		if n == 0 {
			return nil
		}
		item, itemOK := items[0].(map[string]any)
		facet, facetOK := facets[0].(map[string]any)
		if !itemOK || !facetOK || facet["role"] != role || facet["count"] != float64(1) || facet["category_key"] != item["category_key"] {
			t.Fatal("wrong canonical category", facet)
		}
		return item
	}
	if live := page(kind, search, 1); live["id"] != listing || live[typeKey] != leaf {
		t.Fatal(live)
	}
	details := domainkit.StorefrontDetails{Name: "Coastal Workshop", Description: "Independent local team", Terms: "Subject to written agreement", Hours: "Weekdays", Languages: []string{"English"}, Region: "NG-LA", Accessibility: "Level entrance", TeamSize: 5}
	input := map[string]any{"workspace_id": workspace, "listing_id": listing, "role": other, "version": 0, "details": details}
	providerRoute(t, p, provider, "POST", base, input, 409)
	input["role"] = role
	details.Description = "Reach us at private@example.test"
	input["details"] = details
	providerRoute(t, p, provider, "POST", base, input, 400)
	details.Description = "Independent local team"
	input["details"] = details
	id := providerRoute(t, p, provider, "POST", base, input, 200)["id"].(string)
	profile := base + "/" + id
	revision := map[string]int{"version": 1}
	providerRoute(t, p, provider, "POST", profile+"/submit", revision, 200)
	providerRoute(t, p, provider, "POST", profile+"/publish", revision, 409)
	var cases struct {
		Items []struct {
			Reference string `json:"source_reference"`
		}
	}
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind=MODERATION&state=OPEN", nil, "", ""), 200).data(t, &cases)
	if len(cases.Items) != 1 || cases.Items[0].Reference != "storefront:"+id+":1" {
		t.Fatal("unrelated moderation case", cases)
	}
	decide("MODERATION", "KEEP")
	providerRoute(t, p, provider, "POST", profile+"/publish", revision, 200)
	search.Del(typeKey)
	search.Set("category_type_id", leaf)
	search.Set("role", other)
	page("storefronts", search, 0)
	search.Set("role", role)
	found := page("storefronts", search, 1)
	if found["id"] != id || found["listing_id"] != listing || found["listing_version"] != float64(1) {
		t.Fatal("wrong approved listing", found)
	}
	var detail domainkit.Storefront
	mustStatus(t, p.asUser("", "GET", public+"storefronts/"+id, nil, ""), 200).data(t, &detail)
	byRole := map[string]string{"VENDOR": "vendors/", "ARTISAN": "artisans/"}
	mustStatus(t, p.asUser("", "GET", public+byRole[role]+id, nil, ""), 200)
	mustStatus(t, p.asUser("", "GET", public+byRole[other]+id+"?role="+role, nil, ""), 404)
	if detail.ID != ids.MustParse(id) || detail.Role != role || detail.Type != ids.MustParse(leaf) || detail.Details.Name != details.Name {
		t.Fatal(detail)
	}
	return func() {
		t.Helper()
		page("storefronts", search, 0)
		mustStatus(t, p.asUser("", "GET", public+"storefronts/"+id, nil, ""), 404)
	}
}
