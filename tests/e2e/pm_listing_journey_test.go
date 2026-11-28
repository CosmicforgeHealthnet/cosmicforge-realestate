package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ07DelegatedListingViewingApplicationRealProcess certifies J07 with
// real processes: the manager pauses and resumes the owner's listing and
// Marketplace follows the owner events only; the manager opens a viewing
// slot, confirms a Marketplace customer's request, checks the customer in
// with the access code the owner issued to the customer and records the
// outcome; on the customer's application the manager starts review and
// records a recommendation; the decision commits only after the owner
// approves that exact action and the manager has stepped up, and the
// owner's record shows the outcome.
func TestPMJ07DelegatedListingViewingApplicationRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j07", []string{"property.view", "listing.manage", "listing.publish", "listing.pause",
		"viewings.manage", "applications.review", "applications.decide"})
	listing := m.listingID.String()
	committed := func(action string, payload map[string]any, approvalID string) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, approvalID)
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}
	marketIs := func(status string) {
		t.Helper()
		testkit.Eventually(t, 45*time.Second, func() bool { return p.marketListingStatus(m.listingID) == status },
			"Marketplace never projected the owner listing as %s", status)
	}

	// Delegated listing control; Marketplace follows the source both ways.
	marketIs("PUBLISHED")
	committed("LISTING_PAUSE", map[string]any{"listing_id": listing, "reason_code": "VIEWINGS_FULL"}, "")
	marketIs("PAUSED")
	committed("LISTING_PUBLISH", map[string]any{"listing_id": listing}, "")
	marketIs("PUBLISHED")

	// Viewing slot, customer request, confirmation, check-in and outcome.
	start := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Hour)
	slot := committed("VIEWING_CREATE", map[string]any{"listing_id": listing, "starts_at": start, "ends_at": start.Add(time.Hour), "mode": "PHYSICAL", "capacity": 2}, "")
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	viewing := p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/viewings", map[string]any{"listing_id": listing,
		"customer_display_name": "J07 Customer", "mode": "PHYSICAL", "slot_id": slot["id"]}), 201)
	vid := idOf(viewing)
	if viewing["status"] != "REQUESTED" {
		t.Fatalf("customer viewing request: %v", viewing["status"])
	}
	if c := committed("VIEWING_CONFIRM", map[string]any{"viewing_id": vid}, ""); c["status"] != "CONFIRMED" {
		t.Fatalf("viewing confirmed by the manager: %v", c["status"])
	}
	access := p.checked(p.actor(platform.MarketplaceService, customer, "GET", "/viewings/"+vid+"/access", nil), 200)
	attend := map[string]any{"viewing_id": vid}
	if code, ok := access["access_code"].(string); ok && code != "" {
		attend["access_code"] = code
	}
	if c := committed("VIEWING_ATTEND", attend, ""); c["status"] != "CHECKED_IN" {
		t.Fatalf("customer checked in by the manager: %v", c["status"])
	}
	if c := committed("VIEWING_COMPLETE", map[string]any{"viewing_id": vid, "outcome": "COMPLETED", "rating": 5}, ""); c["status"] != "COMPLETED" {
		t.Fatalf("viewing outcome: %v", c["status"])
	}

	// The owner's screening policy applies to the customer's application.
	p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/properties/"+m.propertyID.String()+"/screening-policies",
		map[string]any{"criteria": []map[string]any{{"type": "PETS_ALLOWED", "bool_value": false}}}, ids.New().String()), 201)
	app := p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/applications", map[string]any{"listing_id": listing, "term_months": 12,
		"has_pets": false, "consent": true, "participants": []map[string]any{{"role": "PRIMARY", "display_name": "J07 Customer"}}}), 201)
	aid := idOf(app)
	committed("APPLICATION_REVIEW", map[string]any{"application_id": aid}, "")
	committed("APPLICATION_RECOMMEND", map[string]any{"application_id": aid, "criterion": "PETS_ALLOWED", "outcome": "MET"}, "")

	// The decision is the owner's to approve, for this exact payload only.
	decision := map[string]any{"application_id": aid, "decision": "APPROVED"}
	ap := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/approval-requests", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID,
		"action": "APPLICATION_DECIDE", "payload": decision, "summary": "Approve the J07 applicant"}, ids.New().String()), 201)
	apID := ap["id"].(string)
	var pending map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		var list []map[string]any
		r := p.asUser(m.tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "")
		r.data(t, &list)
		for _, a := range list {
			if a["id"] == apID {
				pending = a
			}
		}
		return pending != nil
	}, "the approval request never reached the owner")
	p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/manager-approval-requests/"+apID+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}, ids.New().String()), 200)
	testkit.Eventually(t, 30*time.Second, func() bool {
		return dataMap(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/approval-requests/"+apID, nil, ""), 200)["state"] == "APPROVED"
	}, "PM never read back the owner's approval")
	// A tenant decision is sensitive: the manager confirms it is them first.
	if d := p.pmCommand(t, m, "APPLICATION_DECIDE", decision, apID); d["local_denial"] != true {
		t.Fatalf("a decision without step-up must be refused by PM: %v", d)
	}
	p.managerStepUp(t, m)
	committed("APPLICATION_DECIDE", decision, apID)
	owner := p.checked(p.asUser(m.tok, "GET", "/api/v1/owner/applications/"+aid, nil, ""), 200)
	if s, _ := owner["status"].(string); s != "APPROVED" {
		t.Fatalf("owner record after the approved delegated decision: %v", owner["status"])
	}
}
