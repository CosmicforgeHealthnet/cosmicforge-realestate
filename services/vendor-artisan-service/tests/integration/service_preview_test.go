package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseServicePreview(t *testing.T, k *domaintest.Kit, buyer, service ids.ID, basis string) {
	t.Helper()
	get := func(query string, want int) map[string]any {
		t.Helper()
		path := "/vendor-artisan/services/" + service.String() + "/price-preview?" + query
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "GET", path, "", nil)
		if r.Status != want || strings.Contains(string(r.Raw), buyer.String()) || strings.Contains(string(r.Raw), "workspace_id") || strings.Contains(string(r.Raw), "lat_e1") {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		if want != 200 {
			return nil
		}
		return r.Data()
	}
	base := "region=ng-la&property_type=RESIDENTIAL"
	get(base, 400)
	get("region=NG-AB&service_version=1", 404)
	if basis == "CALLOUT_FEE_ONLY" {
		get(base+"&service_version=1", 404)
		get(base+"&service_version=1&lat_e1=66&lon_e1=34", 404)
		base += "&lat_e1=65&lon_e1=34"
	}
	get(base+"&service_version=2", 409)
	get(base+"&service_version=1&quantity=2", 400)
	out := get(base+"&service_version=1", 200)
	if out["basis"] != basis || out["binding"] != false || out["quote_required"] != (basis != "BOOKING_ESTIMATE") {
		t.Fatal("incorrect price disclosure", out)
	}
	if basis == "QUOTE_ONLY" {
		if out["estimate_minor"] != nil {
			t.Fatal("unapproved scope priced", out)
		}
	} else if out["estimate_minor"] != float64(150000) {
		t.Fatal(out)
	}
}
