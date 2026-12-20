package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
)

func (h *harness) propertyOf(o *owner, line1, category, typ string) usecases.PropertyView {
	h.t.Helper()
	r := h.post(o, "/properties", map[string]any{"category": category, "property_type": typ, "title": "Premises", "address": address(line1)})
	h.expect(r, 201, "")
	var v usecases.PropertyView
	r.data(h.t, &v)
	return v
}

func (h *harness) liveOf(o *owner, p usecases.PropertyView, txn string, details map[string]any, pricing map[string]any) usecases.ListingView {
	h.t.Helper()
	h.verifyProperty(o, p.ID)
	media := h.photos(o, p.ID, 3)
	r := h.post(o, "/listings", map[string]any{"property_id": p.ID, "transaction_type": txn, "title": "Prime " + strings.ToLower(txn),
		"description": strings.Repeat("Well located and well kept. ", 10), "details": details, "media": selection(media)})
	h.expect(r, 201, "")
	var l usecases.ListingView
	r.data(h.t, &l)
	h.expect(h.write(o, "PUT", "/listings/"+l.ID.String()+"/pricing", 0, pricing), 200, "")
	h.expect(h.post(o, "/listings/"+l.ID.String()+"/publish", nil), 200, "")
	return h.listing(o, l.ID)
}

var salePricing = map[string]any{"currency": "NGN", "base_amount_minor": 9000000000, "base_period": "TOTAL", "payment_cycle": "ONE_TIME"}

func (h *harness) saleListing(line1 string) (*owner, usecases.ListingView) {
	h.t.Helper()
	o := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, line1)
	return o, h.liveOf(o, p, "SALE", map[string]any{"title_document_type": "CERTIFICATE_OF_OCCUPANCY"}, salePricing)
}

func (h *harness) offer(c *serviceauth.Delegation, l usecases.ListingView, amount int64) usecases.SaleOfferView {
	h.t.Helper()
	r := h.asCustomer(c, "POST", "/sale-offers", map[string]any{"listing_id": l.ID, "buyer_display_name": "Buyer", "amount_minor": amount, "currency": "NGN",
		"financing": "CASH", "proof_of_funds_ref": "pof-ref-1"})
	h.expect(r, 201, "")
	var o usecases.SaleOfferView
	r.data(h.t, &o)
	return o
}
