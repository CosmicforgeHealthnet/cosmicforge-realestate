package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// businessManager is a manager acting for a Business organisation through
// PM on the cross-service platform.
type businessManager struct {
	p          *crossEnv
	b          *bizEnv
	tok, email string
	id         ids.ID
	mandate    ids.ID
	assignment opsRecord
}

type pmReceipt struct {
	ID         ids.ID         `json:"id"`
	State      string         `json:"state"`
	ReasonCode string         `json:"reason_code"`
	Result     map[string]any `json:"result"`
}

// delegateToManager has the organisation delegate capabilities on its
// property to a new manager (approved activation with Media evidence); PM
// projects the mandate from the Business event and the manager accepts it.
func delegateToManager(t *testing.T, p *crossEnv, b *bizEnv, email string, capabilities []string) *businessManager {
	t.Helper()
	m := offerToManager(t, p, b, email, capabilities)
	mustStatus(t, p.as(m.tok, "POST", "/api/v1/property-manager/mandates/"+m.mandate.String()+"/accept", map[string]any{}), 200)
	return m
}

func offerToManager(t *testing.T, p *crossEnv, b *bizEnv, email string, capabilities []string) *businessManager {
	t.Helper()
	m := &businessManager{p: p, b: b, email: email}
	m.tok, m.id = p.domainUser(platform.DomainPropertyManager, email)
	evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "mandate.pdf", "application/pdf", pdf("management agreement "+email), map[string]any{"document_type": "MANAGEMENT_AGREEMENT"})}
	ends := time.Now().UTC().Add(30 * 24 * time.Hour)
	as := b.opsCreate(b.owner, "/manager-assignments", map[string]any{"scope_id": b.property, "kind": "PROPERTY_MANAGER", "title": "Delegated management",
		"counterparty_reference": "property-manager-service:account:" + m.id.String(), "ends_at": ends,
		"attributes": map[string]any{"capabilities": capabilities, "mandate_reference": "mandate-" + email}})
	approval := b.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": as.ID, "action": "ACTIVATE", "version": as.Version}, "PROPERTY", b.property)
	m.assignment = b.opsMove(b.owner, "/manager-assignments", as, map[string]any{"action": "ACTIVATE", "approval_id": approval, "evidence_refs": evidence})
	eventually(t, 60*time.Second, "mandate projected by the Property Manager Service", func() bool {
		var list struct {
			Items []struct {
				ID ids.ID `json:"id"`
			} `json:"items"`
		}
		p.as(m.tok, "GET", "/api/v1/property-manager/mandates", nil).data(t, &list)
		if len(list.Items) == 1 {
			m.mandate = list.Items[0].ID
		}
		return !m.mandate.IsZero()
	})
	return m
}

func (m *businessManager) stepUp(t *testing.T) {
	m.p.platformEnv.managerStepUp(t, managedListing{mgrTok: m.tok, mgrEmail: m.email})
}

