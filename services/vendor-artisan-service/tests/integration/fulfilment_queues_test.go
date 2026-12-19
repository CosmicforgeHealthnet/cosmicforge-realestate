package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func checkFulfilmentQueues(t *testing.T, k *domaintest.Kit, seller, other, workspace, depot ids.ID, order, shipment, returned string) {
	t.Helper()
	get := func(actor ids.ID, path string, want int) []any {
		t.Helper()
		r := k.Actor(actor, "GET", path, "", nil)
		if r.Status != want {
			t.Fatalf("%s %d: %s", path, r.Status, r.Raw)
		}
		if want != 200 {
			return nil
		}
		for _, sensitive := range []string{"proof", "buyer_ref", "customer", "KIT-", "batch", "destination", "unit_cost", "code"} {
			if strings.Contains(string(r.Raw), sensitive) {
				t.Fatalf("queue leaked %s", sensitive)
			}
		}
		return r.Data()["items"].([]any)
	}
	for _, row := range []struct{ name, state, id string }{{"shipments", "ACCEPTED", shipment}, {"returns", "REPLACED", returned}} {
		root := "/vendor/" + row.name
		list := root + "?workspace_id=" + workspace.String() + "&order_id=" + order
		scope := list + "&warehouse_id=" + depot.String()
		path := scope + "&state=" + row.state
		get(seller, root, 400)
		get(seller, scope+"&state=AUTHORIZED_PAYMENT", 400)
		get(seller, path+"&before=invalid", 400)
		items := get(seller, path, 200)
		if len(items) != 1 {
			t.Fatal("missing fulfilment item", row, items)
		}
		item := items[0].(map[string]any)
		if item["id"] != row.id || item["order_id"] != order || item["state"] != row.state || item["warehouse_id"] != depot.String() {
			t.Fatal(item)
		}
		if len(get(other, path, 200)) != 0 || len(get(seller, path+"&before="+row.id, 200)) != 0 || len(get(seller, list+"&warehouse_id="+ids.New().String(), 200)) != 0 {
			t.Fatal("unexpected scope or pagination", row)
		}
	}
}
