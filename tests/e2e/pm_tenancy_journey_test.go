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

// TestPMJ08TenancyAgreementNoticeMoveOutRealProcess certifies J08 with real
// processes (Owner source): after the owner accepts a Marketplace tenant, the
// manager sends the rental agreement for signature only with the owner's
// approval of that exact action and a passwordless step-up; the owner and
// tenant sign and the owner activates the tenancy; the manager moves the
// tenant in; the manager drafts a termination notice (owner-approved), the
// owner issues it and the tenant acknowledges; the manager starts the
// move-out on that notice; the manager's report on the mandate is submitted
// and the owner reads it in the owner app. Rent and deposit are OFF_PLATFORM
// here: no Payment readback is claimed (Payment port, S15-03/04).
func TestPMJ08TenancyAgreementNoticeMoveOutRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j08", []string{"property.view", "agreements.manage", "tenancy.manage", "notices.issue"})
	tok := m.tok
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("signed lease "))
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	committed := func(action string, payload map[string]any, approvalID string) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, approvalID)
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}
	// approved runs an approval-gated action: the owner approves that exact
	// payload, PM reads the approval back, then the command cites it.
	approved := func(action string, payload map[string]any, summary string) map[string]any {
		t.Helper()
		ap := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/approval-requests", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID,
			"action": action, "payload": payload, "summary": summary}, ids.New().String()), 201)
		apID := ap["id"].(string)
		var pending map[string]any
		testkit.Eventually(t, 30*time.Second, func() bool {
			var list []map[string]any
			p.asUser(tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "").data(t, &list)
			for _, a := range list {
				if a["id"] == apID {
					pending = a
				}
			}
			return pending != nil
		}, "the approval request never reached the owner")
		p.checked(p.asUser(tok, "POST", "/api/v1/owner/manager-approval-requests/"+apID+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}, ids.New().String()), 200)
		testkit.Eventually(t, 30*time.Second, func() bool {
			return dataMap(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/approval-requests/"+apID, nil, ""), 200)["state"] == "APPROVED"
		}, "PM never read back the owner's approval")
		return committed(action, payload, apID)
	}

	// The owner accepts a Marketplace tenant (as in the owner journey).
	a := p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/applications", map[string]any{"listing_id": m.listingID, "term_months": 12, "consent": true,
		"participants": []map[string]any{{"role": "PRIMARY", "display_name": "J08 Tenant"}}}), 201)
	p.ownerCommand(tok, "/applications/"+idOf(a)+"/decision", map[string]any{"decision": "APPROVED"})
	offer := p.checked(p.asUser(tok, "POST", "/api/v1/owner/applications/"+idOf(a)+"/offer", map[string]any{"start_date": time.Now().UTC().Format(time.DateOnly), "term_months": 12}, ids.New().String()), 201)
	p.ownerCommand(tok, "/offers/"+idOf(offer)+"/send", nil)
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/offers/"+idOf(offer)+"/response", map[string]any{"decision": "ACCEPT"}), 200)
	var agreements []map[string]any
	p.asUser(tok, "GET", "/api/v1/owner/agreements?property_id="+m.propertyID.String(), nil, "").data(t, &agreements)
	if len(agreements) != 1 {
		t.Fatalf("agreements %v", agreements)
	}
	agreement := agreements[0]
	ap := "/agreements/" + idOf(agreement)
	tpl := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/agreement-templates", map[string]any{"code": "TEST_J08_RENT", "country": "NG", "agreement_kind": "RESIDENTIAL_LEASE",
		"title": "TEST fixture, not legally approved", "document_media_id": deed, "clauses": []any{}}), 201)
	terms := agreement["current_version"].(map[string]any)["terms"].(map[string]any)
	terms["rent_collection"], terms["deposit_handling"], terms["deposit_minor"] = "OFF_PLATFORM", "NONE", 0
	p.checked(p.ifMatch(tok, "PATCH", "/api/v1/owner"+ap, versionOf(agreement), map[string]any{"terms": terms, "template_id": idOf(tpl), "document_media_id": deed}), 200)
	p.ownerCommand(tok, ap+"/submit-review", nil)

	// The manager sends it for signature: owner approval of this exact action + step-up.
	sign := map[string]any{"agreement_id": idOf(agreement), "method": "OFFLINE"}
	if d := p.pmCommand(t, m, "AGREEMENT_SIGN", sign, ""); d["state"] == "COMMITTED" {
		t.Fatalf("sending for signature without the owner's approval: %v", d)
	}
	p.managerStepUp(t, m)
	approved("AGREEMENT_SIGN", sign, "Send the J08 lease for signature")
	agreement = p.checked(p.asUser(tok, "GET", "/api/v1/owner"+ap, nil, ""), 200)
	for _, item := range agreement["participants"].([]any) {
		p.ownerCommand(tok, ap+"/signatures", map[string]any{"participant_id": idOf(item.(map[string]any)), "evidence_media_id": deed, "signed_at": time.Now().UTC()})
	}
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", ap+"/customer-action", map[string]any{"action": "CONFIRM_SIGNATURE"}), 200)
	tenancyID := p.ownerCommand(tok, ap+"/activate", nil)["tenancy_id"].(string)

	// The manager moves the tenant in.
	committed("TENANCY_MOVE_IN", map[string]any{"tenancy_id": tenancyID}, "")

	// Termination notice: drafted by the manager (owner-approved), issued by the owner.
	nt := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/notice-templates", map[string]any{"code": "TEST_J08_NOTICE", "country": "NG", "notice_type": "TERMINATION",
		"title": "TEST acceleration only", "min_notice_days": 0}), 201)
	notice := approved("TENANCY_NOTICE", map[string]any{"tenancy_id": tenancyID, "notice_type": "TERMINATION", "template_id": idOf(nt), "summary": "TEST termination",
		"delivery_channel": "PLATFORM"}, "Serve the J08 termination notice")
	p.ownerCommand(tok, "/notices/"+idOf(notice)+"/issue", nil)
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/notices/"+idOf(notice)+"/customer-action", map[string]any{"action": "ACKNOWLEDGE"}), 200)

	// The manager starts the move-out on that notice.
	committed("TENANCY_MOVE_OUT", map[string]any{"tenancy_id": tenancyID, "action": "START", "move_out_date": time.Now().UTC().Format(time.DateOnly), "notice_id": idOf(notice)}, "")
	if s := p.checked(p.asUser(tok, "GET", "/api/v1/owner/tenancies/"+tenancyID, nil, ""), 200)["status"]; s == "ACTIVE" {
		t.Fatalf("tenancy after the manager started the move-out: %v", s)
	}

	// The manager's report on the mandate reaches the owner in the owner app.
	now := time.Now().UTC()
	rep := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/reports", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "MONTHLY",
		"window_start": now.Add(-30 * 24 * time.Hour), "window_end": now, "summary": "Tenant moved in; termination notice served; move-out started"}, ids.New().String()), 201)
	rid := rep["id"].(string)
	dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/reports/"+rid+"/submit", map[string]any{"version": rep["version"]}, ids.New().String()), 200)
	reports := "/api/v1/owner/properties/" + m.propertyID.String() + "/manager-reports"
	var listed map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		r := p.asUser(tok, "GET", reports, nil, "")
		if r.status != 200 {
			return false
		}
		listed = firstItem(t, r)
		return listed != nil && listed["id"] == rid
	}, "the submitted report never reached the owner app")
	if got := p.checked(p.asUser(tok, "GET", reports+"/"+rid, nil, ""), 200); got["state"] != "SUBMITTED" {
		t.Fatalf("report read by the owner: %v", got["state"])
	}
	p.checked(p.asUser(tok, "POST", reports+"/"+rid+"/comments", map[string]any{"kind": "ACKNOWLEDGEMENT", "body": "Thanks, noted"}, ids.New().String()), 201)
}