// command sends a typed delegated command through PM; the receipt is the
// Business decision as PM recorded it.
func (m *businessManager) command(t *testing.T, action string, payload map[string]any, approvalID string) (int, pmReceipt) {
	t.Helper()
	body := map[string]any{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": action, "payload": payload}
	if approvalID != "" {
		body["approval_request_id"] = approvalID
	}
	r := m.p.as(m.tok, "POST", "/api/v1/property-manager/delegated-commands", body)
	var rc pmReceipt
	if r.status == 201 || r.status == 200 {
		r.data(t, &rc)
	}
	return r.status, rc
}

func (m *businessManager) committed(t *testing.T, action string, payload map[string]any, approvalID string) map[string]any {
	t.Helper()
	st, rc := m.command(t, action, payload, approvalID)
	if st != 201 || rc.State != "COMMITTED" {
		t.Fatalf("%s not committed by Business: %d %+v", action, st, rc)
	}
	return rc.Result
}

// approved has the organisation approve one exact action through PM's
// approval request and returns the approval id once PM has read it back.
func (m *businessManager) approved(t *testing.T, action string, payload map[string]any, summary string) string {
	t.Helper()
	var ap struct {
		ID ids.ID `json:"id"`
	}
	mustStatus(t, m.p.as(m.tok, "POST", "/api/v1/property-manager/approval-requests", map[string]any{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": action,
		"payload": payload, "summary": summary}), 201).data(t, &ap)
	var list struct {
		Items []struct {
			ID      ids.ID `json:"id"`
			Version int64  `json:"version"`
		} `json:"items"`
	}
	m.b.must(m.b.owner, "GET", "/manager-approval-requests?property_id="+m.b.property.String(), nil, 200).data(t, &list)
	for _, it := range list.Items {
		if it.ID == ap.ID {
			m.b.must(m.b.owner, "POST", "/manager-approval-requests/"+ap.ID.String()+"/decision", map[string]any{"decision": "APPROVE", "version": it.Version}, 200)
		}
	}
	eventually(t, 30*time.Second, "PM read back the organisation's approval", func() bool {
		var got struct {
			State string `json:"state"`
		}
		m.p.as(m.tok, "GET", "/api/v1/property-manager/approval-requests/"+ap.ID.String(), nil).data(t, &got)
		return got.State == "APPROVED"
	})
	return ap.ID.String()
}

// TestPMJ07BusinessListingViewingApplicationRealProcess certifies the
// Business half of J07 with real processes: a manager delegated by a Business
// organisation drafts and edits listing content (step-up), submits it for the
// organisation's publication review and confirms availability; schedules,
// confirms, attends and completes a viewing for a prospect reference; and
// reviews and recommends on a rental application whose decision applies only
// with the organisation's approval of that exact decision and by a different
// manager than the one who screened it. Revocation stops
// the manager at the Business source.
func TestPMJ07BusinessListingViewingApplicationRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	m := delegateToManager(t, p, b, "seyi@letting.cross", []string{"listings:read", "content:write", "leads:write", "residential:write"})

	// Listing content by the manager, with the organisation's public photo.
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x43}, 2048)...)
	photo := p.upload(b.owner.access, "IMAGE", "flat.jpg", "image/jpeg", jpeg, map[string]any{"access_classification": "PUBLIC", "title": "Living room"})
	prop := b.node(b.property)
	link := dataOf[struct {
		ID ids.ID `json:"media_link_id"`
	}](t, b.must(b.owner, "POST", "/inventory-nodes/"+b.property.String()+"/media", map[string]any{"media_id": photo, "purpose": "PHOTO", "version": prop.Version, "reason": "Approved public property photo"}, 200))
	prop = b.node(b.property)
	content := map[string]any{"title": "Lekki two-bedroom apartment", "description": "A bright two-bedroom apartment in Lekki with fast wifi, a balcony and secure parking.", "language": "en-NG",
		"amenities": []string{"WIFI", "BALCONY"}, "house_rules": []string{"No smoking"}, "check_in_local": "15:00", "check_out_local": "11:00", "media_link_ids": []ids.ID{link.ID}}
	draft := map[string]any{"property_id": b.property.String(), "title": "Lekki two-bedroom apartment", "product_id": b.product.String(), "property_version": prop.Version, "content": content}
	if st, rc := m.command(t, "LISTING_CREATE", draft, ""); st != 403 {
		t.Fatalf("a Business listing write without step-up: %d %+v", st, rc)
	}
	m.stepUp(t)
	created := m.committed(t, "LISTING_CREATE", draft, "")["listing"].(map[string]any)
	lid := created["id"].(string)
	content["description"] = "A bright two-bedroom apartment in Lekki with fast wifi, a balcony, secure parking and a renovated kitchen."
	edited := m.committed(t, "LISTING_EDIT", map[string]any{"listing_id": lid, "product_id": b.product.String(), "property_version": prop.Version, "version": created["version"], "content": content}, "")["listing"].(map[string]any)
	if ready := m.committed(t, "LISTING_AVAILABILITY_CONFIRM", map[string]any{"listing_id": lid}, ""); ready["content_ready"] != true {
		t.Fatalf("availability confirmation %v", ready)
	}
	if out := m.committed(t, "LISTING_PUBLISH", map[string]any{"listing_id": lid, "version": edited["version"]}, ""); out["publication"] != "SUBMITTED_FOR_ORGANISATION_REVIEW" {
		t.Fatalf("publish %v", out)
	}
	var listing struct {
		Listing struct {
			State string `json:"state"`
		} `json:"listing"`
	}
	b.must(b.owner, "GET", "/listings/"+lid, nil, 200).data(t, &listing)
	if listing.Listing.State != "REVIEW" {
		t.Fatalf("the organisation reviews the manager's content: %s", listing.Listing.State)
	}

	// A viewing for a prospect reference (no personal data copied).
	at := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)
	viewing := m.committed(t, "VIEWING_CREATE", map[string]any{"listing_id": lid, "starts_at": at.Format(time.RFC3339), "prospect_reference": "lead:" + ids.New().String()}, "")
	vid := viewing["id"].(string)
	m.committed(t, "VIEWING_CONFIRM", map[string]any{"viewing_id": vid}, "")
	m.committed(t, "VIEWING_ATTEND", map[string]any{"viewing_id": vid}, "")
	if done := m.committed(t, "VIEWING_COMPLETE", map[string]any{"viewing_id": vid}, ""); done["state"] != "COMPLETED" {
		t.Fatalf("viewing %v", done)
	}

	// A rental application: review, recommendation, organisation-approved decision.
	app := b.opsCreate(b.owner, "/rental-applications", map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "RESIDENTIAL_LONG_TERM", "title": "Applicant after the viewing",
		"counterparty_reference": "applicant:" + ids.New().String()[24:], "reason": "Application received"})
	if r := m.committed(t, "APPLICATION_REVIEW", map[string]any{"application_id": app.ID.String()}, ""); r["state"] != "SCREENING" {
		t.Fatalf("review %v", r)
	}
	m.committed(t, "APPLICATION_RECOMMEND", map[string]any{"application_id": app.ID.String(), "criterion": "income", "outcome": "MEETS"}, "")
	decide := map[string]any{"application_id": app.ID.String(), "decision": "APPROVE"}
	if st, rc := m.command(t, "APPLICATION_DECIDE", decide, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatalf("a decision without the organisation's approval: %+v", rc)
	}
	approvalID := m.approved(t, "APPLICATION_DECIDE", decide, "Approve the applicant who meets the income criterion")
	// The manager who screened the applicant may not decide as well, even with
	// the organisation's approval; a second delegated manager may.
	if st, rc := m.command(t, "APPLICATION_DECIDE", decide, approvalID); st != 201 || rc.State != "DENIED" || rc.ReasonCode != "PERMISSION_DENIED" {
		t.Fatalf("the reviewer decided their own recommendation: %d %+v", st, rc)
	}
	colleague := delegateToManager(t, p, b, "tobi@letting.cross", []string{"listings:read", "residential:write"})
	colleague.stepUp(t)
	if st, rc := colleague.command(t, "APPLICATION_DECIDE", decide, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatalf("the second manager decided without the organisation's approval: %+v", rc)
	}
	colleagueApproval := colleague.approved(t, "APPLICATION_DECIDE", decide, "Approve the applicant the first manager recommended")
	if r := colleague.committed(t, "APPLICATION_DECIDE", decide, colleagueApproval); r["state"] != "APPROVED" {
		t.Fatalf("decision %v", r)
	}

	// Revocation: the next command is refused at the Business source.
	cur := b.opsGet("/manager-assignments/" + m.assignment.ID.String())
	b.must(b.owner, "POST", "/manager-assignments/"+m.assignment.ID.String()+"/revoke", map[string]any{"version": cur.Version, "reason": "Letting mandate ended"}, 200)
	if st, rc := m.command(t, "VIEWING_CREATE", map[string]any{"listing_id": lid, "starts_at": at.Format(time.RFC3339), "prospect_reference": "lead:after"}, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatalf("a revoked delegation acted: %+v", rc)
	}
}
