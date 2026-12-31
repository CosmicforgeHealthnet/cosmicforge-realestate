package service

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestManagerRepeatEnquiries(t *testing.T) {
	w := newWorld(t)
	pro := w.signUp("visits")
	pro.qualify("INSPECTOR", "NG")
	offering := pro.offer("BUILDING_INSPECTION", "NG")
	for _, scenario := range []string{"manager", "mismatched", "marketplace"} {
		t.Run(scenario, func(t *testing.T) {
			c := w.customer(platform.PropertyManagerService)
			origin := c.org
			if scenario == "mismatched" {
				origin = ids.New()
			}
			if scenario == "marketplace" {
				c = w.customer(platform.MarketplaceService)
			}
			req := work("BUILDING_INSPECTION", "NG-LA", "OWNER", map[string]any{"offering_id": offering, "requester_name": "Ama Jones", "origin_type": "MANAGEMENT_MANDATE", "origin_id": origin, "property_ref": ids.New()})
			first := c.ok("POST", "/requests", req)["id"].(string)
			if r := c.do("POST", "/requests", req); r.Status != 409 {
				t.Fatalf("open duplicate %d", r.Status)
			}
			c.ok("POST", "/requests/"+first+"/withdraw", map[string]any{"reason": "The terms need further review."})
			if scenario != "manager" {
				if r := c.do("POST", "/requests", req); r.Status != 409 {
					t.Fatalf("unrelated reference reused %d", r.Status)
				}
				return
			}
			next := c.ok("POST", "/requests", req)["id"].(string)
			if first == next || c.ok("GET", "/requests/"+first, nil)["state"] != "WITHDRAWN" {
				t.Fatal("request history lost")
			}
			if r := c.do("POST", "/requests", req); r.Status != 409 {
				t.Fatalf("second open duplicate %d", r.Status)
			}
		})
	}
}
