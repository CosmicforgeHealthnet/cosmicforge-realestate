package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"strings"
)

var rentPricing = map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL",
	"deposit_amount_minor": 50000000, "fees": []map[string]any{
		{"code": "agency_fee", "category": "AGENCY", "label": "Agency fee", "calculation": "PERCENT_OF_BASE", "rate_bps": 1000, "frequency": "ONE_TIME", "mandatory": true, "refundable": false, "payable_to": "THIRD_PARTY"},
		{"code": "service_charge", "category": "SERVICE_CHARGE", "label": "Service charge", "calculation": "FIXED", "amount_minor": 20000000, "frequency": "PER_CYCLE", "mandatory": true, "refundable": false, "payable_to": "OWNER"}}}

func (h *harness) photos(o *owner, pid ids.ID, n int) []ids.ID {
	h.t.Helper()
	var out []ids.ID
	for i := 0; i < n; i++ {
		m := h.media.put(o.id, "IMAGE", "READY")
		h.expect(h.post(o, "/properties/"+pid.String()+"/media", map[string]any{"media_id": m, "purpose": "PHOTO", "position": i}), 201, "")
		out = append(out, m)
	}
	return out
}

func selection(media []ids.ID) []map[string]any {
	var out []map[string]any
	for i, m := range media {
		out = append(out, map[string]any{"media_id": m, "position": i, "is_cover": i == 0})
	}
	return out
}

func (h *harness) publishableListing(o *owner, line1 string) (usecases.PropertyView, usecases.ListingView) {
	h.t.Helper()
	p := h.createProperty(o, line1)
	h.verifyProperty(o, p.ID)
	media := h.photos(o, p.ID, 3)
	r := h.post(o, "/listings", map[string]any{"property_id": p.ID, "transaction_type": "RENT_LONG_TERM", "title": "Bright 3-bed flat",
		"description": strings.Repeat("Spacious and bright. ", 12), "details": map[string]any{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		"media": selection(media)})
	h.expect(r, 201, "")
	var l usecases.ListingView
	r.data(h.t, &l)
	h.expect(h.write(o, "PUT", "/listings/"+l.ID.String()+"/pricing", 0, rentPricing), 200, "")
	return p, l
}

func (h *harness) listing(o *owner, id ids.ID) usecases.ListingView {
	h.t.Helper()
	var l usecases.ListingView
	r := h.get(o, "/listings/"+id.String())
	h.expect(r, 200, "")
	r.data(h.t, &l)
	return l
}

func (h *harness) outboxTypes(aggregate ids.ID) map[string]int {
	h.t.Helper()
	rows, err := h.db.Pool.Query(context.Background(), `SELECT event_type FROM outbox_events WHERE aggregate_id=$1`, aggregate)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		_ = rows.Scan(&t)
		out[t]++
	}
	return out
}

func (h *harness) validateEvents(aggregate ids.ID) {
	h.t.Helper()
	rows, err := h.db.Pool.Query(context.Background(), `SELECT event_id FROM outbox_events WHERE aggregate_id=$1`, aggregate)
	if err != nil {
		h.t.Fatal(err)
	}
	var list []ids.ID
	for rows.Next() {
		var id ids.ID
		_ = rows.Scan(&id)
		list = append(list, id)
	}
	rows.Close()
	for _, id := range list {
		env, typ := h.outboxEnvelope(id)
		testkit.ValidateJSONSchema(h.t, contracts+typ+".schema.json", env)
	}
}
