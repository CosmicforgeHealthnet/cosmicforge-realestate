package integration

import (
	"context"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"sync"
)

const api = "/api/v1/owner"

var keySeq int64

var keyMu sync.Mutex

func key() string {
	keyMu.Lock()
	defer keyMu.Unlock()
	keySeq++
	return fmt.Sprintf("k-%d-%s", keySeq, ids.New().String()[24:])
}

func (h *harness) post(o *owner, path string, body any) result {
	h.t.Helper()
	return h.do(call{method: "POST", path: api + path, token: o.access, key: key(), body: body})
}

func (h *harness) get(o *owner, path string) result {
	h.t.Helper()
	return h.do(call{method: "GET", path: api + path, token: o.access})
}

func (h *harness) write(o *owner, method, path string, version int64, body any) result {
	h.t.Helper()
	return h.do(call{method: method, path: api + path, token: o.access, body: body, headers: map[string]string{"If-Match": fmt.Sprintf(`"%d"`, version)}})
}

func address(line1 string) map[string]any {
	return map[string]any{"line1": line1, "city": "Lagos", "state_region": "Lagos", "country_code": "NG", "latitude": 6.4281, "longitude": 3.4219}
}

func (h *harness) createProperty(o *owner, line1 string) usecases.PropertyView {
	h.t.Helper()
	r := h.post(o, "/properties", map[string]any{"category": "RESIDENTIAL", "property_type": "APARTMENT", "title": "Family home",
		"bedrooms": 3, "bathrooms": 2, "address": address(line1), "features": []map[string]any{{"key": "borehole", "category": "UTILITY"}}})
	h.expect(r, 201, "")
	var v usecases.PropertyView
	r.data(h.t, &v)
	return v
}

func (h *harness) verifyIdentity(o *owner) {
	h.t.Helper()
	doc := h.media.put(o.id, "VERIFICATION_DOCUMENT", "READY")
	r := h.post(o, "/verification", map[string]any{"evidence": []map[string]any{{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}}})
	h.expect(r, 201, "")
	var l usecases.VerificationLinkView
	r.data(h.t, &l)
	if err := h.app.Service.ApplyVerificationEvent(context.Background(), h.verif.decide(h.t, l.VerificationID, "VERIFIED", "", nil)); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) verifyProperty(o *owner, pid ids.ID) {
	h.t.Helper()
	doc := h.media.put(o.id, "DOCUMENT", "READY")
	h.expect(h.post(o, "/properties/"+pid.String()+"/ownership", map[string]any{"documents": []map[string]any{{"media_id": doc, "document_type": "DEED_OF_ASSIGNMENT"}}}), 200, "")
	r := h.post(o, "/properties/"+pid.String()+"/verification", nil)
	h.expect(r, 200, "")
	var ov usecases.OwnershipView
	r.data(h.t, &ov)
	if ov.Primary.Status != "UNDER_VERIFICATION" || ov.Primary.VerificationID == nil {
		h.t.Fatalf("claim not submitted: %+v", ov.Primary)
	}
	if err := h.app.Service.ApplyVerificationEvent(context.Background(), h.verif.decide(h.t, *ov.Primary.VerificationID, "VERIFIED", "", nil)); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) outboxEnvelope(id ids.ID) ([]byte, string) {
	h.t.Helper()
	var typ string
	var env []byte
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT event_type, jsonb_build_object('event_id', event_id, 'event_type', event_type,
		'producer', producer, 'aggregate_type', aggregate_type, 'aggregate_id', aggregate_id, 'occurred_at', occurred_at, 'payload', payload)::text::bytea
		FROM outbox_events WHERE event_id=$1`, id).Scan(&typ, &env); err != nil {
		h.t.Fatal(err)
	}
	return env, typ
}
