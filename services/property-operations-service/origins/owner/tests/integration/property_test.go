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
