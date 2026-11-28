package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ20DelegatedCommandsAndRevocationRealProcess certifies the core of
// J20 with real processes (gateway, owner, property-manager, verification,
// media and notification services, one JetStream broker): a manager's typed
// commands are committed by the real owner receiver under the owner's own
// policy; after the owner revokes the assignment the owner refuses the next
// command at commit, before or regardless of PM's projection, and PM then
// refuses locally once the revocation event arrives.
func TestPMJ20DelegatedCommandsAndRevocationRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	tok, _ := p.activeOwner(t)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	mgrTok, mgrID := p.domainAccount(platform.DomainPropertyManager, "j20-"+ids.New().String()[24:]+"@pm.e2e")

	idDoc := p.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity "))
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/verification", map[string]any{"evidence": []map[string]any{{"media_id": idDoc, "evidence_type": "ID_DOCUMENT_FRONT"}}}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/verification", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	}, "identity never verified")
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed "))
	propertyID, listingID := p.primaryListing(tok, "RESIDENTIAL", "APARTMENT", "RENT_LONG_TERM", map[string]any{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}, 3, deed)
	p.secureOwnerFixture(tok)

	// Owner appoints the manager (pause listings, report maintenance).
	prop := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-proposals", map[string]any{"property_id": propertyID, "manager_domain": "property-manager",
		"manager_ref_id": mgrID, "manager_display_name": "J20 Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "NONE",
		"capabilities": []string{"property.view", "listing.manage", "listing.pause", "maintenance.request"}}, ids.New().String()), 201)
	now := time.Now().UTC()
	assignment := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-assignments", map[string]any{"proposal_id": prop["id"], "starts_at": now,
		"ends_at": now.Add(60 * 24 * time.Hour), "currency": "NGN", "spend_limit_minor": 0}, ids.New().String()), 201)
	assignmentID := assignment["id"].(string)
	var mandate map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		mandate = firstItem(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates", nil, ""))
		return mandate != nil && mandate["owner_assignment_id"] == assignmentID
	}, "owner mandate never reached property-manager-service")
	mid := mandate["id"].(string)
	dataMap(t, p.asUser(mgrTok, "POST", "/api/v1/property-manager/owner-mandates/"+mid+"/accept", map[string]any{"version": mandate["version"]}, ids.New().String()), 200)
	testkit.Eventually(t, 45*time.Second, func() bool {
		m := dataMap(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates/"+mid, nil, ""), 200)["mandate"].(map[string]any)
		return m["owner_status"] == "ACTIVE"
	}, "ACTIVE never projected to the manager")

	command := func(action string, payload map[string]any) map[string]any {
		r := p.asUser(mgrTok, "POST", "/api/v1/property-manager/delegated-commands", map[string]any{"mandate_source": "OWNER", "mandate_id": mid, "action": action, "payload": payload}, ids.New().String())
		if r.status != 201 && r.status != 403 && r.status != 200 {
			t.Fatalf("%s: %d %s", action, r.status, r.body)
		}
		if r.status == 403 {
			return map[string]any{"local_denial": true}
		}
		return dataMap(t, r, r.status)
	}
	// The published listing is projected into Marketplace from owner events.
	testkit.Eventually(t, 45*time.Second, func() bool { return p.marketListingStatus(listingID) == "PUBLISHED" },
		"the published listing never reached Marketplace")

	// Committed by the real owner receiver under the owner's policy.
	paused := command("LISTING_PAUSE", map[string]any{"listing_id": listingID.String(), "reason_code": "VIEWINGS_FULL"})
	if paused["state"] != "COMMITTED" {
		t.Fatalf("pause %v", paused)
	}
	l := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/listings/"+listingID.String(), nil, ""), 200)
	if l["status"] != "PAUSED" {
		t.Fatalf("owner listing after the manager's command: %v", l["status"])
	}
	// S10-MKT: Marketplace follows the source change, never PM.
	testkit.Eventually(t, 45*time.Second, func() bool { return p.marketListingStatus(listingID) == "PAUSED" },
		"Marketplace kept the listing PUBLISHED after the owner paused it on the manager's command")
	leak := command("MAINTENANCE_CREATE", map[string]any{"title": "Leaking kitchen tap", "description": "Drips constantly", "category": "PLUMBING", "priority": "NORMAL"})
	if leak["state"] != "COMMITTED" || p.ownerCount(`SELECT count(*) FROM maintenance_requests WHERE property_id=$1`, propertyID) != 1 {
		t.Fatalf("maintenance %v", leak)
	}
	if denied := command("LISTING_AVAILABILITY_CONFIRM", map[string]any{"listing_id": listingID.String()}); denied["local_denial"] != true {
		t.Fatalf("availability.manage was never granted: %v", denied)
	}

	// The owner revokes; the owner refuses at commit even if PM's projection
	// has not caught up yet.
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-assignments/"+assignmentID+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	late := command("MAINTENANCE_CREATE", map[string]any{"title": "After revocation", "description": "Must be refused", "category": "PLUMBING", "priority": "LOW"})
	if late["local_denial"] != true && late["state"] != "DENIED" {
		t.Fatalf("a command after revocation must be refused (by the owner, or by PM once projected): %v", late)
	}
	if n := p.ownerCount(`SELECT count(*) FROM maintenance_requests WHERE property_id=$1`, propertyID); n != 1 {
		t.Fatalf("nothing applied after revocation: %d", n)
	}
	testkit.Eventually(t, 45*time.Second, func() bool {
		return command("MAINTENANCE_CREATE", map[string]any{"title": "Still refused", "description": "x", "category": "PLUMBING", "priority": "LOW"})["local_denial"] == true
	}, "PM never refused locally after the revocation event")
}
