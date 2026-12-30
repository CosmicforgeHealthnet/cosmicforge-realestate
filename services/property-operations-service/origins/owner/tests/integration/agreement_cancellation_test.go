package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
)

// Cancellation checks write access before calling an external provider. This
// preflight must work outside a transaction, including for a draft with no
// envelope. The command itself still has to lock and recheck the agreement.
func TestDraftLeaseCancellationPreflight(t *testing.T) {
	h := newHarness(t)
	o, listing := h.liveListing("18 Agreement Way")
	other := h.register(true)
	h.secure(other)
	h.verifyIdentity(other)
	r := h.post(o, "/agreements", map[string]any{
		"property_id": listing.PropertyID, "agreement_kind": "RESIDENTIAL_LEASE",
		"terms": map[string]any{"start_date": day(h.clock.now(), 1), "term_months": 12, "currency": "NGN", "rent_minor": 100000,
			"frequency": "MONTHLY", "due_day": 1, "rent_collection": "OFF_PLATFORM", "deposit_handling": "NONE"},
		"tenant": map[string]any{"display_name": "Test tenant"},
	})
	h.expect(r, 201, "")
	var a usecases.AgreementView
	r.data(t, &a)
	path := "/agreements/" + a.ID.String()
	reason := map[string]any{"reason_code": "ISSUED_IN_ERROR"}
	h.expect(h.post(other, path+"/cancel", reason), 404, "")
	h.get(o, path).data(t, &a)
	if a.Status != "DRAFT" {
		t.Fatalf("unrelated account changed agreement status to %s", a.Status)
	}
	r = h.post(o, path+"/cancel", reason)
	h.expect(r, 200, "")
	h.get(o, path).data(t, &a)
	if a.Status != "CANCELLED" || a.CancelReason == nil || *a.CancelReason != "ISSUED_IN_ERROR" || a.TenancyID != nil {
		t.Fatal("cancellation did not persist the reason or unexpectedly created a tenancy")
	}
}
