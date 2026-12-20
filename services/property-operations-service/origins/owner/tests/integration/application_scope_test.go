package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestApplicationInquiryScope(t *testing.T) {
	h := newHarness(t)
	owner, listing := h.liveListing("18 Prospect Road")
	_, otherListing := h.liveListing("21 Prospect Road")
	customerA, customerB := customer(), customer()
	r := h.asCustomer(customerA, "POST", "/inquiries", map[string]any{"listing_id": listing.ID, "customer_display_name": "Test prospect"})
	h.expect(r, 201, "")
	var lead usecases.InquiryView
	r.data(t, &lead)

	apply := func(actor *serviceauth.Delegation, listingID ids.ID, inquiry *ids.ID) result {
		body := map[string]any{"listing_id": listingID, "term_months": 12, "consent": true,
			"participants": []map[string]any{{"role": "PRIMARY", "display_name": "Test prospect"}}}
		if inquiry != nil {
			body["inquiry_id"] = *inquiry
		}
		return h.asCustomer(actor, "POST", "/applications", body)
	}
	missing := ids.New()
	h.expect(apply(customerB, listing.ID, &lead.ID), 422, "INQUIRY_INVALID")
	h.expect(apply(customerA, otherListing.ID, &lead.ID), 422, "INQUIRY_INVALID")
	h.expect(apply(customerA, listing.ID, &missing), 422, "INQUIRY_INVALID")
	if n := h.count("SELECT count(*) FROM rental_applications WHERE listing_id IN ($1, $2)", listing.ID, otherListing.ID); n != 0 {
		t.Fatalf("rejected lead created %d applications", n)
	}
	read := func() usecases.InquiryView {
		r := h.get(owner, "/inquiries/"+lead.ID.String())
		h.expect(r, 200, "")
		var current usecases.InquiryView
		r.data(t, &current)
		return current
	}
	// Existing applications without a lead remain valid. They must not
	// cause the rejected request's lead to progress.
	h.expect(apply(customerB, listing.ID, nil), 201, "")
	if current := read(); current.Status != lead.Status || current.Version != lead.Version {
		t.Fatal("an unrelated application advanced the inquiry")
	}

	r = apply(customerA, listing.ID, &lead.ID)
	h.expect(r, 201, "")
	var application usecases.ApplicationView
	r.data(t, &application)
	if application.InquiryID == nil || *application.InquiryID != lead.ID || application.ListingID != listing.ID || application.CustomerRefID != customerA.ActorID || read().Status != "APPLICATION" {
		t.Fatal("valid signed customer did not advance their own listing inquiry")
	}
}
