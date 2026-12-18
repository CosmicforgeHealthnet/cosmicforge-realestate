package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestManagedDelivery(t *testing.T) {
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, seller, other, warehouse ids.ID, line domainkit.CommerceLine) {
		buyer := ids.New()
		g := domainkit.ManagedGrant{Command: ids.New(), Property: ids.New(), Actor: buyer, Manager: buyer, Approval: ids.New(), Action: domainkit.ManagedPurchase, Digest: strings.Repeat("c", 64), Terms: domainkit.ManagedTerms{SourceVersion: 1, Listing: line.Product, Revision: 1, Amount: 200, Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute), Variant: &line.Variant, Unit: "BAG", Quantity: "2"}}
		g.Assignment = g.Command
		const base = "/vendor-artisan/managed-supply"
		k.Owner.Reply = func(c domaintest.Call) (int, any) { return 200, g }
		expect := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
			}
			if want >= 300 {
				return nil
			}
			return r.Data()
		}
		source := func(method, path string, body any, want int) map[string]any {
			t.Helper()
			return expect(k.Service(platform.IndividualOwnerService, ids.ID{}, method, base+path, ids.New().String(), body), want)
		}
		dispatch := domainkit.ManagedDispatch{Source: "OWNER", Command: g.Command}
		expect(k.Service(platform.BusinessOperationsService, ids.ID{}, "POST", base, ids.New().String(), dispatch), 409)
		id := source("POST", "", dispatch, 201)["id"].(string)
		status := "/" + g.Command.String() + "/status"
		if source("GET", status, nil, 200)["state"] != "RESERVED" {
			t.Fatal("order not reserved")
		}
		var lot ids.ID
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT h.lot_id FROM managed_supply_requests s JOIN vendor_stock_reservations h ON s.reservation_id=h.id WHERE s.id=$1", id).Scan(&lot); e != nil {
			t.Fatal(e)
		}
		send := func(actor ids.ID, version int, quantity string, want int) {
			t.Helper()
			expect(k.Actor(actor, "POST", "/vendor/managed-supply/"+id+"/dispatch", ids.New().String(), map[string]any{"version": version, "reference": "TRACK-231", "quantity": quantity}), want)
		}
		send(other, 1, "1", 409)
		send(seller, 1, "3", 409)
		for part := 0; part < 2; part++ {
			version := part*2 + 1
			send(seller, version, "1", 200)
			send(seller, version, "1", 409)
			data := source("GET", status, nil, 200)
			digest := data["deliveries"].([]any)[0].(map[string]any)["digest"].(string)
			d := domainkit.SupplyDecision{Action: "ACCEPT", ID: ids.New(), JobDecision: domainkit.JobDecision{Digest: digest, Version: int64(version + 1)}}
			source("POST", "/"+id+"/decision", d, 409)
			g.Decision = &d
			source("POST", "/"+id+"/decision", d, 200)
			source("POST", "/"+id+"/decision", d, 409)
			g.Decision = nil
			if expect(k.Actor(seller, "GET", "/vendor/inventory/"+lot.String()+"/reconciliation", "", nil), 200)["balanced"] != true {
				t.Fatal("unbalanced inventory")
			}
		}
		if data := source("GET", status, nil, 200); data["state"] != "ACCEPTED" || len(data["deliveries"].([]any)) != 2 {
			t.Fatal(data)
		}
	})
}
