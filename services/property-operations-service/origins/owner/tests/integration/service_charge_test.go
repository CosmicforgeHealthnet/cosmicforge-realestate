package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
)

func TestServiceChargeClosure(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	p := h.createProperty(o, "41 Garden Lane")
	lines := []map[string]any{{"category": "CLEANING", "expected_minor": 180000}, {"category": "WATER", "expected_minor": 125000}}
	body := map[string]any{"period_start": "2027-01-01", "period_end": "2027-12-31", "currency": "NGN", "categories": lines}
	r := h.post(o, "/properties/"+p.ID.String()+"/service-charge-budgets", body)
	h.expect(r, 201, "")
	var b usecases.BudgetView
	r.data(t, &b)
	path := "/service-charge-budgets/" + b.ID.String()
	body["status"] = "APPROVED"
	r = h.write(o, "PATCH", path, b.Version, body)
	h.expect(r, 200, "")
	r.data(t, &b)
	body["status"] = "CLOSED"
	body["categories"] = []map[string]any{lines[1], lines[0]}
	h.expect(h.write(o, "PATCH", path, b.Version, body), 409, "BUDGET_NOT_EDITABLE")
	body["categories"] = lines
	r = h.write(o, "PATCH", path, b.Version, body)
	h.expect(r, 200, "")
	r.data(t, &b)
	if b.Status != "CLOSED" || b.ClosedAt == nil || b.TotalExpectedMinor != 305000 {
		t.Fatalf("unexpected closed budget %+v", b)
	}
	h.expect(h.post(o, path+"/items", map[string]any{"category": "CLEANING", "item_type": "BILLED", "amount_minor": 100, "description": "After close", "incurred_on": "2027-01-15"}), 409, "BUDGET_NOT_APPROVED")
}
