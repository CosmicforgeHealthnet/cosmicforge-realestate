package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestPMJ19InsuranceIncidentClaimNoFabricatedSettlementRealProcess certifies
// J19 with real processes: the owner records the policy it holds (coverage
// reference) in the owner app; the manager reports the incident in PM against
// that policy reference with photo evidence checked at the real Media
// service, and adds the insurer's claim reference once the claim is lodged;
// the owner files the claim on its policy with its own evidence and it stays
// pending. Neither service records an insurer outcome: PM states that
// settlement comes from the insurer or the source, and the owner's claim has
// no approved or paid amount until the owner records the insurer's evidence.
func TestPMJ19InsuranceIncidentClaimNoFabricatedSettlementRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j19", []string{"property.view", "maintenance.request"})
	pm := func(method, path string, body any) response {
		return p.asUser(m.mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	jpeg := func(s string) []byte { return append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte(s), 300)...) }

	// The owner's policy: a coverage reference held in the owner app.
	schedule := p.upload(t, m.tok, "DOCUMENT", "application/pdf", "INSURANCE_POLICY", pdf("policy schedule "))
	today := time.Now().UTC()
	policy := dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/insurance/policies", map[string]any{"property_id": m.propertyID, "product_type": "BUILDING",
		"insurer_name": "TEST Insurer", "policy_ref": "POL-J19-001", "coverage_minor": 5000000000, "currency": "NGN",
		"starts_on": today.AddDate(0, -1, 0).Format(time.DateOnly), "ends_on": today.AddDate(1, 0, 0).Format(time.DateOnly), "document_media_id": schedule}, ids.New().String()), 201)

	// The manager reports the incident against that policy, with checked evidence.
	photo := p.upload(t, m.mgrTok, "IMAGE", "image/jpeg", "", jpeg("water damage "))
	occurred := today.Add(-2 * time.Hour)
	incident := dataMap(t, pm("POST", "/insurance-incidents", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "incident_type": "WATER_DAMAGE",
		"occurred_at": occurred, "description": "Burst pipe flooded the kitchen", "policy_ref": "POL-J19-001", "evidence_media": []any{photo}}), 201)
	if incident["state"] != "REPORTED" || !strings.Contains(incident["settlement"].(string), "never by PM") {
		t.Fatalf("incident %v", incident)
	}
	more := p.upload(t, m.mgrTok, "IMAGE", "image/jpeg", "", jpeg("ceiling damage "))
	lodged := dataMap(t, pm("POST", "/insurance-incidents/"+incident["id"].(string)+"/evidence", map[string]any{"evidence_media": []any{more}, "claim_ref": "INS-CLAIM-778"}), 200)
	if lodged["state"] != "CLAIM_LODGED_EXTERNALLY" || lodged["claim_ref"] != "INS-CLAIM-778" {
		t.Fatalf("claim reference recorded: %v", lodged)
	}

	// The owner files the claim on its policy; it stays pending, no outcome invented.
	evidence := p.upload(t, m.tok, "IMAGE", "image/jpeg", "", jpeg("owner photo of the damage "))
	claim := dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/insurance/claims", map[string]any{"policy_id": policy["id"], "incident_date": occurred.Format(time.DateOnly),
		"description": "Burst pipe flooded the kitchen (manager incident " + incident["id"].(string) + ")", "claimed_minor": 250000000, "insurer_claim_ref": "INS-CLAIM-778",
		"evidence_media_ids": []any{evidence}}, ids.New().String()), 201)
	if claim["approved_minor"] != nil || claim["paid_minor"].(float64) != 0 || claim["status"] == "APPROVED" || claim["status"] == "PAID" {
		t.Fatalf("the claim must stay pending without an insurer outcome: %v", claim)
	}
	// PM has no way to record a settlement.
	if r := pm("POST", "/insurance-incidents/"+incident["id"].(string)+"/evidence", map[string]any{"evidence_media": []any{more}, "settled_minor": 250000000}); r.status == 200 {
		if strings.Contains(string(r.body), "settled_minor") {
			t.Fatalf("PM recorded a settlement: %s", r.body)
		}
	}
}
