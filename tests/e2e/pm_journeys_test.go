package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// managedListing is an owner's published listing under an ACTIVE manager
// mandate, set up through the real gateway, owner, verification, media and
// property-manager processes.
type managedListing struct {
	tok, mgrTok, mgrEmail          string
	propertyID, listingID, ownerID ids.ID
	assignmentID, mandateID        string
}

// spendLimit (optional) is the owner's spend limit for the manager, in kobo.
func (p *platformEnv) managedListing(t *testing.T, tag string, capabilities []string, spendLimit ...int64) managedListing {
	t.Helper()
	return p.managedListingOf(t, tag, "RENT_LONG_TERM", capabilities, append(spendLimit, 0)[0])
}

// managedListingOf is managedListing for a long-let (RENT_LONG_TERM),
// short-let (SHORT_LET) or land sale (SALE) listing.
func (p *platformEnv) managedListingOf(t *testing.T, tag, transaction string, capabilities []string, spendLimit int64) managedListing {
	t.Helper()
	m, _ := p.managedListingIdentity(t, tag, transaction, capabilities, spendLimit)
	return m
}

// A candidate journey can adopt the very same owner and title later using
// the second, unused recovery code. Other journeys discard the closure.
func (p *platformEnv) managedListingIdentity(t *testing.T, tag, transaction string, capabilities []string, spendLimit int64) (managedListing, func() personalAlias) {
	return p.listingWithOffer(t, tag, transaction, capabilities, spendLimit, true)
}

// A browser scenario must make its own decision on the offer.
func (p *platformEnv) listingWithOffer(t *testing.T, tag, transaction string, capabilities []string, spendLimit int64, accept bool) (managedListing, func() personalAlias) {
	t.Helper()
	tok, ownerID := p.activeOwner(t)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	mgrEmail := tag + "-" + ids.New().String()[24:] + "@pm.e2e"
	mgrTok, mgrID := p.domainAccount(platform.DomainPropertyManager, mgrEmail)

	idDoc := p.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity "))
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/verification", map[string]any{"evidence": []map[string]any{{"media_id": idDoc, "evidence_type": "ID_DOCUMENT_FRONT"}}}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/verification", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	}, "identity never verified")
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed "))
	details := map[string]any{"furnishing": "SEMI_FURNISHED", "min_term_months": 12}
	pricing := map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}
	photos, category, kind := 3, "RESIDENTIAL", "APARTMENT"
	switch transaction {
	case "SHORT_LET":
		details = map[string]any{"max_guests": 2, "min_nights": 1, "check_in_time": "00:00", "check_out_time": "11:00"}
		pricing = map[string]any{"currency": "NGN", "base_amount_minor": 5000000, "base_period": "NIGHT", "payment_cycle": "PER_STAY"}
		photos = 5
	case "SALE":
		category, kind = "LAND", "LAND_PARCEL"
		details = map[string]any{"title_document_type": "CERTIFICATE_OF_OCCUPANCY"}
		pricing = map[string]any{"currency": "NGN", "base_amount_minor": 9000000000, "base_period": "TOTAL", "payment_cycle": "ONE_TIME"}
	}
	propertyID, listingID := p.primaryListing(tok, category, kind, transaction, details, pricing, photos, deed)
	recovery := p.secureOwnerFixture(tok)
	return p.ownerOffer(t, managedListing{tok: tok, mgrTok: mgrTok, mgrEmail: mgrEmail, propertyID: propertyID, listingID: listingID, ownerID: ownerID}, mgrID, capabilities, spendLimit, accept), func() personalAlias {
		return p.verifyPersonalWorkspace(tok, recovery, ownerID, propertyID)
	}
}

// A fresh manager can receive a separate mandate on the same real listing.
func (p *platformEnv) acceptOwnerAssignment(t *testing.T, m managedListing, mgrID ids.ID, capabilities []string, spendLimit int64) managedListing {
	return p.ownerOffer(t, m, mgrID, capabilities, spendLimit, true)
}
func (p *platformEnv) ownerOffer(t *testing.T, m managedListing, mgrID ids.ID, capabilities []string, spendLimit int64, accept bool) managedListing {
	t.Helper()
	tok, mgrTok, propertyID := m.tok, m.mgrTok, m.propertyID
	prop := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-proposals", map[string]any{"property_id": propertyID, "manager_domain": "property-manager",
		"manager_ref_id": mgrID, "manager_display_name": "E2E Managers", "role_type": "FULL_MANAGEMENT", "fee_type": "NONE",
		"capabilities": capabilities}, ids.New().String()), 201)
	now := time.Now().UTC()
	assignment := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-assignments", map[string]any{"proposal_id": prop["id"], "starts_at": now,
		"ends_at": now.Add(60 * 24 * time.Hour), "currency": "NGN", "spend_limit_minor": spendLimit}, ids.New().String()), 201)
	assignmentID := assignment["id"].(string)
	var mandate map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		mandate = firstItem(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates", nil, ""))
		return mandate != nil && mandate["owner_assignment_id"] == assignmentID
	}, "owner mandate never reached property-manager-service")
	mid := mandate["id"].(string)
	m.assignmentID, m.mandateID = assignmentID, mid
	if !accept {
		return m
	}
	dataMap(t, p.asUser(mgrTok, "POST", "/api/v1/property-manager/owner-mandates/"+mid+"/accept", map[string]any{"version": mandate["version"]}, ids.New().String()), 200)
	testkit.Eventually(t, 45*time.Second, func() bool {
		m := dataMap(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates/"+mid, nil, ""), 200)["mandate"].(map[string]any)
		return m["owner_status"] == "ACTIVE"
	}, "ACTIVE never projected to the manager")
	return m
}

