package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// An Owner appointment is for the property itself or for an individual sale.
// Professional and Owner must agree on exactly one originating reference.
type surveySubject struct{ property, sale string }

func (s surveySubject) matches(v map[string]any) bool {
	if s.sale != "" {
		return s.property == "" && v["sale_id"] == s.sale && v["property_id"] == nil
	}
	return s.property != "" && v["property_id"] == s.property && v["sale_id"] == nil
}

func (p *platformEnv) certifySurveyedSale(t *testing.T, owner, surveyor, other string, professional ids.ID) {
	t.Helper()
	prev := p.t
	p.t = t
	defer func() { p.t = prev }()
	deed := p.upload(t, owner, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("new parcel deed"))
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	p.runLandSale(owner, deed, admin, func(sale string) {
		subject := surveySubject{sale: sale}
		const source = "/api/v1/owner"
		const appointments = "/professional-appointments"
		const engagements = "/api/v1/professional-services/owner-engagements"
		appointment := p.checked(p.asUser(owner, "POST", source+appointments, map[string]any{
			"sale_id": sale, "professional_ref": professional, "professional_label": "Verified surveyor", "purpose": "SURVEY", "scope": "Check parcel boundary before contracting",
		}, ids.New().String()), 201)
		if !subject.matches(appointment) {
			t.Fatal("appointment not bound to the exact sale")
		}
		aid := idOf(appointment)
		path := appointments + "/" + aid
		var engagement string
		testkit.Eventually(t, 45*time.Second, func() bool {
			item := firstItem(t, p.asUser(surveyor, "GET", engagements, nil, ""))
			if item == nil || item["owner_appointment_id"] != aid {
				return false
			}
			if !subject.matches(item) || item["professional_ref"] != professional.String() {
				t.Fatal("surveyor received a different appointment scope")
			}
			engagement = idOf(item)
			return true
		}, "sale engagement not delivered")
		mustStatus(t, p.asUser(surveyor, "POST", engagements+"/"+engagement+"/updates", map[string]any{
			"type": "QUOTE", "quote_amount_minor": 15000000, "quote_valid_until": time.Now().UTC().Add(72 * time.Hour),
		}, ids.New().String()), 201)
		testkit.Eventually(t, 45*time.Second, func() bool {
			appointment = p.checked(p.asUser(owner, "GET", source+path, nil, ""), 200)
			return appointment["status"] == "QUOTING" && appointment["quote_amount_minor"] == 15000000.0
		}, "Owner did not receive the survey quote")
		mustStatus(t, p.ifMatch(owner, "PATCH", source+path, versionOf(appointment), map[string]any{"action": "APPOINT", "fee_collection": "OFF_PLATFORM"}), 200)

		transaction := source + "/transactions/sales/" + sale
		items := transaction + "/due-diligence"
		item := p.checked(p.asUser(owner, "POST", items, map[string]any{
			"category": "SURVEY", "title": "Boundary check", "blocking": true, "professional_appointment_ref": aid,
		}, ids.New().String()), 201)
		finding := p.personalSurveyReport(t, owner, subject, aid, engagement, surveyor, other, professional)
		linked := p.ownerCommand(owner, path+"/findings/"+idOf(finding)+"/use", map[string]any{
			"target_type": "due_diligence_item", "target_id": idOf(item),
		})
		findings, _ := linked["findings"].([]any)
		if !subject.matches(linked) || linked["status"] != "ACCEPTED" || len(findings) != 1 {
			t.Fatal("linking a finding changed the accepted sale appointment")
		}
		f := findings[0].(map[string]any)
		if idOf(f) != idOf(finding) || f["media_id"] != finding["media_id"] || f["used_in_type"] != "due_diligence_item" || f["used_in_id"] != idOf(item) {
			t.Fatal("the signed finding was not applied to the intended diligence item")
		}
		// Accepting and linking the report must not clear the blocking issue.
		if r := p.asUser(owner, "POST", transaction+"/advance", map[string]any{"to": "CONTRACTING"}, ids.New().String()); r.status != 422 || !bytes.Contains(r.body, []byte("BLOCKING_DILIGENCE_OPEN")) {
			t.Fatalf("unresolved survey did not prevent contracting: %d %s", r.status, r.body)
		}
		resolved := p.checked(p.ifMatch(owner, "PATCH", items+"/"+idOf(item), versionOf(item), map[string]any{
			"status": "RESOLVED", "blocking": true, "finding": finding["summary"], "resolution_note": "Owner reviewed the survey and recorded the agreed boundary correction",
		}), 200)
		if resolved["professional_appointment_ref"] != aid || resolved["finding"] != finding["summary"] || resolved["status"] != "RESOLVED" || idOf(resolved) != idOf(item) {
			t.Fatal("Owner resolution lost the sale-specific appointment or finding")
		}
	})
}
