package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"strings"
	"testing"
	"time"
)

func checkExpiredDelivery(t *testing.T, k *domaintest.Kit, seller ids.ID, buy domainkit.CommerceHoldRequest, shipment, url string, request func(domainkit.BuyerDelivery) domaintest.Response) {
	t.Helper()
	input := domainkit.BuyerDelivery{CommerceHoldRequest: buy, DeliverySelection: domainkit.DeliverySelection{Mode: "VENDOR", Destination: ids.New(), Shipment: ids.MustParse(shipment), Region: "NG-LA"}}
	input.Site = &domainkit.SiteDelivery{DeliveryAppointment: domainkit.DeliveryAppointment{Start: time.Now().UTC().Add(9*time.Hour + 5*time.Minute), End: time.Now().UTC().Add(9*time.Hour + 45*time.Minute), Loading: "VENDOR", Unloading: "VENDOR", Payer: "VENDOR"}, Consent: true, Instructions: "Meet the site supervisor"}
	if r := request(input); r.Status != 201 {
		t.Fatal(string(r.Raw))
	}
	freight := map[string]any{"weight_grams": 50000, "length_mm": 400, "width_mm": 300, "height_mm": 100, "vehicle": "VAN", "handling": "Carry under cover", "restricted": false, "fee_minor": 100}
	if r := k.Actor(seller, "POST", url+"/quote", ids.New().String(), freight); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	// A later worker with no carrier installed can still close an unbooked
	// quotation. It must leave the order, inspection and inventory alone.
	later := *k.RT
	later.Now = func() time.Time { return time.Now().UTC().Add(11 * time.Hour) }
	worker := usecases.NewWithCarrier(&later, nil, nil, nil)
	for range 2 {
		if err := worker.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var purged bool
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT NOT EXISTS(SELECT FROM vendor_delivery_instructions WHERE shipment_id=$1)", shipment).Scan(&purged); err != nil || !purged {
		t.Fatal("expired instructions retained", err)
	}
	r := k.Actor(seller, "GET", url, "", nil)
	if r.Status != 200 || r.Data()["state"] != "PACKED" {
		t.Fatal(string(r.Raw))
	}
	job := r.Data()["delivery"].(map[string]any)
	if job["state"] != "CANCELLED" || job["version"] != 2.0 {
		t.Fatal(job)
	}
	if r := k.Actor(seller, "POST", url+"/book", ids.New().String(), map[string]int{"version": 2, "fee_minor": 100}); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	var unchanged bool
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*)=2 AND NOT EXISTS(SELECT FROM vendor_stock_movements WHERE shipment_id=$1)
 FROM vendor_transport_history h JOIN vendor_transport_jobs j ON j.id=h.job_id WHERE j.shipment_id=$1`, shipment).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("expiry repeated or moved stock", err)
	}
}

func checkDeliveryAdvice(t *testing.T, k *domaintest.Kit, seller, warehouse, destination ids.ID) {
	t.Helper()
	var workspace ids.ID
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT workspace_id FROM vendor_warehouses WHERE id=$1", warehouse).Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	r := k.Actor(seller, "POST", "/analytics/recommendations", ids.New().String(), map[string]any{"view": "VENDOR", "workspace_id": workspace, "warehouse_id": warehouse})
	if r.Status != 200 || strings.Contains(string(r.Raw), destination.String()) || r.Data()["advisory_only"] != true {
		t.Fatal(string(r.Raw))
	}
	for _, raw := range r.Data()["items"].([]any) {
		row := raw.(map[string]any)
		if row["action"] == "REVIEW_DELIVERY_ROUTE" {
			e := row["evidence"].(map[string]any)
			if e["warehouse_id"] != warehouse.String() || e["region"] != "NG-LA" || e["shipments"] != 1.0 || e["earliest_window_end"] == nil {
				t.Fatal(e)
			}
			return
		}
	}
	t.Fatal("missing route review", string(r.Raw))
}
