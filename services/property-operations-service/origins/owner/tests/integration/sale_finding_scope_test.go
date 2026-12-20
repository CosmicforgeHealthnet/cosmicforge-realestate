package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestSaleDiligenceFindingScope(t *testing.T) {
	h := newHarness(t)
	o, listing := h.saleListing("71 Survey Road")
	property := listing.PropertyID
	open := func() string {
		t.Helper()
		r := h.post(o, "/transactions/sales", map[string]any{"property_id": property, "currency": "NGN", "asking_price_minor": 9000000000})
		h.expect(r, 201, "")
		var sale usecases.SaleView
		r.data(t, &sale)
		return sale.ID.String()
	}
	pro := professional()
	request := func(subject string, id string) ids.ID {
		t.Helper()
		r := h.post(o, "/professional-appointments", map[string]any{
			subject: id, "purpose": "SURVEY", "scope": "Check parcel boundary", "professional_ref": pro.ActorID, "professional_label": "Test surveyor",
		})
		h.expect(r, 201, "")
		var a usecases.AppointmentView
		r.data(t, &a)
		return a.ID
	}
	report := func(id ids.ID) string {
		t.Helper()
		path := "/professional-appointments/" + id.String()
		h.expect(h.asProvider(pro, path+"/provider-updates", map[string]any{"type": "QUOTE", "quote_amount_minor": 100000, "licence_ref": "TEST-123"}), 200, "")
		a := h.appointment(o, id)
		h.expect(h.write(o, "PATCH", path, a.Version, map[string]any{"action": "APPOINT", "fee_collection": "OFF_PLATFORM"}), 200, "")
		h.expect(h.asProvider(pro, path+"/provider-updates", map[string]any{"type": "START"}), 200, "")
		h.expect(h.asProvider(pro, path+"/provider-updates", map[string]any{"type": "REPORT", "report_signed": true,
			"report_media_id": h.providerMedia(pro, "DOCUMENT"), "findings": []map[string]any{{"ref": "boundary", "category": "SURVEY", "severity": "INFO", "summary": "Boundary checked"}},
		}), 200, "")
		a = h.appointment(o, id)
		if len(a.Findings) != 1 {
			t.Fatal("missing survey finding")
		}
		return path + "/findings/" + a.Findings[0].ID.String() + "/use"
	}
	sale1 := open()
	original := request("sale_id", sale1)
	use := report(original)
	add := func(sale string, appointment *ids.ID, want int) ids.ID {
		t.Helper()
		in := map[string]any{"category": "SURVEY", "title": "Boundary check", "blocking": true}
		if appointment != nil {
			in["professional_appointment_ref"] = *appointment
		}
		r := h.post(o, "/transactions/sales/"+sale+"/due-diligence", in)
		h.expect(r, want, "")
		if want != 201 {
			return ids.Nil
		}
		var item usecases.DiligenceView
		r.data(t, &item)
		return item.ID
	}
	target := func(id ids.ID) map[string]any {
		return map[string]any{"target_type": "due_diligence_item", "target_id": id}
	}
	own := add(sale1, &original, 201)
	other := request("sale_id", sale1)
	mismatch := add(sale1, &other, 201)
	h.expect(h.post(o, use, target(mismatch)), 400, "INVALID_REQUEST")
	h.expect(h.post(o, use, target(own)), 200, "")
	h.expect(h.post(o, "/transactions/sales/"+sale1+"/end", map[string]any{"action": "CANCEL", "reason_code": "NEW_BUYER"}), 200, "")

	// A new sale of the very same parcel cannot claim the earlier report.
	sale2 := open()
	missing := ids.New()
	add(sale2, &missing, 400)
	add(sale2, &original, 400)
	another := h.createProperty(o, "9 Other Survey Road")
	foreign := request("property_id", another.ID.String())
	add(sale2, &foreign, 400)
	if n := h.count("SELECT count(*) FROM due_diligence_items WHERE sale_id=$1", sale2); n != 0 {
		t.Fatalf("rejected references wrote %d items", n)
	}
	legacy := add(sale2, nil, 201)
	h.expect(h.post(o, use, target(legacy)), 400, "INVALID_REQUEST")
	finding := h.appointment(o, original).Findings[0]
	if finding.UsedInID == nil || *finding.UsedInID != own {
		t.Fatal("cross-sale attempt altered original report use")
	}
	// Property-scoped authority still covers this parcel, including items
	// raised before an appointment reference was supplied.
	scoped := request("property_id", property.String())
	add(sale2, &scoped, 201)
	h.expect(h.post(o, report(scoped), target(legacy)), 200, "")
}
