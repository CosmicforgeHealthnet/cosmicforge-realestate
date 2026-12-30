package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"testing"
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

func TestSaleAdviceKeepsLegalAuthorityWithOwner(t *testing.T) {
	h := newHarness(t)
	o, l := h.saleListing("59 Sage Drive")
	offer := h.offer(customer(), l, 8000000000)
	mgr := h.activeManagerWithGrants(o, l.PropertyID, 100000, 100000, "ACT_WITHIN_LIMIT", "FULL_MANAGEMENT", []string{"property.view", "offers.manage"})
	var assignment ids.ID
	if err := h.db.Pool.QueryRow(context.Background(), "SELECT id FROM manager_assignments WHERE manager_ref_id=$1 AND property_id=$2", mgr.ActorID, l.PropertyID).Scan(&assignment); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]any {
		r := h.do(call{method: "GET", path: internal + "/managed/properties/" + l.PropertyID.String() + "/sales?section=OFFERS", as: platform.PropertyManagerService, delegate: mgr})
		h.expect(r, 200, "")
		var choices []map[string]any
		r.data(t, &choices)
		if len(choices) != 1 || choices[0]["id"] != offer.ID.String() || strings.Contains(string(r.body), "buyer_") || strings.Contains(string(r.body), "proof_of_funds") {
			t.Fatal("expected redacted offer")
		}
		return choices[0]
	}
	row := read()
	p := map[string]any{"sale_id": row["sale_id"], "version": row["version"], "intent": "RECOMMENDATION", "offer_id": row["id"], "offer_version": row["offer_version"], "decision": "COUNTER", "amount_minor": 8700000000, "offered_minor": 8000000000, "currency": "NGN"}
	approval := ids.New()
	propose := func(amount int64) result {
		return h.do(call{method: "POST", path: internal + "/manager-approval-requests", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"approval_request_id": approval, "assignment_id": assignment, "property_id": l.PropertyID, "action": "SALE_OFFER", "payload": p, "digest": digestOf("SALE_OFFER", assignment, p), "amount_minor": amount, "currency": "NGN", "summary": "Recommend a counteroffer"}})
	}
	h.expect(propose(2), 400, "")
	p["offer_version"] = 1000
	h.expect(propose(8700000000), 409, "OFFER_CHANGED")
	p["offer_version"] = row["offer_version"]
	h.expect(propose(8700000000), 201, "")
	submit := func() result {
		return h.do(call{method: "POST", path: internal + "/delegated-commands", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"command_id": ids.New(), "approval_request_id": approval, "assignment_id": assignment, "property_id": l.PropertyID, "action": "SALE_OFFER", "capability": "offers.manage", "payload": p, "digest": digestOf("SALE_OFFER", assignment, p), "permission_version": 1, "performed_by": mgr.ActorID, "account_id": mgr.ActorID}})
	}
	h.expect(submit(), 409, "APPROVAL_NOT_APPROVED")
	var requests []usecases.ManagerApprovalView
	h.get(o, "/manager-approval-requests?property_id="+l.PropertyID.String()).data(t, &requests)
	if len(requests) != 1 {
		t.Fatal("owner request")
	}
	h.expect(h.post(o, "/manager-approval-requests/"+approval.String()+"/decision", map[string]any{"decision": "APPROVE", "version": requests[0].Version}), 200, "")
	r := submit()
	h.expect(r, 201, "")
	if !strings.Contains(string(r.body), "RECOMMENDATION_RECORDED") {
		t.Fatal("advice receipt")
	}
	h.expect(submit(), 409, "APPROVAL_NOT_APPROVED")
	after := read()
	if after["version"] != row["version"] || after["offer_version"] != row["offer_version"] || after["status"] != "SUBMITTED" {
		t.Fatal("advice changed owner's transaction")
	}
}
