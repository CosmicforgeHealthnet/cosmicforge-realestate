package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestPropertyLifecycleOwnershipVerificationAndEvents(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	pending := h.register(false)
	h.expect(h.post(pending, "/properties", map[string]any{"category": "RESIDENTIAL", "property_type": "APARTMENT", "title": "Pending",
		"address": address("1 Pending Road")}), 403, "ACCOUNT_NOT_ACTIVE")
	h.expect(h.post(o, "/properties", map[string]any{"category": "LAND", "property_type": "PLOT", "title": "Plot", "bedrooms": 2,
		"address": address("2 Land Road")}), 400, "INVALID_REQUEST")

	p := h.createProperty(o, "12 Admiralty Way")
	if p.Status != "DRAFT" || p.Ownership == nil || p.Ownership.Status != "DRAFT" || p.MyRole != "OWNER" || len(p.Features) != 1 {
		t.Fatalf("created %+v", p)
	}
	pid := p.ID.String()
	// Same owner, same address (normalized) → duplicate.
	h.expect(h.post(o, "/properties", map[string]any{"category": "RESIDENTIAL", "property_type": "APARTMENT", "title": "Again",
		"address": address("12, ADMIRALTY  way")}), 409, "PROPERTY_DUPLICATE")
	// Another owner claiming the same address → recorded CONFLICT (no disclosure).
	rival := h.register(true)
	rp := h.createProperty(rival, "12 Admiralty Way.")
	if rp.Ownership.Status != "CONFLICT" || !rp.Ownership.Conflict {
		t.Fatalf("conflict not recorded: %+v", rp.Ownership)
	}
	// IDOR: the rival cannot see o's property.
	h.expect(h.get(rival, "/properties/"+pid), 404, "PROPERTY_NOT_FOUND")
	h.expect(h.get(rival, "/properties/not-a-uuid"), 404, "")

	// List and filters.
	var list struct {
		Data []usecases.PropertySummary `json:"data"`
	}
	_ = json.Unmarshal(h.get(o, "/properties?status=DRAFT").body, &list)
	if len(list.Data) != 1 || !list.Data[0].OwnerAccount {
		t.Fatalf("list %+v", list)
	}

	// PATCH with If-Match; concurrent writers: exactly one wins.
	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = h.write(o, "PATCH", "/properties/"+pid, p.Version, map[string]any{"title": fmt.Sprintf("Title %d", i)}).status
		}(i)
	}
	wg.Wait()
	if !(results[0] == 200 && results[1] == 409 || results[0] == 409 && results[1] == 200) {
		t.Fatalf("concurrent PATCH results %v", results)
	}

	// Ownership evidence → verification → VERIFIED → property ACTIVE.
	h.expect(h.post(o, "/properties/"+pid+"/verification", nil), 409, "OWNERSHIP_NOT_SUBMITTABLE")
	scanning := h.media.put(o.id, "DOCUMENT", "SCANNING")
	h.expect(h.post(o, "/properties/"+pid+"/ownership", map[string]any{"documents": []map[string]any{{"media_id": scanning, "document_type": "SURVEY_PLAN"}}}), 200, "")
	h.expect(h.post(o, "/properties/"+pid+"/verification", nil), 422, "EVIDENCE_NOT_READY")
	h.verifyProperty(o, p.ID)
	var pv usecases.PropertyView
	h.get(o, "/properties/"+pid).data(t, &pv)
	if pv.Status != "ACTIVE" || !pv.Ownership.Verified {
		t.Fatalf("after verification %+v %+v", pv.Status, pv.Ownership)
	}
	// Media status projection: the scanning document becomes READY via media.ready.
	m, _ := h.media.Get(context.Background(), scanning)
	if err := h.app.Service.ApplyMediaEvent(context.Background(), mediaEvent(t, m, "READY")); err != nil {
		t.Fatal(err)
	}
	var ov usecases.OwnershipView
	h.get(o, "/properties/"+pid+"/ownership").data(t, &ov)
	ready := 0
	for _, d := range ov.Primary.Documents {
		if d.MediaStatus == "READY" {
			ready++
		}
	}
	if ready != 2 {
		t.Fatalf("documents %+v", ov.Primary.Documents)
	}

	// Address change on a verified property requires re-verification.
	h.get(o, "/properties/"+pid).data(t, &pv)
	r := h.write(o, "PATCH", "/properties/"+pid, pv.Version, map[string]any{"address": address("14 Admiralty Way")})
	h.expect(r, 200, "")
	r.data(t, &pv)
	if pv.Ownership.Status != "REVERIFICATION_REQUIRED" {
		t.Fatalf("address change: %s", pv.Ownership.Status)
	}

	// Immutable history and lifecycle transitions.
	if n := h.count(`SELECT count(*) FROM lifecycle_transitions WHERE aggregate_id=$1`, pv.Ownership.RecordID); n < 4 {
		t.Fatalf("ownership transitions %d", n)
	}
	if _, err := h.db.Pool.Exec(context.Background(), `UPDATE property_history SET summary='x' WHERE property_id=$1`, p.ID); err == nil {
		t.Fatal("property_history must be append-only")
	}
	var hist struct {
		Data []usecases.HistoryView `json:"data"`
		Page struct {
			HasMore bool `json:"has_more"`
		} `json:"page"`
	}
	_ = json.Unmarshal(h.get(o, "/properties/"+pid+"/history?limit=2").body, &hist)
	if len(hist.Data) != 2 || !hist.Page.HasMore {
		t.Fatalf("history page %+v", hist)
	}

	// Events: property.created / updated / verification_changed with valid payloads.
	rows, err := h.db.Pool.Query(context.Background(), `SELECT event_type, payload FROM outbox_events WHERE aggregate_id=$1 ORDER BY created_at`, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for rows.Next() {
		var typ string
		var payload []byte
		_ = rows.Scan(&typ, &payload)
		seen[typ]++
		if strings.Contains(string(payload), "Admiralty") {
			t.Fatalf("exact address leaked in %s", typ)
		}
	}
	rows.Close()
	for _, typ := range []string{"property.created.v1", "property.updated.v1", "property.verification_changed.v1"} {
		if seen[typ] == 0 {
			t.Fatalf("missing %s: %v", typ, seen)
		}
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

func TestCoOwnersConsentAndGuardedTransfer(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	h.secure(o)
	co := h.register(true)
	buyer := h.register(true)
	p := h.createProperty(o, "8 Transfer Street")
	pid := p.ID.String()

	// Invite a co-owner (40%); invitee sees and accepts with the verified email.
	r := h.post(o, "/properties/"+pid+"/co-owners", map[string]any{"party_role": "CO_OWNER", "email": strings.ToUpper(co.email), "display_name": "Co Owner", "share_bps": 4000})
	h.expect(r, 201, "")
	var party usecases.PartyView
	r.data(t, &party)
	h.expect(h.get(co, "/properties/"+pid), 404, "")
	var inv struct {
		Data []usecases.InvitationView `json:"data"`
	}
	_ = json.Unmarshal(h.get(co, "/co-owner-invitations").body, &inv)
	if len(inv.Data) != 1 || inv.Data[0].PartyID != party.ID {
		t.Fatalf("invitations %+v", inv)
	}
	h.expect(h.post(buyer, "/co-owner-invitations/"+party.ID.String()+"/accept", nil), 404, "")
	h.expect(h.post(co, "/co-owner-invitations/"+party.ID.String()+"/accept", nil), 200, "")
	var cv usecases.PropertyView
	h.get(co, "/properties/"+pid).data(t, &cv)
	if cv.MyRole != "CO_OWNER" {
		t.Fatalf("co-owner role %q", cv.MyRole)
	}
	var ov usecases.OwnershipView
	h.get(o, "/properties/"+pid+"/ownership").data(t, &ov)
	for _, pt := range ov.Parties {
		if pt.PartyRole == "OWNER" && (pt.ShareBps == nil || *pt.ShareBps != 6000) {
			t.Fatalf("owner share not rebalanced: %+v", pt)
		}
	}
	// Owner-only capabilities can never be delegated to a representative.
	h.expect(h.post(o, "/properties/"+pid+"/co-owners", map[string]any{"party_role": "AUTHORIZED_REPRESENTATIVE", "email": "rep@example.com",
		"display_name": "Rep", "capabilities": []string{"payout.manage"}, "valid_until": h.clock.now().Add(24 * time.Hour)}), 400, "INVALID_REQUEST")

	h.verifyProperty(o, p.ID)
	h.verifyIdentity(o)
	h.verifyIdentity(buyer)

	// Transfer needs co-owner consent.
	transfer := map[string]any{"case_type": "TRANSFER", "to_email": buyer.email, "reason": "Sale completed off-platform"}
	h.expect(h.post(o, "/properties/"+pid+"/ownership-transfer", transfer), 409, "CO_OWNER_CONSENT_REQUIRED")
	r = h.post(o, "/properties/"+pid+"/consents", map[string]any{"action_type": "OWNERSHIP_TRANSFER", "target_type": "property", "target_id": p.ID})
	h.expect(r, 201, "")
	var cs usecases.ConsentStatus
	r.data(t, &cs)
	if cs.Satisfied || len(cs.Consents) != 1 {
		t.Fatalf("consent status %+v", cs)
	}
	var pending struct {
		Data []usecases.PendingConsentView `json:"data"`
	}
	_ = json.Unmarshal(h.get(co, "/consents").body, &pending)
	if len(pending.Data) != 1 {
		t.Fatalf("pending consents %+v", pending)
	}
	cid := pending.Data[0].ID.String()
	h.expect(h.post(o, "/consents/"+cid+"/decision", map[string]any{"decision": "APPROVED"}), 404, "")
	h.expect(h.post(co, "/consents/"+cid+"/decision", map[string]any{"decision": "APPROVED"}), 200, "")
	h.expect(h.post(co, "/consents/"+cid+"/decision", map[string]any{"decision": "REJECTED"}), 409, "CONSENT_ALREADY_DECIDED")
	if _, err := h.db.Pool.Exec(context.Background(), `UPDATE ownership_consents SET decision='REJECTED' WHERE id=$1`, pending.Data[0].ID); err == nil {
		t.Fatal("decided consent must be immutable")
	}

	// Step-up freshness: an old sign-in no longer counts.
	h.clock.advance(10 * time.Minute)
	h.expect(h.post(o, "/properties/"+pid+"/ownership-transfer", transfer), 403, "STEP_UP_REQUIRED")
	_, a := h.login(o, o.device)
	o.apply(a)
	r = h.post(o, "/properties/"+pid+"/ownership-transfer", transfer)
	h.expect(r, 201, "")
	var tv usecases.TransferView
	r.data(t, &tv)
	h.get(o, "/properties/"+pid).data(t, &cv)
	if cv.Status != "TRANSFER_PENDING" {
		t.Fatalf("property %s", cv.Status)
	}
	h.expect(h.write(o, "PATCH", "/properties/"+pid, cv.Version, map[string]any{"title": "Locked"}), 409, "PROPERTY_TRANSFER_PENDING")
	h.expect(h.post(o, "/properties/"+pid+"/ownership-transfer", transfer), 409, "PROPERTY_NOT_TRANSFERABLE")
	h.completeTransfer(t, o, co, buyer, pid, tv.ID)
}