// managerStepUp confirms the manager's session with a fresh emailed step-up
// code (passwordless): sensitive commands are then allowed for 10 minutes.
func (p *platformEnv) managerStepUp(t *testing.T, m managedListing) {
	t.Helper()
	previous := p.capturedCode(m.mgrEmail)
	r := p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/auth/step-up/challenge", nil, "")
	if r.status != 202 {
		t.Fatalf("step-up challenge %d %s", r.status, r.body)
	}
	var ch struct {
		ChallengeID ids.ID `json:"challenge_id"`
	}
	r.data(t, &ch)
	var code string
	testkit.Eventually(t, 20*time.Second, func() bool { code = p.capturedCode(m.mgrEmail); return code != previous }, "step-up code never delivered")
	if v := p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/auth/step-up/verify", map[string]any{"challenge_id": ch.ChallengeID, "code": code}, ""); v.status != 200 {
		t.Fatalf("step-up verify %d %s", v.status, v.body)
	}
}

// asServiceActor calls target's internal API signed as caller on behalf of
// a delegated actor.
func (p *platformEnv) asServiceActor(caller, target platform.Service, actor serviceauth.Delegation, method, path string, body any) response {
	p.t.Helper()
	tok, err := p.signers[caller].TokenFor(string(target), actor)
	if err != nil {
		p.t.Fatal(err)
	}
	return send(p.t, method, p.internal[target]+path, tok, "", body, ids.New().String())
}

// pmApproved runs an approval-gated delegated action: the owner approves
// that exact payload in the owner app, PM reads the approval back, then the
// command cites it and must be committed. The caller handles step-up.
func (p *platformEnv) pmApproved(t *testing.T, m managedListing, action string, payload map[string]any, summary string) map[string]any {
	t.Helper()
	rc := p.pmApprovedReceipt(t, m, action, payload, summary)
	if rc["state"] != "COMMITTED" {
		t.Fatalf("%s was not committed by the owner: %v", action, rc)
	}
	res, _ := rc["result"].(map[string]any)
	return res
}

// pmApprovedReceipt is pmApproved returning the command receipt whatever the
// source decided.
func (p *platformEnv) pmApprovedReceipt(t *testing.T, m managedListing, action string, payload map[string]any, summary string) map[string]any {
	t.Helper()
	ap := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/approval-requests", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID,
		"action": action, "payload": payload, "summary": summary}, ids.New().String()), 201)
	apID := ap["id"].(string)
	var pending map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		var list []map[string]any
		p.asUser(m.tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "").data(t, &list)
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
	return p.pmCommand(t, m, action, payload, apID)
}

// pmCommand sends a typed delegated command through PM (201/200 with the
// receipt, or {"local_denial": true} when PM refuses before the source).
func (p *platformEnv) pmCommand(t *testing.T, m managedListing, action string, payload map[string]any, approvalID string) map[string]any {
	t.Helper()
	body := map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "action": action, "payload": payload}
	if approvalID != "" {
		body["approval_request_id"] = approvalID
	}
	r := p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/delegated-commands", body, ids.New().String())
	if r.status != 201 && r.status != 403 && r.status != 200 {
		t.Fatalf("%s: %d %s", action, r.status, r.body)
	}
	if r.status == 403 {
		t.Logf("%s refused by property-manager-service: %s", action, r.body)
		return map[string]any{"local_denial": true}
	}
	return dataMap(t, r, r.status)
}

// TestPMJ20DelegatedCommandsAndRevocationRealProcess certifies the core of
// J20 with real processes (gateway, owner, property-manager, verification,
// media and notification services, one JetStream broker): a manager's typed
// commands are committed by the real owner receiver under the owner's own
// policy; after the owner revokes the assignment the owner refuses the next
// command at commit, before or regardless of PM's projection, and PM then
// refuses locally once the revocation event arrives.
func TestPMJ20DelegatedCommandsAndRevocationRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j20", []string{"property.view", "listing.manage", "listing.pause", "maintenance.request"})
	tok, propertyID, listingID, assignmentID := m.tok, m.propertyID, m.listingID, m.assignmentID
	command := func(action string, payload map[string]any) map[string]any {
		return p.pmCommand(t, m, action, payload, "")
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
