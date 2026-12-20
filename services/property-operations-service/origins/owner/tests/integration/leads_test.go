package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"testing"
	"time"
)

const internal = "/internal/v1/owner"

func customer() *serviceauth.Delegation {
	return &serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
}

func (h *harness) asCustomer(c *serviceauth.Delegation, method, path string, body any) result {
	h.t.Helper()
	return h.do(call{method: method, path: internal + path, as: platform.MarketplaceService, delegate: c, key: key(), body: body})
}

func (h *harness) liveListing(line1 string) (*owner, usecases.ListingView) {
	h.t.Helper()
	o := h.register(true)
	h.verifyIdentity(o)
	_, l := h.publishableListing(o, line1)
	h.expect(h.post(o, "/listings/"+l.ID.String()+"/publish", nil), 200, "")
	return o, h.listing(o, l.ID)
}

func TestInquiriesAndViewings(t *testing.T) {
	h := newHarness(t)
	o, l := h.liveListing("50 Lead Avenue")
	c1, c2 := customer(), customer()

	// Inquiry intake is idempotent by external_ref and requires a customer actor.
	body := map[string]any{"listing_id": l.ID, "customer_display_name": "Tolu A.", "external_ref": "mkt-inq-1", "occupants": 2}
	h.expect(h.do(call{method: "POST", path: internal + "/inquiries", as: platform.MarketplaceService, key: key(), body: body}), 403, "DELEGATED_ACTOR_REQUIRED")
	r := h.asCustomer(c1, "POST", "/inquiries", body)
	h.expect(r, 201, "")
	var inq usecases.InquiryView
	r.data(t, &inq)
	var again usecases.InquiryView
	h.asCustomer(c1, "POST", "/inquiries", body).data(t, &again)
	if again.ID != inq.ID {
		t.Fatal("external_ref not matched")
	}
	h.expect(h.asCustomer(c1, "POST", "/inquiries", map[string]any{"listing_id": ids.New(), "customer_display_name": "x"}), 404, "LISTING_NOT_AVAILABLE")
	if n := h.count(`SELECT count(*) FROM notification_dispatches WHERE template_key=$1`, usecases.TemplateNewInquiry); n != 1 {
		t.Fatalf("new inquiry notifications %d", n)
	}
	// Lawful qualification only.
	ipath := "/inquiries/" + inq.ID.String()
	h.expect(h.post(o, ipath+"/qualify", map[string]any{"outcome": "CLOSED_LOST", "reason_code": "NATIONALITY"}), 400, "INVALID_REQUEST")
	r = h.post(o, ipath+"/qualify", map[string]any{"outcome": "QUALIFIED", "budget_within_range": true, "term_months": 12})
	h.expect(r, 200, "")
	r.data(t, &inq)
	if inq.Status != "QUALIFIED" || inq.AcknowledgedAt == nil {
		t.Fatalf("qualified %+v", inq)
	}
	other := h.register(true)
	h.expect(h.get(other, ipath), 404, "")

	// Slots: capacity enforced.
	start := h.clock.now().Add(48 * time.Hour).Truncate(time.Hour)
	r = h.post(o, "/viewing-slots", map[string]any{"listing_id": l.ID, "starts_at": start, "ends_at": start.Add(30 * time.Minute), "mode": "PHYSICAL"})
	h.expect(r, 201, "")
	var slot usecases.SlotView
	r.data(t, &slot)
	h.expect(h.post(o, "/viewing-slots", map[string]any{"listing_id": l.ID, "starts_at": start.Add(10 * time.Minute), "ends_at": start.Add(40 * time.Minute), "mode": "PHYSICAL"}), 409, "SLOT_OVERLAP")
	r = h.asCustomer(c1, "POST", "/viewings", map[string]any{"listing_id": l.ID, "inquiry_id": inq.ID, "customer_display_name": "Tolu A.", "mode": "PHYSICAL", "slot_id": slot.ID})
	h.expect(r, 201, "")
	var v usecases.ViewingView
	r.data(t, &v)
	h.expect(h.asCustomer(c2, "POST", "/viewings", map[string]any{"listing_id": l.ID, "customer_display_name": "B", "mode": "PHYSICAL", "slot_id": slot.ID}), 409, "SLOT_FULL")
	h.expect(h.asCustomer(c2, "POST", "/viewings", map[string]any{"listing_id": l.ID, "inquiry_id": inq.ID, "customer_display_name": "B", "mode": "PHYSICAL",
		"starts_at": start.Add(3 * time.Hour), "ends_at": start.Add(4 * time.Hour)}), 422, "INQUIRY_INVALID")

	// Approve → access code once; customer reads it; check-in verifies it.
	vpath := "/viewings/" + v.ID.String()
	r = h.post(o, vpath+"/approve", nil)
	h.expect(r, 200, "")
	r.data(t, &v)
	if v.Status != "CONFIRMED" || v.AccessCode == nil || len(*v.AccessCode) != 6 {
		t.Fatalf("approve %+v", v)
	}
	code := *v.AccessCode
	var acc usecases.CustomerViewingAccess
	h.do(call{method: "GET", path: internal + vpath + "/access", as: platform.MarketplaceService, delegate: c1}).data(t, &acc)
	if acc.AccessCode == nil || *acc.AccessCode != code {
		t.Fatalf("customer access %+v", acc)
	}
	h.expect(h.do(call{method: "GET", path: internal + vpath + "/access", as: platform.MarketplaceService, delegate: c2}), 404, "")
	var stored []byte
	_ = h.db.Pool.QueryRow(context.Background(), `SELECT access_code_sealed FROM viewing_requests WHERE id=$1`, v.ID).Scan(&stored)
	if strings.Contains(string(stored), code) {
		t.Fatal("access code stored in plaintext")
	}
	h.expect(h.post(o, vpath+"/check-in", map[string]any{"access_code": "000000"}), 422, "ACCESS_CODE_INVALID")
	h.expect(h.post(o, vpath+"/check-in", map[string]any{"access_code": code}), 200, "")
	r = h.post(o, vpath+"/outcome", map[string]any{"outcome": "COMPLETED", "rating": 5, "feedback": "Interested"})
	h.expect(r, 200, "")
	r.data(t, &v)
	if v.Status != "COMPLETED" || len(v.Attendance) != 2 || v.AccessCodeIssued {
		t.Fatalf("completed %+v", v)
	}
	h.get(o, ipath).data(t, &inq)
	if inq.Status != "VIEWING" {
		t.Fatalf("pipeline %s", inq.Status)
	}

	// Reschedule: owner proposes, approval waits for the customer.
	r = h.asCustomer(c2, "POST", "/viewings", map[string]any{"listing_id": l.ID, "customer_display_name": "B", "mode": "VIRTUAL_LIVE",
		"starts_at": start.Add(3 * time.Hour), "ends_at": start.Add(4 * time.Hour)})
	h.expect(r, 201, "")
	var v2 usecases.ViewingView
	r.data(t, &v2)
	if v2.VideoSession != "UNAVAILABLE" {
		t.Fatalf("video session %s", v2.VideoSession)
	}
	v2path := "/viewings/" + v2.ID.String()
	h.expect(h.post(o, v2path+"/reschedule", map[string]any{"starts_at": start.Add(5 * time.Hour), "ends_at": start.Add(6 * time.Hour)}), 200, "")
	h.expect(h.post(o, v2path+"/approve", nil), 409, "AWAITING_CUSTOMER")
	h.expect(h.asCustomer(c2, "POST", v2path+"/customer-response", map[string]any{"action": "ACCEPT_RESCHEDULE"}), 200, "")
	h.get(o, v2path).data(t, &v2)
	if v2.Status != "CONFIRMED" || !v2.StartsAt.Equal(start.Add(5*time.Hour)) || v2.AccessCodeIssued {
		t.Fatalf("rescheduled %+v", v2)
	}
	// A representative without viewings.manage cannot be assigned.
	h.expect(h.post(o, v2path+"/representative", map[string]any{"host_type": "REPRESENTATIVE", "host_ref_id": ids.New()}), 422, "REPRESENTATIVE_NOT_AUTHORIZED")
	h.validateEvents(v.ID)
}
